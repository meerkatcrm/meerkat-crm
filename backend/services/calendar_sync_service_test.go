package services

import (
	"context"
	"encoding/base64"
	"fmt"
	"github.com/emersion/go-ical"
	"github.com/teambition/rrule-go"
	"io"
	"meerkat/clock"
	"meerkat/config"
	"meerkat/i18n"
	"meerkat/models"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupCalendarSyncTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)

	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)

	require.NoError(t, db.AutoMigrate(
		&models.User{}, &models.Contact{}, &models.Activity{}, &models.JobExecution{},
		&models.CalendarSubscription{}, &models.CalendarEventLink{}, &models.EmploymentHistory{}, &models.LifeEvent{},
	))
	return db
}

func calendarTestConfig() config.Config {
	return config.Config{JWTSecretKey: "test-jwt-secret-key-with-32-chars!!"}
}

func createCalendarTestUser(t *testing.T, db *gorm.DB) models.User {
	t.Helper()
	user := models.User{Username: "tester", Password: "password123!A", Email: "tester@example.com"}
	require.NoError(t, db.Create(&user).Error)
	return user
}

func newTestSubscription(t *testing.T, db *gorm.DB, cfg config.Config, userID uint, url, username, password string) *models.CalendarSubscription {
	t.Helper()
	encrypted, err := EncryptCredential(CredentialKeysOf(cfg), password)
	require.NoError(t, err)
	sub := models.CalendarSubscription{
		UserID:            userID,
		Name:              "Test calendar",
		URL:               url,
		Username:          username,
		PasswordEncrypted: encrypted,
		SyncEnabled:       true,
		PastDays:          30,
		FutureDays:        90,
	}
	require.NoError(t, db.Create(&sub).Error)
	return &sub
}

// icalDate renders a UTC datetime a given number of days from now, so test
// events always fall inside (or outside) the sync window.
func icalDate(daysFromNow int) string {
	return time.Now().UTC().AddDate(0, 0, daysFromNow).Format("20060102T150405Z")
}

func multistatusResponse(calendars ...string) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	sb.WriteString(`<d:multistatus xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav">` + "\n")
	for i, cal := range calendars {
		escaped := strings.ReplaceAll(cal, "&", "&amp;")
		escaped = strings.ReplaceAll(escaped, "<", "&lt;")
		sb.WriteString(fmt.Sprintf(`<d:response><d:href>/calendars/test/event%d.ics</d:href>
<d:propstat><d:prop><c:calendar-data>%s</c:calendar-data></d:prop>
<d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`, i, escaped))
	}
	sb.WriteString(`</d:multistatus>`)
	return sb.String()
}

func TestCalendarSyncCreatesUpdatesAndSkips(t *testing.T) {
	db := setupCalendarSyncTestDB(t)
	cfg := calendarTestConfig()
	user := createCalendarTestUser(t, db)

	contact := models.Contact{UserID: user.ID, Firstname: "Ada", Lastname: "Lovelace",
		Emails: []models.ContactEmail{{Type: "work", Value: "Ada@Example.com"}}}
	require.NoError(t, db.Create(&contact).Error)

	summary := "Lunch <with> Ada & the \"team\""
	eventStart := icalDate(2)
	var sawReport, sawAuth bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "REPORT" {
			sawReport = true
			assert.Equal(t, "1", r.Header.Get("Depth"))
			body, _ := io.ReadAll(r.Body)
			assert.Contains(t, string(body), "time-range", "REPORT should request server-side date filtering")
		}
		expectedAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("calendar:secret"))
		sawAuth = r.Header.Get("Authorization") == expectedAuth
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		fmt.Fprint(w, multistatusResponse(
			"BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//Test//EN\nBEGIN:VEVENT\nUID:event-1\nSUMMARY:"+
				strings.ReplaceAll(summary, ",", "\\,")+
				"\nDESCRIPTION:Quarterly catch-up\nLOCATION:Cafe Central\nATTENDEE:mailto:ada@example.com\nDTSTART:"+eventStart+"\nEND:VEVENT\nEND:VCALENDAR",
			"BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//Test//EN\nBEGIN:VEVENT\nUID:event-2\nSUMMARY:All-day planning\nDTSTART;VALUE=DATE:"+
				time.Now().UTC().AddDate(0, 0, 5).Format("20060102")+
				"\nEND:VEVENT\nEND:VCALENDAR",
		))
	}))
	defer server.Close()

	sub := newTestSubscription(t, db, cfg, user.ID, server.URL+"/calendars/test/", "calendar", "secret")
	service := NewCalendarSyncService(false)

	stats, err := service.SyncSubscription(context.Background(), db, cfg, sub, clock.Real())
	require.NoError(t, err)
	assert.True(t, sawReport, "should use CalDAV REPORT")
	assert.True(t, sawAuth, "should send basic auth credentials")
	assert.Equal(t, CalendarSyncStats{Created: 2}, stats)
	assert.Equal(t, models.CalendarSyncStatusSuccess, sub.LastSyncStatus)
	require.NotNil(t, sub.LastSyncedAt)

	var activities []models.Activity
	require.NoError(t, db.Preload("Contacts").Order("date asc").Find(&activities).Error)
	require.Len(t, activities, 2)
	assert.Equal(t, summary, activities[0].Title, "special characters must survive XML and iCal escaping")
	assert.Equal(t, "Quarterly catch-up", activities[0].Description)
	assert.Equal(t, "Cafe Central", activities[0].Location)
	require.Len(t, activities[0].Contacts, 1, "attendee email should match the contact")
	assert.Equal(t, contact.ID, activities[0].Contacts[0].ID)
	assert.Empty(t, activities[1].Contacts)

	// Second sync with identical data: everything is skipped.
	stats, err = service.SyncSubscription(context.Background(), db, cfg, sub, clock.Real())
	require.NoError(t, err)
	assert.Equal(t, CalendarSyncStats{Skipped: 2}, stats)

	// Changing an event upstream updates the linked activity instead of duplicating it.
	summary = "Dinner instead"
	stats, err = service.SyncSubscription(context.Background(), db, cfg, sub, clock.Real())
	require.NoError(t, err)
	assert.Equal(t, CalendarSyncStats{Updated: 1, Skipped: 1}, stats)

	require.NoError(t, db.Order("date asc").Find(&activities).Error)
	require.Len(t, activities, 2)
	assert.Equal(t, "Dinner instead", activities[0].Title)
}

func TestCalendarSyncEmptyCalendarSucceeds(t *testing.T) {
	db := setupCalendarSyncTestDB(t)
	cfg := calendarTestConfig()
	user := createCalendarTestUser(t, db)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		fmt.Fprint(w, multistatusResponse())
	}))
	defer server.Close()

	sub := newTestSubscription(t, db, cfg, user.ID, server.URL+"/calendars/test/", "", "")
	stats, err := NewCalendarSyncService(false).SyncSubscription(context.Background(), db, cfg, sub, clock.Real())
	require.NoError(t, err, "an empty calendar is not an error")
	assert.Equal(t, CalendarSyncStats{}, stats)
	assert.Equal(t, models.CalendarSyncStatusSuccess, sub.LastSyncStatus)
}

func TestCalendarSyncWithoutCredentialsSendsNoAuthHeader(t *testing.T) {
	db := setupCalendarSyncTestDB(t)
	cfg := calendarTestConfig()
	user := createCalendarTestUser(t, db)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Empty(t, r.Header.Get("Authorization"), "no credentials configured, no auth header expected")
		w.Header().Set("Content-Type", "text/calendar")
		fmt.Fprint(w, "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//Test//EN\nBEGIN:VEVENT\nUID:public-1\nSUMMARY:Public event\nDTSTART:"+icalDate(1)+"\nEND:VEVENT\nEND:VCALENDAR\n")
	}))
	defer server.Close()

	sub := newTestSubscription(t, db, cfg, user.ID, server.URL+"/public.ics", "", "")
	stats, err := NewCalendarSyncService(false).SyncSubscription(context.Background(), db, cfg, sub, clock.Real())
	require.NoError(t, err)
	assert.Equal(t, CalendarSyncStats{Created: 1}, stats)
}

func TestCalendarSyncUnauthorizedReturnsSentinel(t *testing.T) {
	db := setupCalendarSyncTestDB(t)
	cfg := calendarTestConfig()
	user := createCalendarTestUser(t, db)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	sub := newTestSubscription(t, db, cfg, user.ID, server.URL+"/calendars/test/", "user", "wrong")
	_, err := NewCalendarSyncService(false).SyncSubscription(context.Background(), db, cfg, sub, clock.Real())
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrCalendarUnauthorized)
	assert.Equal(t, models.CalendarSyncStatusError, sub.LastSyncStatus)
	assert.NotEmpty(t, sub.LastSyncError)
}

func TestCalendarSyncFallsBackToPlainICS(t *testing.T) {
	db := setupCalendarSyncTestDB(t)
	cfg := calendarTestConfig()
	user := createCalendarTestUser(t, db)

	var sawGet bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "REPORT" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		sawGet = true
		assert.Equal(t, http.MethodGet, r.Method)
		w.Header().Set("Content-Type", "text/calendar")
		// One event inside the window, one far in the past, one too far ahead.
		fmt.Fprint(w, "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//Test//EN\n"+
			"BEGIN:VEVENT\nUID:in-window\nSUMMARY:Recent catch-up\nDTSTART:"+icalDate(-3)+"\nEND:VEVENT\n"+
			"BEGIN:VEVENT\nUID:ancient\nSUMMARY:Ancient event\nDTSTART:20150101T100000Z\nEND:VEVENT\n"+
			"BEGIN:VEVENT\nUID:far-future\nSUMMARY:Too far ahead\nDTSTART:"+icalDate(400)+"\nEND:VEVENT\n"+
			"END:VCALENDAR\n")
	}))
	defer server.Close()

	sub := newTestSubscription(t, db, cfg, user.ID, server.URL+"/export", "", "")
	stats, err := NewCalendarSyncService(false).SyncSubscription(context.Background(), db, cfg, sub, clock.Real())
	require.NoError(t, err)
	assert.True(t, sawGet, "should fall back to GET when REPORT is not allowed")
	assert.Equal(t, CalendarSyncStats{Created: 1}, stats, "past/future events outside the window are filtered out")

	var activities []models.Activity
	require.NoError(t, db.Find(&activities).Error)
	require.Len(t, activities, 1)
	assert.Equal(t, "Recent catch-up", activities[0].Title)
}

func TestCalendarSyncRespectsUserDeletedActivities(t *testing.T) {
	db := setupCalendarSyncTestDB(t)
	cfg := calendarTestConfig()
	user := createCalendarTestUser(t, db)

	summary := "Meeting v1"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/calendar")
		fmt.Fprint(w, "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//Test//EN\nBEGIN:VEVENT\nUID:meeting-1\nSUMMARY:"+summary+"\nDTSTART:"+icalDate(1)+"\nEND:VEVENT\nEND:VCALENDAR\n")
	}))
	defer server.Close()

	sub := newTestSubscription(t, db, cfg, user.ID, server.URL+"/cal.ics", "", "")
	service := NewCalendarSyncService(false)

	stats, err := service.SyncSubscription(context.Background(), db, cfg, sub, clock.Real())
	require.NoError(t, err)
	assert.Equal(t, CalendarSyncStats{Created: 1}, stats)

	// User deletes the imported activity.
	require.NoError(t, db.Where("user_id = ?", user.ID).Delete(&models.Activity{}).Error)

	// Upstream event changes; the deleted activity must not come back.
	summary = "Meeting v2"
	stats, err = service.SyncSubscription(context.Background(), db, cfg, sub, clock.Real())
	require.NoError(t, err)
	assert.Equal(t, CalendarSyncStats{Skipped: 1}, stats)

	var count int64
	require.NoError(t, db.Model(&models.Activity{}).Count(&count).Error)
	assert.EqualValues(t, 0, count, "user-deleted activities are not re-imported")
}

func TestCalendarSyncMatchesByContentWhenUIDsChange(t *testing.T) {
	db := setupCalendarSyncTestDB(t)
	cfg := calendarTestConfig()
	user := createCalendarTestUser(t, db)

	// Some feeds (e.g. generated waste-collection calendars) mint fresh UIDs
	// on every request; unchanged events must still be recognized.
	requests := 0
	eventStart := icalDate(3)
	otherEventStart := icalDate(5)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "text/calendar")
		fmt.Fprintf(w, "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//Test//EN\n"+
			"BEGIN:VEVENT\nUID:generated-%d-a\nSUMMARY:Bioabfall\nDTSTART:%s\nEND:VEVENT\n"+
			"BEGIN:VEVENT\nUID:generated-%d-b\nSUMMARY:Restabfall\nDTSTART:%s\nEND:VEVENT\n"+
			"END:VCALENDAR\n", requests, eventStart, requests, otherEventStart)
	}))
	defer server.Close()

	sub := newTestSubscription(t, db, cfg, user.ID, server.URL+"/cal.ics", "", "")
	service := NewCalendarSyncService(false)

	stats, err := service.SyncSubscription(context.Background(), db, cfg, sub, clock.Real())
	require.NoError(t, err)
	assert.Equal(t, CalendarSyncStats{Created: 2}, stats)

	// Second sync: all UIDs changed, but the content did not.
	stats, err = service.SyncSubscription(context.Background(), db, cfg, sub, clock.Real())
	require.NoError(t, err)
	assert.Equal(t, CalendarSyncStats{Skipped: 2}, stats, "unchanged events with new UIDs must not duplicate")

	var count int64
	require.NoError(t, db.Model(&models.Activity{}).Count(&count).Error)
	assert.EqualValues(t, 2, count)

	// The links now carry the latest UIDs so future syncs keep matching.
	var links []models.CalendarEventLink
	require.NoError(t, db.Find(&links).Error)
	require.Len(t, links, 2)
	for _, link := range links {
		assert.Contains(t, link.UID, fmt.Sprintf("generated-%d-", requests))
	}

	// A changed event under yet another UID cannot be recognized; it becomes a
	// new activity (the duplication case the settings dialog warns about).
	eventStart = icalDate(4)
	stats, err = service.SyncSubscription(context.Background(), db, cfg, sub, clock.Real())
	require.NoError(t, err)
	assert.Equal(t, CalendarSyncStats{Created: 1, Skipped: 1}, stats)
}

func TestCalendarSyncLocalizesUntitledEvents(t *testing.T) {
	require.NoError(t, i18n.Init())
	db := setupCalendarSyncTestDB(t)
	cfg := calendarTestConfig()
	user := createCalendarTestUser(t, db)
	require.NoError(t, db.Model(&user).Update("language", "de").Error)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/calendar")
		fmt.Fprint(w, "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//Test//EN\nBEGIN:VEVENT\nUID:untitled-1\nDTSTART:"+icalDate(1)+"\nEND:VEVENT\nEND:VCALENDAR\n")
	}))
	defer server.Close()

	sub := newTestSubscription(t, db, cfg, user.ID, server.URL+"/cal.ics", "", "")
	stats, err := NewCalendarSyncService(false).SyncSubscription(context.Background(), db, cfg, sub, clock.Real())
	require.NoError(t, err)
	assert.Equal(t, CalendarSyncStats{Created: 1}, stats)

	var activities []models.Activity
	require.NoError(t, db.Find(&activities).Error)
	require.Len(t, activities, 1)
	assert.Equal(t, "Unbenannter Termin", activities[0].Title, "untitled events get a fallback title in the user's language")
}

func TestCalendarSyncSkipsCancelledAndImportsOverrides(t *testing.T) {
	db := setupCalendarSyncTestDB(t)
	cfg := calendarTestConfig()
	user := createCalendarTestUser(t, db)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/calendar")
		fmt.Fprint(w, "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//Test//EN\n"+
			"BEGIN:VEVENT\nUID:keeper\nSUMMARY:Keeper\nDTSTART:"+icalDate(1)+"\nEND:VEVENT\n"+
			"BEGIN:VEVENT\nUID:cancelled\nSUMMARY:Cancelled\nSTATUS:CANCELLED\nDTSTART:"+icalDate(2)+"\nEND:VEVENT\n"+
			"BEGIN:VEVENT\nUID:keeper\nRECURRENCE-ID:"+icalDate(3)+"\nSUMMARY:Override instance\nDTSTART:"+icalDate(3)+"\nEND:VEVENT\n"+
			"END:VCALENDAR\n")
	}))
	defer server.Close()

	sub := newTestSubscription(t, db, cfg, user.ID, server.URL+"/cal.ics", "", "")
	stats, err := NewCalendarSyncService(false).SyncSubscription(context.Background(), db, cfg, sub, clock.Real())
	require.NoError(t, err)
	assert.Equal(t, CalendarSyncStats{Created: 2}, stats, "the base event and the override instance are imported, the cancelled one is not")

	var activities []models.Activity
	require.NoError(t, db.Order("date asc").Find(&activities).Error)
	require.Len(t, activities, 2)
	assert.Equal(t, "Keeper", activities[0].Title)
	assert.Equal(t, "Override instance", activities[1].Title)
}

func TestCalendarSyncExpandsRecurringEvents(t *testing.T) {
	db := setupCalendarSyncTestDB(t)
	cfg := calendarTestConfig()
	user := createCalendarTestUser(t, db)

	// Fix the base time once so DTSTART, EXDATE and RECURRENCE-ID line up exactly.
	base := time.Now().UTC()
	at := func(daysFromNow int) string {
		return base.AddDate(0, 0, daysFromNow).Format("20060102T150405Z")
	}

	// Weekly event that started over a year ago. With the window PastDays=30 /
	// FutureDays=90 its occurrences fall on days -370+7k, i.e. -27, -20, …, +85:
	// 17 occurrences. One is removed via EXDATE (-20) and one is moved via a
	// RECURRENCE-ID override (-13 → -12).
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/calendar")
		fmt.Fprint(w, "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//Test//EN\n"+
			"BEGIN:VEVENT\nUID:weekly\nSUMMARY:Team meeting\nDTSTART:"+at(-370)+
			"\nRRULE:FREQ=WEEKLY\nEXDATE:"+at(-20)+"\nEND:VEVENT\n"+
			"BEGIN:VEVENT\nUID:weekly\nRECURRENCE-ID:"+at(-13)+"\nSUMMARY:Moved team meeting\nDTSTART:"+at(-12)+"\nEND:VEVENT\n"+
			"END:VCALENDAR\n")
	}))
	defer server.Close()

	sub := newTestSubscription(t, db, cfg, user.ID, server.URL+"/cal.ics", "", "")
	service := NewCalendarSyncService(false)

	stats, err := service.SyncSubscription(context.Background(), db, cfg, sub, clock.Real())
	require.NoError(t, err)
	assert.Equal(t, CalendarSyncStats{Created: 16}, stats,
		"17 occurrences in the window, minus one EXDATE and one overridden occurrence, plus the override instance")

	var moved []models.Activity
	require.NoError(t, db.Where("title = ?", "Moved team meeting").Find(&moved).Error)
	require.Len(t, moved, 1)
	assert.Equal(t, base.AddDate(0, 0, -12).Truncate(time.Second).UTC(), moved[0].Date.UTC())

	var excluded int64
	require.NoError(t, db.Model(&models.Activity{}).Where("date = ?", base.AddDate(0, 0, -20).Truncate(time.Second)).Count(&excluded).Error)
	assert.EqualValues(t, 0, excluded, "EXDATE occurrences are not imported")

	// Re-syncing must not duplicate occurrences.
	stats, err = service.SyncSubscription(context.Background(), db, cfg, sub, clock.Real())
	require.NoError(t, err)
	assert.Equal(t, CalendarSyncStats{Skipped: 16}, stats)
}

func TestCalendarSyncRelinksContactsWhenAttendeesChange(t *testing.T) {
	db := setupCalendarSyncTestDB(t)
	cfg := calendarTestConfig()
	user := createCalendarTestUser(t, db)

	contact := models.Contact{UserID: user.ID, Firstname: "Grace", Lastname: "Hopper", Email: "grace@example.com"}
	require.NoError(t, db.Create(&contact).Error)

	attendees := ""
	eventStart := icalDate(2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/calendar")
		fmt.Fprint(w, "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//Test//EN\nBEGIN:VEVENT\nUID:standup\nSUMMARY:Standup\nDTSTART:"+eventStart+attendees+"\nEND:VEVENT\nEND:VCALENDAR\n")
	}))
	defer server.Close()

	sub := newTestSubscription(t, db, cfg, user.ID, server.URL+"/cal.ics", "", "")
	service := NewCalendarSyncService(false)

	stats, err := service.SyncSubscription(context.Background(), db, cfg, sub, clock.Real())
	require.NoError(t, err)
	assert.Equal(t, CalendarSyncStats{Created: 1}, stats)

	// The only upstream change is a newly invited attendee.
	attendees = "\nATTENDEE:mailto:grace@example.com"
	stats, err = service.SyncSubscription(context.Background(), db, cfg, sub, clock.Real())
	require.NoError(t, err)
	assert.Equal(t, CalendarSyncStats{Updated: 1}, stats, "an attendee change must be detected as an update")

	var activities []models.Activity
	require.NoError(t, db.Preload("Contacts").Find(&activities).Error)
	require.Len(t, activities, 1)
	require.Len(t, activities[0].Contacts, 1, "the new attendee should be linked as a contact")
	assert.Equal(t, contact.ID, activities[0].Contacts[0].ID)
}

func TestRedactURLPassword(t *testing.T) {
	err := fmt.Errorf("Get \"https://bob:hunter2@example.com/cal.ics\": connection refused")
	redacted := redactURLPassword(err, "https://bob:hunter2@example.com/cal.ics")
	assert.NotContains(t, redacted.Error(), "hunter2")
	assert.Contains(t, redacted.Error(), "xxxxx")

	// Sentinel matching must survive redaction.
	wrapped := redactURLPassword(fmt.Errorf("%w: hunter2", ErrCalendarUnreachable), "https://bob:hunter2@example.com/cal.ics")
	assert.ErrorIs(t, wrapped, ErrCalendarUnreachable)

	// URLs without an embedded password leave errors untouched.
	assert.Same(t, err, redactURLPassword(err, "https://example.com/cal.ics"))
	assert.Nil(t, redactURLPassword(nil, "https://example.com/cal.ics"))
}

func TestNormalizeCalendarURL(t *testing.T) {
	parsed, err := NormalizeCalendarURL("webcal://example.com/cal.ics")
	require.NoError(t, err)
	assert.Equal(t, "https", parsed.Scheme, "webcal URLs are converted to https")

	_, err = NormalizeCalendarURL("ftp://example.com/cal.ics")
	assert.ErrorIs(t, err, ErrCalendarInvalidURL)

	_, err = NormalizeCalendarURL("not a url at all\x00")
	assert.ErrorIs(t, err, ErrCalendarInvalidURL)

	_, err = NormalizeCalendarURL("https:///missing-host.ics")
	assert.ErrorIs(t, err, ErrCalendarInvalidURL)
}

func TestCredentialCryptoRoundTrip(t *testing.T) {
	encrypted, err := EncryptCredential(testKeys(), "hunter2-🔒")
	require.NoError(t, err)
	assert.NotContains(t, encrypted, "hunter2", "ciphertext must not contain the plaintext")

	decrypted, err := DecryptCredential(testKeys(), encrypted)
	require.NoError(t, err)
	assert.Equal(t, "hunter2-🔒", decrypted)

	// Corrupted ciphertext fails cleanly.
	_, err = DecryptCredential(testKeys(), "not-base64!!")
	assert.Error(t, err)
}

func TestSyncAllCalendarsRecordsErrorsPerSubscription(t *testing.T) {
	db := setupCalendarSyncTestDB(t)
	cfg := calendarTestConfig()
	user := createCalendarTestUser(t, db)

	okServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/calendar")
		fmt.Fprint(w, "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//Test//EN\nBEGIN:VEVENT\nUID:ok-1\nSUMMARY:Works\nDTSTART:"+icalDate(1)+"\nEND:VEVENT\nEND:VCALENDAR\n")
	}))
	defer okServer.Close()

	brokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer brokenServer.Close()

	okSub := newTestSubscription(t, db, cfg, user.ID, okServer.URL+"/cal.ics", "", "")
	brokenSub := newTestSubscription(t, db, cfg, user.ID, brokenServer.URL+"/cal.ics", "", "")
	disabledSub := newTestSubscription(t, db, cfg, user.ID, brokenServer.URL+"/cal.ics", "", "")
	require.NoError(t, db.Model(disabledSub).Update("sync_enabled", false).Error)

	SyncAllCalendars(db, cfg, clock.Real())

	var refreshedOk, refreshedBroken, refreshedDisabled models.CalendarSubscription
	require.NoError(t, db.First(&refreshedOk, okSub.ID).Error)
	require.NoError(t, db.First(&refreshedBroken, brokenSub.ID).Error)
	require.NoError(t, db.First(&refreshedDisabled, disabledSub.ID).Error)

	assert.Equal(t, models.CalendarSyncStatusSuccess, refreshedOk.LastSyncStatus)
	assert.Equal(t, models.CalendarSyncStatusError, refreshedBroken.LastSyncStatus)
	assert.NotEmpty(t, refreshedBroken.LastSyncError)
	assert.Empty(t, refreshedDisabled.LastSyncStatus, "disabled subscriptions are not synced")

	var count int64
	require.NoError(t, db.Model(&models.Activity{}).Count(&count).Error)
	assert.EqualValues(t, 1, count, "one working calendar imported one event despite the broken one")

	// Errors are wiped again after a successful sync.
	require.NoError(t, db.Model(&models.CalendarSubscription{}).Where("id = ?", brokenSub.ID).Update("url", okServer.URL+"/cal.ics").Error)
	SyncAllCalendars(db, cfg, clock.Real())
	require.NoError(t, db.First(&refreshedBroken, brokenSub.ID).Error)
	assert.Equal(t, models.CalendarSyncStatusSuccess, refreshedBroken.LastSyncStatus)
	assert.Empty(t, refreshedBroken.LastSyncError)
}

func TestLastDay(t *testing.T) {
	at := func(day, hour int) time.Time { return time.Date(2026, 7, day, hour, 0, 0, 0, time.UTC) }
	day := func(d int) *time.Time { v := at(d, 0); return &v }

	assert.Nil(t, lastDay(at(10, 9), 0), "no end")
	assert.Nil(t, lastDay(at(10, 9), 2*time.Hour), "ends the same day")
	assert.Nil(t, lastDay(at(10, 0), 24*time.Hour), "an all-day event of one day ends at the next midnight")
	assert.Equal(t, day(12), lastDay(at(10, 0), 3*24*time.Hour), "an all-day event of three days")
	assert.Nil(t, lastDay(at(10, 22), 4*time.Hour), "an evening that ends after midnight is still one day")
	assert.Equal(t, day(12), lastDay(at(10, 18), 42*time.Hour), "Friday evening to Sunday noon")
}

func TestCalendarSyncImportsMultiDayEventsAsRanges(t *testing.T) {
	db := setupCalendarSyncTestDB(t)
	cfg := calendarTestConfig()
	user := createCalendarTestUser(t, db)

	start := time.Now().UTC().Truncate(24 * time.Hour)
	date := func(daysFromNow int) string { return start.AddDate(0, 0, daysFromNow).Format("20060102") }
	events := "BEGIN:VEVENT\nUID:trip\nSUMMARY:Trip\nDTSTART;VALUE=DATE:" + date(1) + "\nDTEND;VALUE=DATE:" + date(4) + "\nEND:VEVENT\n" +
		"BEGIN:VEVENT\nUID:lunch\nSUMMARY:Lunch\nDTSTART;VALUE=DATE:" + date(1) + "\nDTEND;VALUE=DATE:" + date(2) + "\nEND:VEVENT\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/calendar")
		fmt.Fprint(w, "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//Test//EN\n"+events+"END:VCALENDAR\n")
	}))
	defer server.Close()

	sub := newTestSubscription(t, db, cfg, user.ID, server.URL+"/cal.ics", "", "")
	_, err := NewCalendarSyncService(false).SyncSubscription(context.Background(), db, cfg, sub, clock.Real())
	require.NoError(t, err)

	var trip, lunch models.Activity
	require.NoError(t, db.Where("title = ?", "Trip").First(&trip).Error)
	require.NoError(t, db.Where("title = ?", "Lunch").First(&lunch).Error)
	require.NotNil(t, trip.EndDate)
	assert.True(t, trip.EndDate.Equal(start.AddDate(0, 0, 3)), "DTEND is exclusive: the last day is the one before it")
	assert.Nil(t, lunch.EndDate)
}

func TestFilterEventsByWindowKeepsAMultiDayEventThatReachesIntoTheWindow(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 7, d, 0, 0, 0, 0, time.UTC) }
	until := func(d int) *time.Time { v := day(d); return &v }
	events := []calendarEvent{
		{UID: "ended before", Date: day(1), EndDate: until(4)},
		{UID: "ends on the first day", Date: day(1), EndDate: until(10)},
		{UID: "still running", Date: day(2), EndDate: until(12)},
		{UID: "single day before", Date: day(9)},
		{UID: "inside", Date: day(11)},
		{UID: "starts after", Date: day(21), EndDate: until(25)},
	}

	kept := filterEventsByWindow(events, day(10).Add(12*time.Hour), day(20))

	uids := []string{}
	for _, e := range kept {
		uids = append(uids, e.UID)
	}
	assert.Equal(t, []string{"ends on the first day", "still running", "inside"}, uids)
}

func TestExtractEventsDatesAnEventOnItsLocalDay(t *testing.T) {
	parse := func(header, events string) map[string]calendarEvent {
		cal, err := ical.NewDecoder(strings.NewReader("BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//Test//EN\n" + header + events + "END:VCALENDAR\n")).Decode()
		require.NoError(t, err)
		byUID := map[string]calendarEvent{}
		for _, event := range extractEvents(cal, time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)) {
			byUID[event.UID] = event
		}
		return byUID
	}
	event := func(uid, start string) string {
		return "BEGIN:VEVENT\nUID:" + uid + "\nSUMMARY:" + uid + "\n" + start + "\nEND:VEVENT\n"
	}
	day := func(e calendarEvent) string { return e.Date.UTC().Format(time.DateOnly) }

	events := parse("", event("night", "DTSTART;TZID=Europe/Berlin:20260925T003000\nDTEND;TZID=Europe/Berlin:20260925T013000")+
		event("late", "DTSTART;TZID=Europe/Berlin:20260924T233000")+
		event("allday", "DTSTART;VALUE=DATE:20260925")+
		event("weekly", "DTSTART;TZID=Europe/Berlin:20260904T003000\nRRULE:FREQ=WEEKLY;COUNT=2")+
		event("trip", "DTSTART;TZID=Europe/Berlin:20260925T003000\nDTEND;TZID=Europe/Berlin:20260927T120000"))
	assert.Equal(t, "2026-09-25", day(events["night"]), "00:30 in Berlin is 22:30 UTC the day before")
	assert.Nil(t, events["night"].EndDate)
	assert.Equal(t, "2026-09-24", day(events["late"]))
	assert.Equal(t, "2026-09-25", day(events["allday"]))
	assert.Equal(t, "2026-09-04", day(events["weekly#20260903T223000Z"]))
	assert.Equal(t, "2026-09-11", day(events["weekly#20260910T223000Z"]))
	require.NotNil(t, events["trip"].EndDate)
	assert.Equal(t, "2026-09-27", events["trip"].EndDate.Format(time.DateOnly))

	// The clocks go back on 25.10., which makes the event an hour longer; it still ends with the 26th.
	autumn := parse("", event("autumn", "DTSTART;TZID=Europe/Berlin:20261024T003000\nDTEND;TZID=Europe/Berlin:20261027T000000"))["autumn"]
	require.NotNil(t, autumn.EndDate)
	assert.Equal(t, "2026-10-26", autumn.EndDate.Format(time.DateOnly))

	// A feed that writes its times in UTC names the zone they are meant in.
	utc := parse("X-WR-TIMEZONE:Europe/Berlin\n", event("night", "DTSTART:20260924T223000Z")+event("floating", "DTSTART:20260925T003000"))
	assert.Equal(t, "2026-09-25", day(utc["night"]))
	assert.Equal(t, "2026-09-25", day(utc["floating"]), "a time without a zone is local as written")
	assert.Equal(t, "2026-09-24", day(parse("", event("night", "DTSTART:20260924T223000Z"))["night"]), "UTC without a named zone stays UTC")

	// The hash of an event whose day does not move stays what it was; one that moves is synced again.
	instant := func(e calendarEvent, at time.Time) string { e.Date, e.at = at, time.Time{}; return e.contentHash() }
	assert.Equal(t, instant(events["late"], time.Date(2026, 9, 24, 21, 30, 0, 0, time.UTC)), events["late"].contentHash())
	assert.NotEqual(t, instant(events["night"], time.Date(2026, 9, 24, 22, 30, 0, 0, time.UTC)), events["night"].contentHash())
	assert.Equal(t, instant(events["night"], time.Date(2026, 9, 24, 22, 30, 0, 0, time.UTC)), events["night"].hashBeforeLocalDays())
}

func TestImportEventsMovesAnActivityFromTheWrongDayWithoutASecondOne(t *testing.T) {
	db := setupCalendarSyncTestDB(t)
	user := createCalendarTestUser(t, db)
	sub := newTestSubscription(t, db, calendarTestConfig(), user.ID, "https://example.com/cal.ics", "", "")

	// As synced before: the date is the moment in UTC, and the feed gives the event no UID.
	before := calendarEvent{Title: "Night train", Date: time.Date(2026, 9, 24, 22, 30, 0, 0, time.UTC)}
	before.UID = "derived-" + before.contentHash()
	_, err := importEvents(db, sub, []calendarEvent{before})
	require.NoError(t, err)

	now := calendarEvent{Title: "Night train", Date: time.Date(2026, 9, 25, 0, 30, 0, 0, time.UTC), at: before.Date}
	now.UID = "derived-" + now.contentHash()
	for _, want := range []CalendarSyncStats{{Updated: 1}, {Skipped: 1}} {
		stats, err := importEvents(db, sub, []calendarEvent{now})
		require.NoError(t, err)
		assert.Equal(t, want, stats)
	}

	var activities []models.Activity
	require.NoError(t, db.Find(&activities).Error)
	require.Len(t, activities, 1)
	assert.Equal(t, "2026-09-25", activities[0].Date.UTC().Format(time.DateOnly))
}

// A series that is moved comes back with a new key for every occurrence. Each
// activity moves with its occurrence; none gets a twin. What the feed sets (title,
// description, location, date) is the feed's again, as after any change to an
// event; the activity itself stays, and with it the contacts the user added.
func TestImportEventsMovesTheActivitiesOfARescheduledSeries(t *testing.T) {
	db := setupCalendarSyncTestDB(t)
	user := createCalendarTestUser(t, db)
	sub := newTestSubscription(t, db, calendarTestConfig(), user.ID, "https://example.com/cal.ics", "", "")

	first := time.Date(2026, 9, 7, 10, 0, 0, 0, time.UTC)
	seriesAt := func(start time.Time, weeks ...int) []calendarEvent {
		var events []calendarEvent
		for _, week := range weeks {
			at := start.AddDate(0, 0, 7*week)
			events = append(events, calendarEvent{UID: occurrenceUID("standup", at), Title: "Standup", Date: at, at: at})
		}
		return events
	}

	stats, err := importEvents(db, sub, seriesAt(first, 0, 1, 2, 3, 4))
	require.NoError(t, err)
	assert.Equal(t, CalendarSyncStats{Created: 5}, stats)

	// The user adds a contact to one of them.
	var second models.Activity
	require.NoError(t, db.Where("date = ?", first.AddDate(0, 0, 7)).First(&second).Error)
	guest := models.Contact{UserID: user.ID, Firstname: "Ada"}
	require.NoError(t, db.Create(&guest).Error)
	require.NoError(t, db.Model(&second).Association("Contacts").Append(&guest))

	// Moved by an hour. The first occurrence has left the sync window, a sixth entered it.
	later := first.Add(time.Hour)
	stats, err = importEvents(db, sub, seriesAt(later, 1, 2, 3, 4, 5))
	require.NoError(t, err)
	assert.Equal(t, CalendarSyncStats{Updated: 4, Created: 1}, stats)

	var activities []models.Activity
	require.NoError(t, db.Order("date").Find(&activities).Error)
	require.Len(t, activities, 6)
	// The one that left the window stays where it was: it is history.
	assert.Equal(t, first, activities[0].Date.UTC())
	for i, activity := range activities[1:] {
		assert.Equal(t, later.AddDate(0, 0, 7*(i+1)), activity.Date.UTC())
	}
	assert.Equal(t, second.ID, activities[1].ID, "the same activity, moved")
	assert.EqualValues(t, 1, db.Model(&activities[1]).Association("Contacts").Count(), "and its contact with it")

	// Nothing left to do, and no key points at two activities.
	stats, err = importEvents(db, sub, seriesAt(later, 1, 2, 3, 4, 5))
	require.NoError(t, err)
	assert.Equal(t, CalendarSyncStats{Skipped: 5}, stats)
}

// A series that only runs on, with the sync window moving along it, moves nothing.
func TestImportEventsLeavesPastOccurrencesOfAnUnchangedSeriesAlone(t *testing.T) {
	db := setupCalendarSyncTestDB(t)
	user := createCalendarTestUser(t, db)
	sub := newTestSubscription(t, db, calendarTestConfig(), user.ID, "https://example.com/cal.ics", "", "")

	first := time.Date(2026, 9, 7, 10, 0, 0, 0, time.UTC)
	window := func(days ...int) []calendarEvent {
		var events []calendarEvent
		for _, day := range days {
			at := first.AddDate(0, 0, day)
			events = append(events, calendarEvent{UID: occurrenceUID("daily", at), Title: "Walk", Date: at, at: at})
		}
		return events
	}
	_, err := importEvents(db, sub, window(0, 1, 2))
	require.NoError(t, err)

	stats, err := importEvents(db, sub, window(1, 2, 3))
	require.NoError(t, err)
	assert.Equal(t, CalendarSyncStats{Skipped: 2, Created: 1}, stats)

	// One occurrence in the window: the one that just left it is a day away, not this one.
	stats, err = importEvents(db, sub, window(4))
	require.NoError(t, err)
	assert.Equal(t, CalendarSyncStats{Created: 1}, stats)

	var count int64
	require.NoError(t, db.Model(&models.Activity{}).Count(&count).Error)
	assert.EqualValues(t, 5, count)
}

// A rule that repeats every second has millions of occurrences in the window.
// Only the first ones are built, and quickly.
func TestExtractEventsBoundsARuleThatRepeatsEverySecond(t *testing.T) {
	feed := func(start string) *ical.Calendar {
		cal, err := ical.NewDecoder(strings.NewReader("BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//Test//EN\n" +
			"BEGIN:VEVENT\nUID:flood\nSUMMARY:Flood\nDTSTART:" + start + "\nRRULE:FREQ=SECONDLY\nEND:VEVENT\nEND:VCALENDAR\n")).Decode()
		require.NoError(t, err)
		return cal
	}
	from, to := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)

	begin := time.Now()
	events := extractEvents(feed("20260901T000000Z"), from, to)
	assert.Len(t, events, maxOccurrencesPerEvent)
	assert.Equal(t, from.Add(99*time.Second), events[len(events)-1].Date)

	// Begun long before the window, the rule is given up on instead of walked for minutes.
	assert.Empty(t, extractEvents(feed("20200101T000000Z"), from, to))
	assert.Less(t, time.Since(begin), 5*time.Second)
}

// Many such events share one allowance for the feed, instead of each walking to
// its own limit.
func TestExtractEventsBoundsTheWalkOfAWholeFeed(t *testing.T) {
	var feed strings.Builder
	feed.WriteString("BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//Test//EN\n")
	for i := range 200 {
		fmt.Fprintf(&feed, "BEGIN:VEVENT\nUID:flood-%d\nSUMMARY:Flood\nDTSTART:20200101T000000Z\nRRULE:FREQ=SECONDLY\nEND:VEVENT\n", i)
	}
	feed.WriteString("END:VCALENDAR\n")
	cal, err := ical.NewDecoder(strings.NewReader(feed.String())).Decode()
	require.NoError(t, err)

	steps := maxRecurrenceStepsPerFeed
	set := func() *rrule.Set {
		s, err := cal.Events()[0].RecurrenceSet(time.UTC)
		require.NoError(t, err)
		return s
	}
	from, to := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)
	for range 200 {
		occurrencesBetween(set(), from, to, &steps)
	}
	assert.Zero(t, steps, "200 events may not walk 200 times the limit of one")
	assert.Empty(t, extractEvents(cal, from, to))
}
