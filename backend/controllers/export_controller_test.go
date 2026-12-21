package controllers

import (
	"fmt"
	"meerkat/models"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestExportData(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	router.GET("/export", ExportData)

	// Create test data
	contact1 := models.Contact{
		UserID:             user.ID,
		Firstname:          "Alice",
		Lastname:           "Johnson",
		Email:              "alice@example.com",
		Phone:              "123-456-7890",
		Birthday:           "1990-01-15",
		Address:            "123 Main St",
		HowWeMet:           "Work conference",
		FoodPreference:     "Vegetarian",
		WorkInformation:    "Software Engineer",
		ContactInformation: "Prefers email",
		Circles:            []string{"Friends", "Work"},
	}
	db.Create(&contact1)

	contact2 := models.Contact{
		UserID:    user.ID,
		Firstname: "Bob",
		Lastname:  "Smith",
		Email:     "bob@example.com",
		Circles:   []string{"Family"},
	}
	db.Create(&contact2)

	// Create a relationship
	relationship := models.Relationship{
		UserID:    user.ID,
		ContactID: contact1.ID,
		Name:      "Charlie",
		Type:      "Friend",
		Birthday:  "1985-05-20",
		StartDate: "2001",
		EndDate:   "2019-08",
	}
	db.Create(&relationship)

	// Create an activity
	activityDate := time.Date(2024, 6, 15, 14, 30, 0, 0, time.UTC)
	activity := models.Activity{
		UserID:      user.ID,
		Title:       "Coffee Meeting",
		Description: "Catch up over coffee",
		Location:    "Local Cafe",
		Date:        activityDate,
		Contacts:    []models.Contact{contact1},
	}
	db.Create(&activity)

	// Create a note
	noteDate := time.Date(2024, 7, 10, 10, 0, 0, 0, time.UTC)
	note := models.Note{
		UserID:    user.ID,
		ContactID: &contact1.ID,
		Content:   "Remember to follow up about the project",
		Date:      noteDate,
	}
	db.Create(&note)

	// Create a reminder
	byMail := false
	reoccur := true
	reminderDate := time.Date(2024, 8, 1, 9, 0, 0, 0, time.UTC)
	reminder := models.Reminder{
		UserID:                user.ID,
		ContactID:             &contact1.ID,
		Message:               "Birthday reminder",
		RemindAt:              reminderDate,
		Recurrence:            "yearly",
		ByMail:                &byMail,
		ReoccurFromCompletion: &reoccur,
		Completed:             false,
	}
	db.Create(&reminder)

	// Make the request
	req, _ := http.NewRequest("GET", "/export", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	// Check headers
	contentType := w.Header().Get("Content-Type")
	assert.Contains(t, contentType, "text/csv")

	contentDisposition := w.Header().Get("Content-Disposition")
	assert.Contains(t, contentDisposition, "attachment")
	assert.Contains(t, contentDisposition, "meerkat-export")
	assert.Contains(t, contentDisposition, ".csv")

	// Check body content
	body := w.Body.String()

	// Verify contacts section
	assert.Contains(t, body, "=== CONTACTS ===")
	assert.Contains(t, body, "Alice")
	assert.Contains(t, body, "Johnson")
	assert.Contains(t, body, "alice@example.com")
	assert.Contains(t, body, "Bob")
	assert.Contains(t, body, "Smith")
	assert.Contains(t, body, "Friends; Work")

	// Verify relationships section
	assert.Contains(t, body, "=== RELATIONSHIPS ===")
	assert.Contains(t, body, "Charlie")
	assert.Contains(t, body, "Friend")

	// Verify activities section
	assert.Contains(t, body, "=== ACTIVITIES ===")
	assert.Contains(t, body, "Coffee Meeting")
	assert.Contains(t, body, "Catch up over coffee")
	assert.Contains(t, body, "Local Cafe")

	// Verify notes section
	assert.Contains(t, body, "=== NOTES ===")
	assert.Contains(t, body, "Remember to follow up about the project")

	// Verify reminders section
	assert.Contains(t, body, "=== REMINDERS ===")
	assert.Contains(t, body, "Birthday reminder")
	// Relationship dates are appended after the pre-existing columns.
	assert.Contains(t, body, "Related Contact ID,Related Contact Name,Created At,Updated At,Start Date,End Date")
	assert.Regexp(t, `Charlie,Friend,,1985-05-20,,,[^,]+,[^,]+,2001,2019-08`, body)
	assert.Contains(t, body, "yearly")
}

func TestExportDataEmpty(t *testing.T) {
	_, router := setupRouter()

	router.GET("/export", ExportData)

	// Make the request with no data
	req, _ := http.NewRequest("GET", "/export", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	// Check headers
	contentType := w.Header().Get("Content-Type")
	assert.Contains(t, contentType, "text/csv")

	// Check body still contains section headers
	body := w.Body.String()
	assert.Contains(t, body, "=== CONTACTS ===")
	assert.Contains(t, body, "=== RELATIONSHIPS ===")
	assert.Contains(t, body, "=== ACTIVITIES ===")
	assert.Contains(t, body, "=== NOTES ===")
	assert.Contains(t, body, "=== REMINDERS ===")
}

func TestExportDataUserScoping(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	// Create a second user
	otherUser := models.User{Username: "other", Password: "password456", Email: "other@example.com"}
	db.Create(&otherUser)

	router.GET("/export", ExportData)

	// Create contact for the first user
	contact1 := models.Contact{
		UserID:    user.ID,
		Firstname: "UserContact",
		Lastname:  "One",
	}
	db.Create(&contact1)

	// Create contact for the second user (should NOT appear in export)
	contact2 := models.Contact{
		UserID:    otherUser.ID,
		Firstname: "OtherUserContact",
		Lastname:  "Two",
	}
	db.Create(&contact2)

	// Make the request
	req, _ := http.NewRequest("GET", "/export", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	body := w.Body.String()

	// Verify only the first user's contact is in the export
	assert.Contains(t, body, "UserContact")
	assert.True(t, strings.Contains(body, "UserContact"))
	assert.False(t, strings.Contains(body, "OtherUserContact"))
}

func TestContactVCardDisposition(t *testing.T) {
	tests := []struct{ first, last, want string }{
		{"Ada", "Garten", "attachment; filename=ada-garten.vcf; filename*=UTF-8''Ada%20Garten.vcf"},
		{"Zoë", "Müller", "attachment; filename=zo-m-ller.vcf; filename*=UTF-8''Zo%C3%AB%20M%C3%BCller.vcf"},
		{"伟", "王", "attachment; filename=contact.vcf; filename*=UTF-8''%E4%BC%9F%20%E7%8E%8B.vcf"},
		{"Ada", "", "attachment; filename=ada.vcf; filename*=UTF-8''Ada.vcf"},
		{"a/b\\c", "x\r\ny\"; z", "attachment; filename=a-b-c-x-y-z.vcf; filename*=UTF-8''a%20b%20c%20x%20y%20%3B%20z.vcf"},
		{"Ann: Bob", "<a|b>?*", "attachment; filename=ann-bob-a-b.vcf; filename*=UTF-8''Ann%20Bob%20a%20b.vcf"},
		{" ", "", "attachment; filename=contact.vcf"},
		{strings.Repeat(" ", 250) + "Zoë", "", "attachment; filename=zo.vcf; filename*=UTF-8''Zo%C3%AB.vcf"},
		{"Ada\u202Efcv", "\u200F", "attachment; filename=ada-fcv.vcf; filename*=UTF-8''Adafcv.vcf"},
		{"می\u200Cخواهم", "", "attachment; filename=contact.vcf; filename*=UTF-8''%D9%85%DB%8C%E2%80%8C%D8%AE%D9%88%D8%A7%D9%87%D9%85.vcf"},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, contactVCardDisposition(tt.first, tt.last))
	}

	long := contactVCardDisposition(strings.Repeat("é", 300), "")
	_, encoded, _ := strings.Cut(long, "filename*=UTF-8''")
	name, err := url.PathUnescape(encoded)
	assert.NoError(t, err)
	assert.Equal(t, strings.Repeat("é", 100)+".vcf", name, "cut at 200 bytes, on a character boundary")
}

func TestExportContactAsVCFNamesTheFileAfterTheContact(t *testing.T) {
	db, router := setupRouter()
	var user models.User
	db.First(&user)
	mountContacts(router)

	contact := models.Contact{UserID: user.ID, Firstname: "Zoë", Lastname: "Müller"}
	db.Create(&contact)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", fmt.Sprintf("/contacts/%d/vcf", contact.ID), nil)
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "attachment; filename=zo-m-ller.vcf; filename*=UTF-8''Zo%C3%AB%20M%C3%BCller.vcf", w.Header().Get("Content-Disposition"))
}

func TestExportContactsAsVCFHoldsOnlyTheCallersContacts(t *testing.T) {
	db, router := setupRouter()
	var user models.User
	db.First(&user)
	mountContacts(router)

	other := models.User{Username: "other", Email: "other@example.com"}
	db.Create(&other)
	db.Create(&models.Contact{UserID: user.ID, Firstname: "Ada", Lastname: "Lovelace"})
	db.Create(&models.Contact{UserID: user.ID, Firstname: "Grace", Lastname: "Hopper", Archived: true})
	db.Create(&models.Contact{UserID: other.ID, Firstname: "Hidden", Lastname: "Stranger"})

	w := doRequest(router, "GET", "/export/vcf", nil, "")

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "text/vcard; charset=utf-8", w.Header().Get("Content-Type"))
	assert.Regexp(t, `^attachment; filename=meerkat-contacts-\d{4}-\d{2}-\d{2}\.vcf$`, w.Header().Get("Content-Disposition"))
	assert.Equal(t, fmt.Sprint(w.Body.Len()), w.Header().Get("Content-Length"))
	body := w.Body.String()
	assert.Equal(t, 2, strings.Count(body, "BEGIN:VCARD"), "archived contacts are exported too")
	assert.Contains(t, body, "Lovelace")
	assert.NotContains(t, body, "Stranger")
}

func TestExportContactAsVCFRefusesAnotherUsersContact(t *testing.T) {
	db, router := setupRouter()
	mountContacts(router)

	other := models.User{Username: "other", Email: "other@example.com"}
	db.Create(&other)
	contact := models.Contact{UserID: other.ID, Firstname: "Hidden", Lastname: "Stranger"}
	db.Create(&contact)

	w := doRequest(router, "GET", fmt.Sprintf("/contacts/%d/vcf", contact.ID), nil, "")

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.NotContains(t, w.Body.String(), "Stranger")
}
