package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"meerkat/clock"
	"meerkat/config"
	"meerkat/httputil"
	"meerkat/i18n"
	"meerkat/logger"
	"meerkat/metrics"
	"meerkat/models"
	"meerkat/netguard"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-ical"
	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/caldav"
	"github.com/teambition/rrule-go"
	"gorm.io/gorm"
)

// Sentinel errors for calendar sync failures, mapped to API errors in the controller.
var (
	ErrCalendarInvalidURL     = errors.New("calendar URL is invalid")
	ErrCalendarUnauthorized   = errors.New("calendar authentication failed")
	ErrCalendarNotFound       = errors.New("calendar not found")
	ErrCalendarUnreachable    = errors.New("calendar could not be reached")
	ErrCalendarInvalidData    = errors.New("calendar returned data that could not be parsed")
	ErrCalendarTooLarge       = errors.New("calendar response exceeds the size limit")
	ErrCalendarPrivateAddress = errors.New("calendar URL resolves to a private or loopback address")

	// errCalendarQueryUnsupported triggers the plain .ics GET fallback.
	errCalendarQueryUnsupported = errors.New("calendar server does not support CalDAV queries")
)

const (
	maxCalendarResponseBytes = 20 * 1024 * 1024
	maxEventsPerSync         = 500
	maxOccurrencesPerEvent   = 100
	// maxRecurrenceSteps is how many occurrences of one rule are looked at to reach
	// the sync window: an hourly rule gets there from eleven years back.
	maxRecurrenceSteps = 100_000
	// maxRecurrenceStepsPerFeed is the same for all events of one calendar together.
	maxRecurrenceStepsPerFeed = 1_000_000
	calendarRequestTimeout    = 60 * time.Second
)

// CalendarSyncStats summarizes one sync run of a subscription.
type CalendarSyncStats struct {
	Created int `json:"created"`
	Updated int `json:"updated"`
	Skipped int `json:"skipped"`
}

type calendarEvent struct {
	UID         string
	Title       string
	Description string
	Location    string
	// Date is the start as the event's own zone reads it, written as UTC: an activity is
	// on the UTC day of its date, and an event at 00:30 in Berlin is on that day in Berlin.
	Date    time.Time
	EndDate *time.Time
	// at is the moment the event starts, or zero when Date is that moment.
	at             time.Time
	AttendeeEmails []string
}

func (e calendarEvent) contentHash() string { return e.hash(true) }

// hashBeforeLocalDays is the hash the event had while its date was the moment it starts.
func (e calendarEvent) hashBeforeLocalDays() string { return e.hash(false) }

func (e calendarEvent) hash(withDay bool) string {
	at := e.Date
	if !e.at.IsZero() {
		at = e.at
	}
	parts := []string{e.Title, e.Description, e.Location, at.UTC().Format(time.RFC3339)}
	// Only when the day differs, so the hashes of all other events stay what they were
	// and only the activities on the wrong day are written again.
	if day := e.Date.UTC().Format(time.DateOnly); withDay && day != at.UTC().Format(time.DateOnly) {
		parts = append(parts, day)
	}
	// Only when set, so the hashes of single-day events stay what they were.
	if e.EndDate != nil {
		parts = append(parts, e.EndDate.UTC().Format(time.RFC3339))
	}
	// Attendees are part of the hash so newly invited people get linked as
	// contacts on the next sync; sorted, since feeds don't order them stably.
	emails := append([]string(nil), e.AttendeeEmails...)
	sort.Strings(emails)
	sum := sha256.Sum256([]byte(strings.Join(append(parts, emails...), "\x1f")))
	return hex.EncodeToString(sum[:])
}

// CalendarSyncService imports events from CalDAV or plain iCalendar URLs as activities.
type CalendarSyncService struct {
	client *http.Client
}

// NewCalendarSyncService builds a sync service. When blockPrivateURLs is set,
// connections to private/loopback/link-local addresses are refused (SSRF
// protection for cloud deployments; self-hosted setups usually sync from LAN
// servers like Nextcloud, so this is opt-in via CALDAV_BLOCK_PRIVATE_URLS).
func NewCalendarSyncService(blockPrivateURLs bool) *CalendarSyncService {
	transport := &http.Transport{}
	if blockPrivateURLs {
		transport = netguard.NewTransport(ErrCalendarUnreachable, ErrCalendarPrivateAddress)
	}
	return &CalendarSyncService{
		client: &http.Client{
			Timeout:       calendarRequestTimeout,
			Transport:     &calendarRoundTripper{base: transport},
			CheckRedirect: httputil.KeepCredentialsOnRedirect,
		},
	}
}

// calendarRoundTripper maps HTTP auth/not-found responses to sentinel errors and
// caps the response body size, for both the CalDAV client and the GET fallback.
type calendarRoundTripper struct {
	base http.RoundTripper
}

func (t *calendarRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		resp.Body.Close()
		return nil, ErrCalendarUnauthorized
	case http.StatusNotFound, http.StatusGone:
		resp.Body.Close()
		return nil, ErrCalendarNotFound
	case http.StatusMethodNotAllowed, http.StatusNotImplemented:
		resp.Body.Close()
		return nil, errCalendarQueryUnsupported
	}
	resp.Body = &limitedBody{inner: resp.Body, remaining: maxCalendarResponseBytes, errTooLarge: ErrCalendarTooLarge}
	return resp, nil
}

// NormalizeCalendarURL validates the subscription URL and converts webcal:// to https://.
func NormalizeCalendarURL(rawURL string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, ErrCalendarInvalidURL
	}
	if strings.EqualFold(parsed.Scheme, "webcal") {
		parsed.Scheme = "https"
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, ErrCalendarInvalidURL
	}
	if parsed.Hostname() == "" {
		return nil, ErrCalendarInvalidURL
	}
	return parsed, nil
}

var calendarSubscriptionLocks sync.Map // subscription ID → *sync.Mutex

// SyncSubscription fetches the calendar and imports its events as activities.
// It updates the subscription's last-sync bookkeeping fields in the database.
func (s *CalendarSyncService) SyncSubscription(ctx context.Context, db *gorm.DB, cfg config.Config, sub *models.CalendarSubscription, clk clock.Clock) (CalendarSyncStats, error) {
	lock, _ := calendarSubscriptionLocks.LoadOrStore(sub.ID, &sync.Mutex{})
	mutex := lock.(*sync.Mutex)
	mutex.Lock()
	defer mutex.Unlock()

	stats, err := s.syncSubscription(ctx, db, cfg, sub, clk.Now())
	err = redactURLPassword(err, sub.URL)

	syncedAt := clk.Now().UTC() // after the fetch, which can take long
	sub.LastSyncedAt = &syncedAt
	if err != nil {
		sub.LastSyncStatus = models.CalendarSyncStatusError
		sub.LastSyncError = clampRunes(err.Error(), 500)
	} else {
		sub.LastSyncStatus = models.CalendarSyncStatusSuccess
		sub.LastSyncError = ""
	}
	if saveErr := db.Model(&models.CalendarSubscription{}).Where("id = ?", sub.ID).Updates(map[string]interface{}{
		"last_synced_at":   sub.LastSyncedAt,
		"last_sync_status": sub.LastSyncStatus,
		"last_sync_error":  sub.LastSyncError,
	}).Error; saveErr != nil {
		logger.Error().Err(saveErr).Uint("subscription_id", sub.ID).Msg("Failed to update calendar sync status")
	}

	return stats, err
}

// removes a password embedded in the subscription URL from error text
func redactURLPassword(err error, rawURL string) error {
	if err == nil {
		return nil
	}
	parsed, parseErr := url.Parse(strings.TrimSpace(rawURL))
	if parseErr != nil {
		return err
	}
	password, hasPassword := parsed.User.Password()
	if !hasPassword || password == "" {
		return err
	}
	message := strings.ReplaceAll(err.Error(), password, "xxxxx")
	if message == err.Error() {
		return err
	}
	return &redactedError{message: message, cause: err}
}

// redactedError preserves errors.Is/As matching while overriding the message.
type redactedError struct {
	message string
	cause   error
}

func (e *redactedError) Error() string { return e.message }
func (e *redactedError) Unwrap() error { return e.cause }

// Check fetches the subscription's calendar once and imports nothing: whether its URL
// answers with a calendar, with these credentials. For a subscription about to be saved.
func (s *CalendarSyncService) Check(ctx context.Context, cfg config.Config, sub *models.CalendarSubscription, now time.Time) error {
	_, err := s.fetchSubscription(ctx, cfg, sub, now)
	return redactURLPassword(err, sub.URL)
}

// fetchSubscription reads the events in the subscription's sync window from its calendar.
func (s *CalendarSyncService) fetchSubscription(ctx context.Context, cfg config.Config, sub *models.CalendarSubscription, now time.Time) ([]calendarEvent, error) {
	parsedURL, err := NormalizeCalendarURL(sub.URL)
	if err != nil {
		return nil, err
	}

	password, err := DecryptCredential(CredentialKeysOf(cfg), sub.PasswordEncrypted)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCalendarUnauthorized, err)
	}

	windowStart := now.AddDate(0, 0, -sub.PastDays).UTC()
	windowEnd := now.AddDate(0, 0, sub.FutureDays).UTC()
	return s.fetchEvents(ctx, parsedURL, sub.Username, password, windowStart, windowEnd)
}

func (s *CalendarSyncService) syncSubscription(ctx context.Context, db *gorm.DB, cfg config.Config, sub *models.CalendarSubscription, now time.Time) (CalendarSyncStats, error) {
	events, err := s.fetchSubscription(ctx, cfg, sub, now)
	if err != nil {
		return CalendarSyncStats{}, err
	}

	if len(events) > maxEventsPerSync {
		logger.Warn().Uint("subscription_id", sub.ID).Int("events", len(events)).Int("limit", maxEventsPerSync).
			Msg("Calendar returned more events than the per-sync limit, truncating")
		events = events[:maxEventsPerSync]
	}

	localizeUntitledEvents(db, sub.UserID, events)

	return importEvents(db, sub, events)
}

// localizeUntitledEvents fills empty event titles with a fallback in the
// subscription owner's language. Applied before hashing in importEvents, so a
// language change updates existing untitled activities on the next sync.
func localizeUntitledEvents(db *gorm.DB, userID uint, events []calendarEvent) {
	var user models.User
	if err := db.Select("language").First(&user, userID).Error; err != nil {
		logger.Warn().Err(err).Uint("user_id", userID).Msg("Could not load user language for calendar sync, using default")
	}
	title := i18n.T(user.Language, "calendar.untitledEvent")
	for i := range events {
		if events[i].Title == "" {
			events[i].Title = title
		}
	}
}

// fetchEvents retrieves events within the window, preferring a CalDAV
// calendar-query (server-side time-range filtering) and falling back to a
// plain GET for simple .ics exports. Events are window-filtered client-side
// in both cases since not all servers honor the filter.
func (s *CalendarSyncService) fetchEvents(ctx context.Context, calURL *url.URL, username, password string, windowStart, windowEnd time.Time) ([]calendarEvent, error) {
	var httpClient webdav.HTTPClient = s.client
	if username != "" || password != "" {
		httpClient = webdav.HTTPClientWithBasicAuth(s.client, username, password)
	}

	// URLs pointing directly at an .ics file are never CalDAV collections.
	if !strings.HasSuffix(strings.ToLower(calURL.Path), ".ics") {
		events, err := s.queryCalDAV(ctx, httpClient, calURL, windowStart, windowEnd)
		if err == nil {
			return filterEventsByWindow(events, windowStart, windowEnd), nil
		}
		if errors.Is(err, ErrCalendarUnauthorized) || errors.Is(err, ErrCalendarNotFound) ||
			errors.Is(err, ErrCalendarTooLarge) || errors.Is(err, ErrCalendarPrivateAddress) {
			return nil, err
		}
		logger.Debug().Err(err).Str("url", calURL.Redacted()).Msg("CalDAV query failed, falling back to plain GET")
	}

	events, err := s.fetchICS(ctx, httpClient, calURL, windowStart, windowEnd)
	if err != nil {
		return nil, err
	}
	return filterEventsByWindow(events, windowStart, windowEnd), nil
}

func (s *CalendarSyncService) queryCalDAV(ctx context.Context, httpClient webdav.HTTPClient, calURL *url.URL, windowStart, windowEnd time.Time) ([]calendarEvent, error) {
	client, err := caldav.NewClient(httpClient, calURL.String())
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCalendarInvalidURL, err)
	}

	query := &caldav.CalendarQuery{
		CompRequest: caldav.CalendarCompRequest{
			Name:     ical.CompCalendar,
			AllProps: true,
			Comps:    []caldav.CalendarCompRequest{{Name: ical.CompEvent, AllProps: true}},
		},
		CompFilter: caldav.CompFilter{
			Name: ical.CompCalendar,
			Comps: []caldav.CompFilter{{
				Name:  ical.CompEvent,
				Start: windowStart,
				End:   windowEnd,
			}},
		},
	}

	objects, err := client.QueryCalendar(ctx, calURL.Path, query)
	if err != nil {
		return nil, err
	}

	var events []calendarEvent
	for _, object := range objects {
		if object.Data == nil {
			continue
		}
		events = append(events, extractEvents(object.Data, windowStart, windowEnd)...)
	}
	return events, nil
}

func (s *CalendarSyncService) fetchICS(ctx context.Context, httpClient webdav.HTTPClient, calURL *url.URL, windowStart, windowEnd time.Time) ([]calendarEvent, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, calURL.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCalendarInvalidURL, err)
	}
	req.Header.Set("User-Agent", "MeerkatCRM/1.0 CalendarSync")
	req.Header.Set("Accept", "text/calendar, application/octet-stream, */*")

	resp, err := httpClient.Do(req)
	if err != nil {
		if isCalendarSentinel(err) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: %v", ErrCalendarUnreachable, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%w: server returned status %d", ErrCalendarUnreachable, resp.StatusCode)
	}

	var events []calendarEvent
	decoder := ical.NewDecoder(resp.Body)
	for calendars := 0; ; calendars++ {
		cal, err := decoder.Decode()
		if err == io.EOF {
			if calendars == 0 {
				// An empty answer is not a calendar without events; that one still has its frame.
				return nil, fmt.Errorf("%w: the response holds no calendar", ErrCalendarInvalidData)
			}
			break
		}
		if err != nil {
			if errors.Is(err, ErrCalendarTooLarge) {
				return nil, ErrCalendarTooLarge
			}
			// Tolerate trailing garbage after at least one valid calendar.
			if len(events) > 0 {
				break
			}
			return nil, fmt.Errorf("%w: %v", ErrCalendarInvalidData, err)
		}
		events = append(events, extractEvents(cal, windowStart, windowEnd)...)
	}
	return events, nil
}

func isCalendarSentinel(err error) bool {
	return errors.Is(err, ErrCalendarUnauthorized) || errors.Is(err, ErrCalendarNotFound) ||
		errors.Is(err, ErrCalendarTooLarge) || errors.Is(err, ErrCalendarPrivateAddress) ||
		errors.Is(err, errCalendarQueryUnsupported)
}

// extractEvents converts parsed iCalendar data to internal events. Recurring
// events are expanded into one event per occurrence inside the sync window
// (masters usually carry a DTSTART far in the past, so they would otherwise
// never survive the window filter). Recurrence overrides (RECURRENCE-ID)
// replace their master's occurrence and are imported at their own start time.
// Events that cannot be interpreted (missing/broken DTSTART) are skipped
// instead of failing the whole sync; an empty calendar simply yields no events.
func extractEvents(cal *ical.Calendar, windowStart, windowEnd time.Time) []calendarEvent {
	recurrenceSteps, feedAllowanceSpent := maxRecurrenceStepsPerFeed, false
	// Collect overridden occurrences per UID first, so the master expansion
	// below skips them (also for cancelled overrides, which delete a single
	// occurrence).
	overridden := make(map[string]map[string]struct{})
	for _, icalEvent := range cal.Events() {
		ridProp := icalEvent.Props.Get(ical.PropRecurrenceID)
		if ridProp == nil {
			continue
		}
		rid, err := ridProp.DateTime(time.UTC)
		if err != nil {
			continue
		}
		uid := propText(icalEvent.Props, ical.PropUID)
		if overridden[uid] == nil {
			overridden[uid] = make(map[string]struct{})
		}
		overridden[uid][occurrenceKey(rid)] = struct{}{}
	}

	// A feed that writes its times in UTC (Google does) names the zone they are meant in.
	var feedZone *time.Location
	if name := propText(cal.Props, "X-WR-TIMEZONE"); name != "" {
		feedZone, _ = time.LoadLocation(name)
	}

	var events []calendarEvent
	add := func(event calendarEvent) {
		if event.UID == "" {
			// RFC 5545 requires a UID but some exports omit it; derive a
			// stable pseudo-UID so re-syncs still deduplicate.
			event.UID = "derived-" + event.contentHash()
		}
		events = append(events, event)
	}

	for _, icalEvent := range cal.Events() {
		if status, err := icalEvent.Status(); err == nil && status == ical.EventCancelled {
			continue
		}

		date, err := icalEvent.DateTimeStart(time.UTC)
		if err != nil || date.IsZero() {
			logger.Debug().Err(err).Msg("Skipping calendar event without usable DTSTART")
			continue
		}

		uid := propText(icalEvent.Props, ical.PropUID)
		event := calendarEvent{
			UID:            uid,
			Title:          clampRunes(propText(icalEvent.Props, ical.PropSummary), 200),
			Description:    clampRunes(propText(icalEvent.Props, ical.PropDescription), 2000),
			Location:       clampRunes(propText(icalEvent.Props, ical.PropLocation), 300),
			AttendeeEmails: extractAttendeeEmails(icalEvent.Props),
		}
		// The zone the event is read in: its own (TZID, or none for an all-day or floating
		// time), and the feed's for a time written in UTC.
		zone := date.Location()
		if start := icalEvent.Props.Get(ical.PropDateTimeStart); feedZone != nil && start != nil && strings.HasSuffix(start.Value, "Z") {
			zone = feedZone
		}
		var length time.Duration
		if end, err := icalEvent.DateTimeEnd(time.UTC); err == nil && end.After(date) {
			length = end.Sub(date)
		}
		// at places an event that starts at the given moment. Its length is measured on the
		// zone's clock too, where a day with a change of daylight saving time is still a day.
		at := func(e calendarEvent, start time.Time) calendarEvent {
			e.Date, e.at = wallClock(start, zone), start.UTC()
			e.EndDate = lastDay(e.Date, wallClock(start.Add(length), zone).Sub(e.Date))
			return e
		}
		event = at(event, date)

		if ridProp := icalEvent.Props.Get(ical.PropRecurrenceID); ridProp != nil {
			rid, err := ridProp.DateTime(time.UTC)
			if err != nil {
				logger.Debug().Err(err).Msg("Skipping recurrence override with unusable RECURRENCE-ID")
				continue
			}
			// Keyed by the occurrence it replaces, so a moved occurrence keeps
			// updating the same activity across syncs.
			event.UID = occurrenceUID(uid, rid)
			add(event)
			continue
		}

		recurrence, err := icalEvent.RecurrenceSet(time.UTC)
		if err != nil {
			logger.Debug().Err(err).Msg("Could not parse recurrence rule, importing the event's first occurrence only")
		}
		if recurrence == nil {
			add(event)
			continue
		}

		occurrences, complete := occurrencesBetween(recurrence, windowStart, windowEnd, &recurrenceSteps)
		switch {
		case complete:
		case recurrenceSteps > 0:
			logger.Warn().Str("uid", uid).Int("steps", maxRecurrenceSteps).Int("imported", len(occurrences)).
				Msg("Recurring event repeats too often to walk from its start through the sync window, its occurrences are missing or incomplete")
		case !feedAllowanceSpent:
			// Said once: every recurring event after this one gets no walk at all.
			feedAllowanceSpent = true
			logger.Warn().Str("uid", uid).Int("steps", maxRecurrenceStepsPerFeed).
				Msg("The calendar's recurring events used up the walk allowed for one feed, the occurrences of this and of later recurring events are missing or incomplete")
		}
		for _, occurrence := range occurrences {
			if _, replaced := overridden[uid][occurrenceKey(occurrence)]; replaced {
				continue
			}
			instance := at(event, occurrence)
			instance.UID = occurrenceUID(uid, occurrence)
			add(instance)
		}
	}
	return events
}

// occurrencesBetween returns the first maxOccurrencesPerEvent occurrences of a
// recurrence from start to end, both included. It walks the rule instead of asking
// for the whole window: a rule that repeats every second has millions of
// occurrences in it, and building them all took seconds and hundreds of megabytes
// for one event. The walk itself is bounded too, for such a rule that began long
// before the window: complete is false when the walk was given up before the rule
// ended, left the window or filled the limit of occurrences.
//
// steps is what is left of the walk allowed for the whole calendar: a feed can
// hold thousands of such events, and each one walked to its own limit would keep a
// processor busy for minutes.
func occurrencesBetween(recurrence *rrule.Set, start, end time.Time, steps *int) (occurrences []time.Time, complete bool) {
	next := recurrence.Iterator()
	for range min(maxRecurrenceSteps, *steps) {
		*steps--
		occurrence, ok := next()
		if !ok || occurrence.After(end) {
			return occurrences, true
		}
		if occurrence.Before(start) {
			continue
		}
		occurrences = append(occurrences, occurrence)
		if len(occurrences) == maxOccurrencesPerEvent {
			return occurrences, true
		}
	}
	return occurrences, false
}

// wallClock is the date and time t has in zone, written as UTC.
func wallClock(t time.Time, zone *time.Location) time.Time {
	t = t.In(zone)
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
}

// lastDay is the last day an event of the given length covers, or nil for an event of one
// day. An event shorter than a day is one too, even past midnight: an evening out is not a
// trip. The end of an event is exclusive, so one ending at midnight does not cover the day
// that starts there.
func lastDay(start time.Time, length time.Duration) *time.Time {
	if length < 24*time.Hour {
		return nil
	}
	end := start.Add(length - time.Second)
	last, _ := models.ActivityEndDate(start, &end)
	return last
}

func occurrenceKey(t time.Time) string {
	return t.UTC().Format("20060102T150405Z")
}

// occurrenceUID gives each occurrence of a recurring event its own import
// identity, so every occurrence maps to its own activity.
func occurrenceUID(uid string, occurrence time.Time) string {
	if uid == "" {
		return ""
	}
	return uid + "#" + occurrenceKey(occurrence)
}

func propText(props ical.Props, name string) string {
	text, err := props.Text(name)
	if err != nil {
		if prop := props.Get(name); prop != nil {
			return strings.TrimSpace(prop.Value)
		}
		return ""
	}
	return strings.TrimSpace(text)
}

func extractAttendeeEmails(props ical.Props) []string {
	seen := make(map[string]struct{})
	var emails []string
	collect := func(prop ical.Prop) {
		value := strings.TrimSpace(prop.Value)
		if !strings.HasPrefix(strings.ToLower(value), "mailto:") {
			return
		}
		email := strings.ToLower(strings.TrimSpace(value[len("mailto:"):]))
		if email == "" {
			return
		}
		if _, ok := seen[email]; ok {
			return
		}
		seen[email] = struct{}{}
		emails = append(emails, email)
	}

	for _, prop := range props.Values(ical.PropAttendee) {
		collect(prop)
	}
	if organizer := props.Get(ical.PropOrganizer); organizer != nil {
		collect(*organizer)
	}
	return emails
}

func filterEventsByWindow(events []calendarEvent, start, end time.Time) []calendarEvent {
	filtered := events[:0]
	for _, event := range events {
		// An event over several days counts until its last day is over, so a trip that
		// began before the window and is still running is kept.
		last := event.Date
		if event.EndDate != nil {
			last = event.EndDate.AddDate(0, 0, 1)
		}
		if last.Before(start) || event.Date.After(end) {
			continue
		}
		filtered = append(filtered, event)
	}
	return filtered
}

// importEvents upserts events into activities, keyed by UID through
// CalendarEventLink. Existing unchanged events are skipped, changed events
// update their activity, and activities the user deleted are not re-imported.
func importEvents(db *gorm.DB, sub *models.CalendarSubscription, events []calendarEvent) (CalendarSyncStats, error) {
	contactsByEmail, err := loadContactsByEmail(db, sub.UserID, events)
	if err != nil {
		return CalendarSyncStats{}, err
	}

	feedUIDs := make(map[string]struct{}, len(events))
	for _, event := range events {
		feedUIDs[event.UID] = struct{}{}
	}

	series := newSeriesIndex(sub.ID, feedUIDs)

	var stats CalendarSyncStats
	err = db.Transaction(func(tx *gorm.DB) error {
		for _, event := range events {
			hash := event.contentHash()

			var link models.CalendarEventLink
			err := tx.Where("subscription_id = ? AND uid = ?", sub.ID, event.UID).First(&link).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				// Some feeds regenerate every UID on each request (common for
				// dynamically generated .ics exports). Match unchanged events
				// by content and adopt the new UID instead of duplicating them.
				// Links whose UID still appears in the feed belong to another
				// event that merely has identical content; leave those alone.
				// An event that was synced on the wrong day has its earlier hash:
				// its link is adopted too, and its activity then updated below.
				var candidates []models.CalendarEventLink
				if err := tx.Where("subscription_id = ? AND content_hash IN ?", sub.ID, []string{hash, event.hashBeforeLocalDays()}).Order("id").Find(&candidates).Error; err != nil {
					return err
				}
				adopted := false
				for _, candidate := range candidates {
					if _, inFeed := feedUIDs[candidate.UID]; inFeed {
						continue
					}
					candidate.UID = event.UID
					if err := tx.Save(&candidate).Error; err != nil {
						return err
					}
					if candidate.ContentHash == hash {
						stats.Skipped++
						adopted = true
					} else {
						link, err = candidate, nil
					}
					break
				}
				if adopted {
					continue
				}
			}
			if errors.Is(err, gorm.ErrRecordNotFound) {
				// An occurrence of a series is keyed by its time, so a series that
				// was moved comes back with new keys. The occurrence it had near
				// this one, now gone from the feed, is this one before the move:
				// its activity is moved with it instead of getting a twin.
				moved, findErr := series.movedOccurrence(tx, event.UID)
				if findErr != nil {
					return findErr
				}
				if moved != nil {
					moved.UID = event.UID
					if err := tx.Save(moved).Error; err != nil {
						return err
					}
					link, err = *moved, nil
				}
			}
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}

			if errors.Is(err, gorm.ErrRecordNotFound) {
				activity := models.Activity{
					UserID:      sub.UserID,
					Title:       event.Title,
					Description: event.Description,
					Location:    event.Location,
					Date:        event.Date,
					EndDate:     event.EndDate,
				}
				if err := tx.Create(&activity).Error; err != nil {
					return err
				}
				if contacts := matchContacts(contactsByEmail, event.AttendeeEmails); len(contacts) > 0 {
					if err := tx.Model(&activity).Association("Contacts").Append(contacts); err != nil {
						return err
					}
				}
				if err := tx.Create(&models.CalendarEventLink{
					SubscriptionID: sub.ID,
					UserID:         sub.UserID,
					UID:            event.UID,
					ActivityID:     activity.ID,
					ContentHash:    hash,
				}).Error; err != nil {
					return err
				}
				stats.Created++
				continue
			}

			if link.ContentHash == hash {
				stats.Skipped++
				continue
			}

			var activity models.Activity
			err = tx.Unscoped().Where("id = ? AND user_id = ?", link.ActivityID, sub.UserID).First(&activity).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if errors.Is(err, gorm.ErrRecordNotFound) || activity.DeletedAt.Valid {
				// The user deleted the imported activity; respect that.
				stats.Skipped++
				continue
			}

			activity.Title = event.Title
			activity.Description = event.Description
			activity.Location = event.Location
			activity.Date = event.Date
			activity.EndDate = event.EndDate
			if err := tx.Save(&activity).Error; err != nil {
				return err
			}
			if contacts := matchContacts(contactsByEmail, event.AttendeeEmails); len(contacts) > 0 {
				// Only add newly matched contacts; never remove user-managed links.
				if err := tx.Model(&activity).Association("Contacts").Append(contacts); err != nil {
					return err
				}
			}
			link.ContentHash = hash
			if err := tx.Save(&link).Error; err != nil {
				return err
			}
			stats.Updated++
		}
		return nil
	})
	if err != nil {
		return CalendarSyncStats{}, fmt.Errorf("failed to import calendar events: %w", err)
	}
	return stats, nil
}

// splitOccurrenceUID undoes occurrenceUID: the series' UID and the occurrence's time.
func splitOccurrenceUID(uid string) (base string, at time.Time, ok bool) {
	i := strings.LastIndex(uid, "#")
	if i <= 0 {
		return "", time.Time{}, false
	}
	at, err := time.Parse("20060102T150405Z", uid[i+1:])
	if err != nil {
		return "", time.Time{}, false
	}
	return uid[:i], at, true
}

// seriesIndex finds, for an occurrence the feed has and the database does not, the
// link of the occurrence it was before its series was moved (see importEvents).
type seriesIndex struct {
	subscriptionID uint
	// reach is, per series, how far an occurrence may have moved and still be
	// taken for the same one: half the shortest distance between two occurrences
	// in the feed, so that it is never nearer to a neighbour's old time. A series
	// moved further than that (a weekly one from Monday to Friday) is not
	// recognized: its occurrences are imported as new activities next to the old.
	reach map[string]time.Duration
	// gone holds, per series, the links whose occurrence the feed no longer has.
	// Loaded on first use; a link is removed once it was handed out.
	gone   map[string][]models.CalendarEventLink
	loaded bool
	inFeed map[string]struct{}
}

func newSeriesIndex(subscriptionID uint, feedUIDs map[string]struct{}) *seriesIndex {
	times := map[string][]time.Time{}
	for uid := range feedUIDs {
		if base, at, ok := splitOccurrenceUID(uid); ok {
			times[base] = append(times[base], at)
		}
	}
	reach := make(map[string]time.Duration, len(times))
	for base, ts := range times {
		slices.SortFunc(ts, func(a, b time.Time) int { return a.Compare(b) })
		// A single occurrence says nothing about the rhythm: half a day then.
		shortest := 24 * time.Hour
		for i := 1; i < len(ts); i++ {
			if gap := ts[i].Sub(ts[i-1]); i == 1 || gap < shortest {
				shortest = gap
			}
		}
		reach[base] = shortest / 2
	}
	return &seriesIndex{subscriptionID: subscriptionID, reach: reach, inFeed: feedUIDs}
}

// movedOccurrence returns the link to adopt for the occurrence uid, or nil.
func (s *seriesIndex) movedOccurrence(tx *gorm.DB, uid string) (*models.CalendarEventLink, error) {
	base, at, ok := splitOccurrenceUID(uid)
	if !ok {
		return nil, nil
	}
	if !s.loaded {
		var links []models.CalendarEventLink
		if err := tx.Where("subscription_id = ? AND uid LIKE ?", s.subscriptionID, "%#%").Order("id").Find(&links).Error; err != nil {
			return nil, err
		}
		s.gone = map[string][]models.CalendarEventLink{}
		for _, link := range links {
			if _, still := s.inFeed[link.UID]; still {
				continue
			}
			if linkBase, _, ok := splitOccurrenceUID(link.UID); ok {
				s.gone[linkBase] = append(s.gone[linkBase], link)
			}
		}
		s.loaded = true
	}

	nearest, distance := -1, s.reach[base]
	for i, link := range s.gone[base] {
		_, was, _ := splitOccurrenceUID(link.UID)
		if d := at.Sub(was).Abs(); d < distance {
			nearest, distance = i, d
		}
	}
	if nearest < 0 {
		return nil, nil
	}
	link := s.gone[base][nearest]
	s.gone[base] = slices.Delete(s.gone[base], nearest, nearest+1)
	return &link, nil
}

// loadContactsByEmail maps every attendee email appearing in events to the
// user's contacts, matching against both the primary and additional emails.
func loadContactsByEmail(db *gorm.DB, userID uint, events []calendarEvent) (map[string]models.Contact, error) {
	needed := make(map[string]struct{})
	for _, event := range events {
		for _, email := range event.AttendeeEmails {
			needed[email] = struct{}{}
		}
	}
	if len(needed) == 0 {
		return nil, nil
	}

	var contacts []models.Contact
	if err := db.Where("user_id = ?", userID).Find(&contacts).Error; err != nil {
		return nil, err
	}

	byEmail := make(map[string]models.Contact)
	for _, contact := range contacts {
		addresses := make([]string, 0, len(contact.Emails)+1)
		if contact.Email != "" {
			addresses = append(addresses, contact.Email)
		}
		for _, email := range contact.Emails {
			addresses = append(addresses, email.Value)
		}
		for _, address := range addresses {
			address = strings.ToLower(strings.TrimSpace(address))
			if _, wanted := needed[address]; !wanted {
				continue
			}
			if _, taken := byEmail[address]; !taken {
				byEmail[address] = contact
			}
		}
	}
	return byEmail, nil
}

func matchContacts(byEmail map[string]models.Contact, emails []string) []models.Contact {
	if len(byEmail) == 0 {
		return nil
	}
	seen := make(map[uint]struct{})
	var contacts []models.Contact
	for _, email := range emails {
		contact, ok := byEmail[email]
		if !ok {
			continue
		}
		if _, dup := seen[contact.ID]; dup {
			continue
		}
		seen[contact.ID] = struct{}{}
		contacts = append(contacts, contact)
	}
	return contacts
}

func clampRunes(value string, maxRunes int) string {
	value = strings.TrimSpace(value)
	runes := []rune(value)
	if len(runes) <= maxRunes {
		return value
	}
	return string(runes[:maxRunes])
}

// SyncAllCalendars syncs every enabled subscription. Failures on one
// subscription are recorded on it and do not stop the others.
func SyncAllCalendars(db *gorm.DB, cfg config.Config, clk clock.Clock) {
	var subscriptions []models.CalendarSubscription
	if err := db.Where("sync_enabled = ? AND user_id IN (SELECT id FROM users WHERE deleted_at IS NULL)", true).Find(&subscriptions).Error; err != nil {
		logger.Error().Err(err).Msg("Failed to load calendar subscriptions for scheduled sync")
		return
	}
	if len(subscriptions) == 0 {
		return
	}

	service := NewCalendarSyncService(cfg.CalDAVBlockPrivateURLs)
	for i := range subscriptions {
		sub := &subscriptions[i]
		ctx, cancel := context.WithTimeout(context.Background(), calendarRequestTimeout)
		stats, err := service.SyncSubscription(ctx, db, cfg, sub, clk)
		cancel()
		if err != nil {
			logger.Warn().Err(err).Uint("subscription_id", sub.ID).Uint("user_id", sub.UserID).
				Msg("Scheduled calendar sync failed")
			continue
		}
		logger.Info().Uint("subscription_id", sub.ID).
			Int("created", stats.Created).Int("updated", stats.Updated).Int("skipped", stats.Skipped).
			Msg("Scheduled calendar sync completed")
	}
}

// SyncCalendarsWithRateLimit wraps SyncAllCalendars with the shared job lock so
// rapid restarts or multiple instances don't sync repeatedly.
func SyncCalendarsWithRateLimit(db *gorm.DB, cfg config.Config, clk clock.Clock) {
	minInterval := time.Duration(cfg.CalDAVSyncIntervalHours)*time.Hour - 30*time.Minute
	if minInterval < 30*time.Minute {
		minInterval = 30 * time.Minute
	}

	acquired, err := acquireJobLock(db, models.JobNameCalendarSync, minInterval, clock.Real().Now())
	if err != nil {
		logger.Error().Err(err).Msg("Error checking calendar sync job lock")
		metrics.JobResult(JobCalendarSync, metrics.ResultFailure)
		return
	}
	if !acquired {
		metrics.JobResult(JobCalendarSync, metrics.ResultSkipped)
		logger.Info().Msg("Skipping calendar sync job - rate limited")
		return
	}

	SyncAllCalendars(db, cfg, clk)

	if err := releaseJobLock(db, models.JobNameCalendarSync, true, clock.Real().Now()); err != nil {
		logger.Error().Err(err).Msg("Error releasing calendar sync job lock")
	}
	metrics.JobResult(JobCalendarSync, metrics.ResultSuccess)
}
