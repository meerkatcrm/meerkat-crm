package controllers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"meerkat/config"
	"meerkat/models"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"

	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupRouter() (*gorm.DB, *gin.Engine) {
	gin.SetMode(gin.ReleaseMode)

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		panic("failed to connect database")
	}

	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)

	db.AutoMigrate(&models.Contact{}, &models.Activity{}, &models.Note{}, &models.Image{}, models.Relationship{}, models.Reminder{}, models.User{}, models.Webhook{}, models.WebhookDelivery{}, &models.EmailOutbox{}, &models.EmploymentHistory{}, &models.LifeEvent{}, &models.Gift{}, &models.Circle{}, &models.CardDAVGroup{}, &models.CardDAVSyncState{})
	// The search indexes are SQL-only (FTS5 tables and triggers), so build them from the real migrations
	for _, migration := range []string{"000041_add_fts_search", "000049_search_all_contact_fields", "000059_add_gifts_search", "000062_search_contact_social_profiles"} {
		ftsSQL, err := os.ReadFile("../database/migrations/" + migration + ".up.sql")
		if err != nil {
			panic(err)
		}
		if err := db.Exec(string(ftsSQL)).Error; err != nil {
			panic(err)
		}
	}

	user := models.User{Username: "tester", Password: "password123", Email: "tester@example.com"}
	if err := db.Create(&user).Error; err != nil {
		panic("failed to seed user")
	}

	router := gin.Default()
	router.Use(func(c *gin.Context) {
		c.Set("db", db)
		c.Set("userID", user.ID)
		c.Next()
	})

	return db, router
}

func TestCreateActivity(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	contacts := []models.Contact{
		{
			UserID:    user.ID,
			Firstname: "John",
			Lastname:  "Doe",
		},
		{
			UserID:    user.ID,
			Firstname: "Jane",
			Lastname:  "Smith",
		},
	}

	db.Create(&contacts[0])
	db.Create(&contacts[1])

	activityPayload := ActivityBody{
		Title:       "Great activity",
		Description: "A fun get-together.",
		Location:    "Somewhere out there",
		Date:        time.Now().AddDate(0, 0, 1),
		ContactIDs:  []uint{contacts[0].ID, contacts[1].ID},
	}
	jsonValue, _ := json.Marshal(activityPayload)

	req, _ := http.NewRequest("POST", "/activities", bytes.NewBuffer(jsonValue))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var responseBody map[string]any
	json.Unmarshal(w.Body.Bytes(), &responseBody)
	assert.Equal(t, "Activity created successfully", responseBody["message"])
}

func TestGetActivitiesForContact(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	// Create a contact
	contact := models.Contact{
		UserID:    user.ID,
		Firstname: "John",
		Lastname:  "Doe",
	}
	db.Create(&contact)

	// Create some activities
	activity1 := models.Activity{
		UserID:      user.ID,
		Title:       "Activity One",
		Description: "First activity",
		Location:    "Location One",
		Date:        time.Now().AddDate(0, 0, 1),
	}
	activity2 := models.Activity{
		UserID:      user.ID,
		Title:       "Activity Two",
		Description: "Second activity",
		Location:    "Location Two",
		Date:        time.Now().AddDate(0, 0, 2),
	}
	db.Create(&activity1)
	db.Create(&activity2)

	// Associate the contact with the activities
	db.Model(&activity1).Association("Contacts").Append(&contact)
	db.Model(&activity2).Association("Contacts").Append(&contact)

	// Make the request to get activities for the contact
	req, _ := http.NewRequest("GET", "/contacts/"+strconv.Itoa(int(contact.ID))+"/activities", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var responseBody map[string]any
	json.Unmarshal(w.Body.Bytes(), &responseBody)
	assert.Len(t, responseBody["activities"], 2) // Should return both activities for the contact
}

func TestGetActivities(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	// Create some activities
	activity1 := models.Activity{
		UserID:      user.ID,
		Title:       "Activity One",
		Description: "First activity",
		Location:    "Location One",
		Date:        time.Now().AddDate(0, 0, 1),
	}
	activity2 := models.Activity{
		UserID:      user.ID,
		Title:       "Activity Two",
		Description: "Second activity",
		Location:    "Location Two",
		Date:        time.Now().AddDate(0, 0, 2),
	}
	db.Create(&activity1)
	db.Create(&activity2)

	// Make the request to get all activities
	req, _ := http.NewRequest("GET", "/activities", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var responseBody map[string]any
	json.Unmarshal(w.Body.Bytes(), &responseBody)
	assert.Len(t, responseBody["activities"], 2)
	assert.EqualValues(t, 2, responseBody["total"])
	assert.EqualValues(t, 1, responseBody["page"])
}

func TestGetActivitiesSearchByContact(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	contact := models.Contact{UserID: user.ID, Firstname: "Search", Lastname: "Target"}
	db.Create(&contact)

	activityWithContact := models.Activity{
		UserID:      user.ID,
		Title:       "Targeted Activity",
		Description: "Includes contact",
		Date:        time.Now().AddDate(0, 0, 1),
	}
	activityWithoutContact := models.Activity{
		UserID:      user.ID,
		Title:       "Other Activity",
		Description: "No matching contact",
		Date:        time.Now().AddDate(0, 0, 2),
	}
	db.Create(&activityWithContact)
	db.Create(&activityWithoutContact)
	db.Model(&activityWithContact).Association("Contacts").Append(&contact)

	req, _ := http.NewRequest("GET", "/activities?search=target", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var responseBody map[string]any
	json.Unmarshal(w.Body.Bytes(), &responseBody)

	activitiesRaw, ok := responseBody["activities"].([]any)
	if !ok {
		t.Fatalf("expected activities array in response")
	}
	assert.Len(t, activitiesRaw, 1)
	assert.EqualValues(t, 1, responseBody["total"])
}

func TestGetActivitiesSearchLiteralWildcards(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	db.Create(&models.Activity{UserID: user.ID, Title: "file_share sync", Date: time.Now()})
	db.Create(&models.Activity{UserID: user.ID, Title: "fileXshare sync", Date: time.Now()})

	req, _ := http.NewRequest("GET", "/activities?search="+url.QueryEscape("file_share"), nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var responseBody map[string]any
	json.Unmarshal(w.Body.Bytes(), &responseBody)
	assert.EqualValues(t, 1, responseBody["total"])
}

func TestGetActivity(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	// Create an activity
	activity := models.Activity{
		UserID:      user.ID,
		Title:       "Activity One",
		Description: "First activity",
		Location:    "Location One",
		Date:        time.Now().AddDate(0, 0, 1),
	}
	db.Create(&activity)

	// Make the request to get the activity by ID
	req, _ := http.NewRequest("GET", "/activities/"+strconv.Itoa(int(activity.ID)), nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var responseBody models.Activity
	json.Unmarshal(w.Body.Bytes(), &responseBody)
	assert.Equal(t, activity.Title, responseBody.Title)
}

func TestUpdateActivity(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	// Create an activity
	activity := models.Activity{
		UserID:      user.ID,
		Title:       "Activity One",
		Description: "First activity",
		Location:    "Location One",
		Date:        time.Now().AddDate(0, 0, 1),
	}
	db.Create(&activity)

	// Update activity details
	activityUpdate := ActivityBody{
		Title:       "Updated Activity",
		Description: "Updated description",
		Location:    "Updated location",
		Date:        time.Now(),
		ContactIDs:  []uint{},
	}
	jsonValue, _ := json.Marshal(activityUpdate)

	// Make the request to update the activity
	req, _ := http.NewRequest("PUT", "/activities/"+strconv.Itoa(int(activity.ID)), bytes.NewBuffer(jsonValue))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var responseBody models.Activity
	json.Unmarshal(w.Body.Bytes(), &responseBody)
	assert.Equal(t, activityUpdate.Title, responseBody.Title)
}

func TestDeleteActivity(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	// Create an activity
	activity := models.Activity{
		UserID:      user.ID,
		Title:       "Activity One",
		Description: "First activity",
		Location:    "Location One",
		Date:        time.Now().AddDate(0, 0, 1),
	}
	db.Create(&activity)

	// Make the request to delete the activity
	req, _ := http.NewRequest("DELETE", "/activities/"+strconv.Itoa(int(activity.ID)), nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var responseBody map[string]string
	json.Unmarshal(w.Body.Bytes(), &responseBody)
	assert.Equal(t, "Activity deleted", responseBody["message"])

	// Verify activity has been deleted
	var deletedActivity models.Activity
	result := db.First(&deletedActivity, activity.ID)
	assert.True(t, result.Error != nil) // This should return an error as it has been deleted
}

func TestActivityEndDate(t *testing.T) {
	db, router := setupRouter()
	mountContacts(router)

	day := func(d int) time.Time { return time.Date(2026, 7, d, 0, 0, 0, 0, time.UTC) }
	send := func(method, path string, date time.Time, end *time.Time) (int, models.Activity) {
		body, _ := json.Marshal(ActivityBody{Title: "Trip", Date: date, EndDate: end})
		req, _ := http.NewRequest(method, path, bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		var created struct {
			Activity models.Activity `json:"activity"`
		}
		json.Unmarshal(w.Body.Bytes(), &created)
		return w.Code, created.Activity
	}
	stored := func(id uint) *time.Time {
		var a models.Activity
		require.NoError(t, db.First(&a, id).Error)
		return a.EndDate
	}
	ptr := func(d time.Time) *time.Time { return &d }

	code, trip := send("POST", "/activities", day(10), ptr(day(14).Add(9*time.Hour)))
	require.Equal(t, http.StatusOK, code)
	require.NotNil(t, stored(trip.ID))
	assert.True(t, stored(trip.ID).Equal(day(14)), "the end date is stored as a day")

	code, _ = send("POST", "/activities", day(10), ptr(day(9)))
	assert.Equal(t, http.StatusBadRequest, code, "an end before the date is refused")

	code, sameDay := send("POST", "/activities", day(20), ptr(day(20).Add(time.Hour)))
	require.Equal(t, http.StatusOK, code)
	assert.Nil(t, stored(sameDay.ID), "an end on the same day is no range")

	listed := func(query string) []string {
		req, _ := http.NewRequest("GET", "/activities?"+query, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		var got struct {
			Activities []models.Activity `json:"activities"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		ids := []string{}
		for _, a := range got.Activities {
			ids = append(ids, strconv.Itoa(int(a.ID)))
		}
		return ids
	}
	tripID := strconv.Itoa(int(trip.ID))
	assert.Equal(t, []string{tripID}, listed("fromDate=2026-07-12&toDate=2026-07-13"), "a day inside the range matches")
	assert.Equal(t, []string{tripID}, listed("fromDate=2026-07-14&toDate=2026-07-19"), "the last day matches")
	assert.Empty(t, listed("fromDate=2026-07-15&toDate=2026-07-19"))
	assert.Empty(t, listed("toDate=2026-07-09"))

	code, _ = send("PUT", "/activities/"+tripID, day(10), ptr(day(9)))
	assert.Equal(t, http.StatusBadRequest, code)
	assert.NotNil(t, stored(trip.ID), "a refused update changes nothing")

	code, _ = send("PUT", "/activities/"+tripID, day(10), nil)
	require.Equal(t, http.StatusOK, code)
	assert.Nil(t, stored(trip.ID), "an update without an end date removes it")
}

// Contacts left out of an update stay; an empty list removes them all. The response
// names the contacts and carries nothing else of them.
func TestUpdateActivity_ContactsLeftOutStay(t *testing.T) {
	db := newTestDB(t)
	user := newTestUser(t, db, "owner", false)
	router := routerAs(db, user.ID, config.Config{})
	mountContacts(router)
	contact := models.Contact{UserID: user.ID, Firstname: "Ada", Lastname: "Lovelace", Nickname: "Countess", Email: "ada@example.com", Circles: []string{"Friends"}}
	require.NoError(t, db.Create(&contact).Error)
	path := "/activities"

	w := doJSON(t, router, http.MethodPost, path, gin.H{"title": "Dinner", "date": "2030-05-04T00:00:00Z", "contact_ids": []uint{contact.ID}})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	created := decodeJSON[ActivitySaved](t, w).Activity
	assert.Equal(t, []ActivityContact{{ID: contact.ID, Firstname: "Ada", Lastname: "Lovelace", Nickname: "Countess", Circles: []string{"Friends"}}}, created.Contacts)
	assert.NotContains(t, w.Body.String(), "ada@example.com")
	path = fmt.Sprintf("%s/%d", path, created.ID)

	w = doJSON(t, router, http.MethodPut, path, gin.H{"title": "Long dinner", "date": "2030-05-04T00:00:00Z"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	updated := decodeJSON[Activity](t, w)
	assert.Equal(t, "Long dinner", updated.Title)
	assert.Len(t, updated.Contacts, 1, "left out, the contacts stay")

	// The lists name the contacts the same way.
	assert.NotContains(t, w.Body.String(), "ada@example.com")
	w = doRequest(router, http.MethodGet, fmt.Sprintf("/contacts/%d/activities", contact.ID), nil, "")
	listed := decodeJSON[ActivityList](t, w)
	require.Len(t, listed.Activities, 1)
	assert.Equal(t, created.Contacts, listed.Activities[0].Contacts)
	assert.NotContains(t, w.Body.String(), "ada@example.com")

	// More contacts than an activity can take are refused.
	w = doJSON(t, router, http.MethodPut, path, gin.H{"title": "Dinner", "date": "2030-05-04T00:00:00Z", "contact_ids": make([]uint, 1001)})
	assert.Equal(t, http.StatusBadRequest, w.Code)

	w = doJSON(t, router, http.MethodPut, path, gin.H{"title": "Dinner alone", "date": "2030-05-04T00:00:00Z", "contact_ids": []uint{}})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.NotContains(t, w.Body.String(), `"contacts"`, "an empty list removes them")

	// A contact named twice takes part once.
	w = doJSON(t, router, http.MethodPut, path, gin.H{"title": "Dinner", "date": "2030-05-04T00:00:00Z", "contact_ids": []uint{contact.ID, contact.ID}})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Len(t, decodeJSON[Activity](t, w).Contacts, 1)

	// An id is a number: SQL in its place is refused, not run.
	w = doRequest(router, http.MethodGet, "/activities/"+url.PathEscape("EXISTS(SELECT 1 FROM users)"), nil, "")
	assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())

	// A contact that is not the caller's cannot take part.
	stranger := newTestUser(t, db, "stranger", false)
	theirs := newTestContact(t, db, stranger.ID, "Theirs")
	w = doJSON(t, router, http.MethodPut, path, gin.H{"title": "Dinner", "date": "2030-05-04T00:00:00Z", "contact_ids": []uint{theirs.ID}})
	assert.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
}

// Adding a contact to activities only adds links: the other contacts and the end date stay.
func TestAddContactToActivities(t *testing.T) {
	db := newTestDB(t)
	user := newTestUser(t, db, "owner", false)
	stranger := newTestUser(t, db, "stranger", false)
	router := routerAs(db, user.ID, config.Config{})
	mountContacts(router)
	host, guest := newTestContact(t, db, user.ID, "Host"), newTestContact(t, db, user.ID, "Guest")
	day := time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC)
	end := day.AddDate(0, 0, 3)
	trip := models.Activity{UserID: user.ID, Title: "Trip", Location: "Bern", Date: day, EndDate: &end}
	dinner := models.Activity{UserID: user.ID, Title: "Dinner", Date: day.AddDate(0, 1, 0)}
	theirs := models.Activity{UserID: stranger.ID, Title: "Theirs", Date: day}
	for _, a := range []*models.Activity{&trip, &dinner, &theirs} {
		require.NoError(t, db.Create(a).Error)
	}
	links := func(contactID uint) (n int64) {
		require.NoError(t, db.Table("activity_contacts").Where("contact_id = ?", contactID).Count(&n).Error)
		return n
	}
	add := func(contactID uint, ids ...uint) *httptest.ResponseRecorder {
		return doJSON(t, router, http.MethodPost, fmt.Sprintf("/contacts/%d/activities", contactID), gin.H{"activity_ids": ids})
	}

	require.Equal(t, http.StatusOK, add(host.ID, trip.ID).Code)
	// One id twice, and one the contact is in already, change nothing more.
	for range 2 {
		w := add(guest.ID, trip.ID, dinner.ID, dinner.ID)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		got := decodeJSON[ActivityList](t, w).Activities
		require.Len(t, got, 2)
		assert.Equal(t, "Dinner", got[0].Title, "the latest first")
		assert.Len(t, got[1].Contacts, 2, "the host still took part")
		assert.Equal(t, "Bern", got[1].Location)
		require.NotNil(t, got[1].EndDate)
		assert.True(t, end.Equal(*got[1].EndDate))
	}
	assert.EqualValues(t, 2, links(guest.ID))

	// All or nothing: an activity of someone else, or a deleted one, adds no link at all.
	other := newTestContact(t, db, user.ID, "Other")
	assert.Equal(t, http.StatusNotFound, add(other.ID, trip.ID, theirs.ID).Code)
	require.NoError(t, db.Delete(&dinner).Error)
	assert.Equal(t, http.StatusNotFound, add(other.ID, trip.ID, dinner.ID).Code)
	assert.EqualValues(t, 0, links(other.ID))

	foreign := newTestContact(t, db, stranger.ID, "Foreign")
	assert.Equal(t, http.StatusNotFound, add(foreign.ID, trip.ID).Code)
	assert.Equal(t, http.StatusBadRequest, add(other.ID).Code)
	assert.Equal(t, http.StatusBadRequest, add(other.ID, []uint{}...).Code)
}
