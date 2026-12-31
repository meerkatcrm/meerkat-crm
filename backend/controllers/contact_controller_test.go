package controllers

import (
	"bytes"
	"encoding/json"
	"meerkat/models"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestGetContacts(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	// Create some contacts
	contacts := []models.Contact{
		{UserID: user.ID, Firstname: "Alice", Lastname: "Johnson"},
		{UserID: user.ID, Firstname: "Bob", Lastname: "Smith"},
		{UserID: user.ID, Firstname: "Carol", Lastname: "Williams"},
		{UserID: user.ID, Firstname: "David", Lastname: "Brown"},
		{UserID: user.ID, Firstname: "Eve", Lastname: "Davis"},
	}

	for _, contact := range contacts {
		db.Create(&contact)
	}

	// Test pagination (page=1, limit=2)
	req, _ := http.NewRequest("GET", "/contacts?page=1&limit=2", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var responseBody map[string]any
	json.Unmarshal(w.Body.Bytes(), &responseBody)

	// Assert that only 2 contacts are returned
	contactsReturned := responseBody["contacts"]
	assert.Len(t, contactsReturned, 2)
	assert.Equal(t, float64(5), responseBody["total"]) // Total contacts
	assert.Equal(t, float64(1), responseBody["page"])  // Current page
	assert.Equal(t, float64(2), responseBody["limit"]) // Limit per page

	// Test pagination (page=2, limit=2)
	req, _ = http.NewRequest("GET", "/contacts?page=2&limit=2", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	json.Unmarshal(w.Body.Bytes(), &responseBody)

	// Assert that only the next 2 contacts are returned
	contactsReturned = responseBody["contacts"]
	assert.Len(t, contactsReturned, 2)
	assert.Equal(t, float64(5), responseBody["total"]) // Total contacts
	assert.Equal(t, float64(2), responseBody["page"])  // Current page
	assert.Equal(t, float64(2), responseBody["limit"]) // Limit per page

	// Test pagination for non-existent page (page=5, limit=2)
	req, _ = http.NewRequest("GET", "/contacts?page=5&limit=2", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	json.Unmarshal(w.Body.Bytes(), &responseBody)

	// Assert that no contacts are returned on non-existent page
	contactsReturned = responseBody["contacts"]

	assert.Len(t, contactsReturned, 0)
	assert.Equal(t, float64(5), responseBody["total"]) // Total contacts
	assert.Equal(t, float64(5), responseBody["page"])  // Current page
	assert.Equal(t, float64(2), responseBody["limit"]) // Limit per page
}

// TestGetContactsSearchMultiValue verifies search matches values in the emails/phones
// JSON arrays (including secondary entries), not just the denormalized primary scalar.
func TestGetContactsSearchMultiValue(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	c := models.Contact{
		UserID:    user.ID,
		Firstname: "Grace",
		Lastname:  "Hopper",
		Emails: []models.ContactEmail{
			{Type: "home", Value: "grace@home.example"},
			{Type: "work", Value: "grace@navy.example"},
		},
		Phones: []models.ContactPhone{{Type: "cell", Value: "+15551112222"}},
	}
	db.Create(&c)
	// A second contact that must NOT match the searches below.
	db.Create(&models.Contact{UserID: user.ID, Firstname: "Alan", Lastname: "Turing"})

	search := func(term string) int {
		req, _ := http.NewRequest("GET", "/contacts?search="+term, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
		var body map[string]any
		json.Unmarshal(w.Body.Bytes(), &body)
		return int(body["total"].(float64))
	}

	assert.Equal(t, 1, search("navy"), "secondary work email should be searchable")
	assert.Equal(t, 1, search("grace@home"), "primary email should be searchable")
	assert.Equal(t, 1, search("5551112"), "phone array value should be searchable")
	assert.Equal(t, 1, search("Hopper"), "name should still be searchable")
	assert.Equal(t, 0, search("nomatch"), "unrelated term should match nothing")
}

// TestGetContactsSearchLiteralWildcards verifies that LIKE wildcards match literally where
// the search still uses LIKE: relationship names, and terms the full-text index does not
// handle (no letters or digits). Elsewhere %, _ and \ are word separators.
func TestGetContactsSearchLiteralWildcards(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	db.Create(&models.Contact{UserID: user.ID, Firstname: "Fifty%", Lastname: "Percent"})
	db.Create(&models.Contact{UserID: user.ID, Firstname: "Fifty5", Lastname: "Percent"})
	db.Create(&models.Contact{
		UserID:    user.ID,
		Firstname: "Under",
		Emails:    []models.ContactEmail{{Type: "home", Value: "a_b@example.com"}},
	})
	db.Create(&models.Contact{
		UserID:    user.ID,
		Firstname: "Other",
		Emails:    []models.ContactEmail{{Type: "home", Value: "axb@example.com"}},
	})
	db.Create(&models.Contact{UserID: user.ID, Firstname: `Back\slash`})
	db.Create(&models.Contact{
		UserID:    user.ID,
		Firstname: "Ext",
		Phones: []models.ContactPhone{
			{Type: "cell", Value: "+15550000"},
			{Type: "work", Value: "555_0100"},
		},
	})
	db.Create(&models.Contact{
		UserID:    user.ID,
		Firstname: "Noext",
		Phones:    []models.ContactPhone{{Type: "work", Value: "55500100"}},
	})
	for _, rel := range []struct{ parent, child string }{{"ParentA", "Kid_one"}, {"ParentB", "KidXone"}} {
		parent := models.Contact{UserID: user.ID, Firstname: rel.parent}
		db.Create(&parent)
		db.Create(&models.Relationship{UserID: user.ID, ContactID: parent.ID, Name: rel.child, Type: "Child"})
	}

	search := func(term string) int {
		req, _ := http.NewRequest("GET", "/contacts?search="+url.QueryEscape(term), nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
		var body map[string]any
		json.Unmarshal(w.Body.Bytes(), &body)
		return int(body["total"].(float64))
	}

	assert.Equal(t, 2, search("Fifty%"), "% separates words: both Fifty contacts match")
	assert.Equal(t, 2, search("Fifty% Percent"), "a term spanning firstname and lastname matches both words")
	assert.Equal(t, 1, search("a_b"), "_ separates words: a_b matches, axb does not")
	assert.Equal(t, 1, search("555_01"), "secondary phone is searched word by word")
	assert.Equal(t, 1, search("Kid_one"), "relationship name should match _ literally")
	assert.Equal(t, 0, search("Kid%one"), "relationship name should match % literally")
	assert.Equal(t, 0, search("%_"), "wildcard-only term should match nothing literal")
	assert.Equal(t, 1, search("%"), "punctuation-only term matches the literal percent sign")
	assert.Equal(t, 1, search(`\`), "backslash should match literally")
}

func TestGetContact(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	// Create a contact
	contact := models.Contact{
		UserID:    user.ID,
		Firstname: "Jane",
		Lastname:  "Doe",
	}
	db.Create(&contact)

	// Make the request to get the contact by ID
	req, _ := http.NewRequest("GET", "/contacts/"+strconv.Itoa(int(contact.ID)), nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var responseBody models.Contact
	json.Unmarshal(w.Body.Bytes(), &responseBody)
	assert.Equal(t, contact.Firstname, responseBody.Firstname)
}

func TestGetContactWithFieldSelection(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	// Create a contact with multiple fields
	contact := models.Contact{
		UserID:          user.ID,
		Firstname:       "Jane",
		Lastname:        "Doe",
		Email:           "jane@example.com",
		Phone:           "1234567890",
		Address:         "123 Main St",
		WorkInformation: "Software Engineer at TechCorp",
	}
	db.Create(&contact)

	// Request specific fields only (firstname, email)
	req, _ := http.NewRequest("GET", "/contacts?fields=firstname,email", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var responseBody map[string]any
	json.Unmarshal(w.Body.Bytes(), &responseBody)

	contacts := responseBody["contacts"].([]any)
	assert.Len(t, contacts, 1)

	contactData := contacts[0].(map[string]any)
	assert.Equal(t, "Jane", contactData["firstname"])
	assert.Equal(t, "jane@example.com", contactData["email"])
	// Fields not requested should be empty/zero values
	assert.Empty(t, contactData["lastname"])
	assert.Empty(t, contactData["phone"])
}

func TestGetContactWithRelationships(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	// Create a contact
	contact := models.Contact{
		UserID:    user.ID,
		Firstname: "Jane",
		Lastname:  "Doe",
	}
	db.Create(&contact)

	// Create a note for the contact
	note := models.Note{
		UserID:    user.ID,
		ContactID: &contact.ID,
		Content:   "Test note content",
	}
	db.Create(&note)

	// Create a reminder for the contact
	byMail := false
	reminder := models.Reminder{
		UserID:     user.ID,
		ContactID:  &contact.ID,
		Message:    "Follow up with Jane",
		RemindAt:   time.Date(2025, 12, 31, 10, 0, 0, 0, time.UTC),
		Recurrence: "once",
		ByMail:     &byMail,
	}
	db.Create(&reminder)

	// Request contacts with notes included
	req, _ := http.NewRequest("GET", "/contacts?includes=notes", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var responseBody map[string]any
	json.Unmarshal(w.Body.Bytes(), &responseBody)

	contacts := responseBody["contacts"].([]any)
	assert.Len(t, contacts, 1)

	contactData := contacts[0].(map[string]any)
	notes := contactData["notes"].([]any)
	assert.Len(t, notes, 1)
	assert.Equal(t, "Test note content", notes[0].(map[string]any)["content"])

	// Request contacts with reminders included
	req, _ = http.NewRequest("GET", "/contacts?includes=reminders", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	json.Unmarshal(w.Body.Bytes(), &responseBody)

	contacts = responseBody["contacts"].([]any)
	contactData = contacts[0].(map[string]any)
	reminders := contactData["reminders"].([]any)
	assert.Len(t, reminders, 1)
	assert.Equal(t, "Follow up with Jane", reminders[0].(map[string]any)["message"])

	// Request contacts with multiple relationships included
	req, _ = http.NewRequest("GET", "/contacts?includes=notes,reminders", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	json.Unmarshal(w.Body.Bytes(), &responseBody)

	contacts = responseBody["contacts"].([]any)
	contactData = contacts[0].(map[string]any)
	notes = contactData["notes"].([]any)
	reminders = contactData["reminders"].([]any)
	assert.Len(t, notes, 1)
	assert.Len(t, reminders, 1)
}

func TestGetContactsWithSearchCriteria(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	// Create multiple contacts
	contacts := []models.Contact{
		{UserID: user.ID, Firstname: "Alice", Lastname: "Johnson", Nickname: "Ali"},
		{UserID: user.ID, Firstname: "Bob", Lastname: "Smith", Nickname: "Bobby"},
		{UserID: user.ID, Firstname: "Carol", Lastname: "Williams", Nickname: ""},
	}

	for _, c := range contacts {
		db.Create(&c)
	}

	// Search by firstname
	req, _ := http.NewRequest("GET", "/contacts?search=Alice", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var responseBody map[string]any
	json.Unmarshal(w.Body.Bytes(), &responseBody)

	returnedContacts := responseBody["contacts"].([]any)
	assert.Len(t, returnedContacts, 1)
	assert.Equal(t, "Alice", returnedContacts[0].(map[string]any)["firstname"])

	// Search by lastname
	req, _ = http.NewRequest("GET", "/contacts?search=Smith", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	json.Unmarshal(w.Body.Bytes(), &responseBody)

	returnedContacts = responseBody["contacts"].([]any)
	assert.Len(t, returnedContacts, 1)
	assert.Equal(t, "Bob", returnedContacts[0].(map[string]any)["firstname"])

	// Search by nickname
	req, _ = http.NewRequest("GET", "/contacts?search=Bobby", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	json.Unmarshal(w.Body.Bytes(), &responseBody)

	returnedContacts = responseBody["contacts"].([]any)
	assert.Len(t, returnedContacts, 1)
	assert.Equal(t, "Bob", returnedContacts[0].(map[string]any)["firstname"])

	// Search with no results
	req, _ = http.NewRequest("GET", "/contacts?search=NonExistent", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	json.Unmarshal(w.Body.Bytes(), &responseBody)

	returnedContacts = responseBody["contacts"].([]any)
	assert.Len(t, returnedContacts, 0)
}

func TestGetContactsSearchFindsRelationshipName(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	parent := models.Contact{UserID: user.ID, Firstname: "Dana", Lastname: "Parent"}
	db.Create(&parent)
	linked := models.Contact{UserID: user.ID, Firstname: "Linkedkid", Lastname: "Parent"}
	db.Create(&linked)
	db.Create(&models.Relationship{UserID: user.ID, ContactID: parent.ID, Name: "Emma Parent", Type: "Child"})
	db.Create(&models.Relationship{UserID: user.ID, ContactID: parent.ID, Name: "Linkedkid Parent", Type: "Child", RelatedContactID: &linked.ID})

	search := func(term string) []any {
		req, _ := http.NewRequest("GET", "/contacts?search="+term, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
		var body map[string]any
		json.Unmarshal(w.Body.Bytes(), &body)
		return body["contacts"].([]any)
	}

	// An unlinked child is found through the parent it belongs to.
	found := search("Emma")
	assert.Len(t, found, 1)
	assert.Equal(t, "Dana", found[0].(map[string]any)["firstname"])

	// A child with a contact of its own is found as that contact only.
	found = search("Linkedkid")
	assert.Len(t, found, 1)
	assert.Equal(t, "Linkedkid", found[0].(map[string]any)["firstname"])
}

func TestCreateContact(t *testing.T) {
	_, router := setupRouter()

	mountContacts(router)

	// Create a contact with basic fields
	newContact := models.ContactInput{
		Firstname: "Alice",
		Lastname:  "Johnson",
		Email:     "alice@example.com",
		Phone:     "1234567890",
	}

	jsonValue, _ := json.Marshal(newContact)

	req, _ := http.NewRequest("POST", "/contacts", bytes.NewBuffer(jsonValue))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusCreated, w.Code)

	var responseBody map[string]any
	json.Unmarshal(w.Body.Bytes(), &responseBody)
	assert.Equal(t, "Contact created successfully", responseBody["message"])
}

func TestCreateContactWithAllFields(t *testing.T) {
	_, router := setupRouter()

	mountContacts(router)

	// Create a contact with all fields filled out
	fullContact := models.ContactInput{
		Firstname:          "Robert",
		Lastname:           "Anderson",
		Nickname:           "Bob",
		Gender:             "male",
		Email:              "robert.anderson@example.com",
		Phone:              "+1-555-123-4567",
		Birthday:           "1985-03-15",
		Address:            "456 Oak Avenue, Springfield, IL 62701",
		HowWeMet:           "Met at a tech conference in 2020",
		FoodPreference:     "Vegetarian, loves Italian cuisine",
		WorkInformation:    "Senior Software Engineer at TechCorp Inc.",
		ContactInformation: "Prefers email, available weekdays 9-5",
		Circles:            []string{"Friends", "Work", "Tech Community"},
	}

	jsonValue, _ := json.Marshal(fullContact)

	req, _ := http.NewRequest("POST", "/contacts", bytes.NewBuffer(jsonValue))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusCreated, w.Code)

	var responseBody map[string]any
	json.Unmarshal(w.Body.Bytes(), &responseBody)
	assert.Equal(t, "Contact created successfully", responseBody["message"])

	// Verify all fields are returned correctly
	contact := responseBody["contact"].(map[string]any)
	assert.Equal(t, "Robert", contact["firstname"])
	assert.Equal(t, "Anderson", contact["lastname"])
	assert.Equal(t, "Bob", contact["nickname"])
	assert.Equal(t, "male", contact["gender"])
	assert.Equal(t, "robert.anderson@example.com", contact["email"])
	assert.Equal(t, "+1-555-123-4567", contact["phone"])
	assert.Equal(t, "1985-03-15", contact["birthday"])
	assert.Equal(t, "456 Oak Avenue, Springfield, IL 62701", contact["address"])
	assert.Equal(t, "Met at a tech conference in 2020", contact["how_we_met"])
	assert.Equal(t, "Vegetarian, loves Italian cuisine", contact["food_preference"])
	assert.Equal(t, "Senior Software Engineer at TechCorp Inc.", contact["work_information"])
	assert.Equal(t, "Prefers email, available weekdays 9-5", contact["contact_information"])
	circles := contact["circles"].([]any)
	assert.Len(t, circles, 3)
}

func TestCreateContactWithBirthdayVariations(t *testing.T) {
	_, router := setupRouter()

	mountContacts(router)

	tests := []struct {
		name     string
		birthday string
		desc     string
	}{
		{
			name:     "Fully known birthday",
			birthday: "1990-12-25",
			desc:     "Day, month, and year known",
		},
		{
			name:     "Birthday without year",
			birthday: "--12-25",
			desc:     "Day and month known, year unknown",
		},
		{
			name:     "Unknown birthday",
			birthday: "",
			desc:     "Birthday completely unknown",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			contact := models.ContactInput{
				Firstname: "Test",
				Lastname:  tt.name,
				Birthday:  tt.birthday,
			}

			jsonValue, _ := json.Marshal(contact)

			req, _ := http.NewRequest("POST", "/contacts", bytes.NewBuffer(jsonValue))
			req.Header.Set("Content-Type", "application/json")

			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			assert.Equal(t, http.StatusCreated, w.Code, "Failed for: %s", tt.desc)

			var responseBody map[string]any
			json.Unmarshal(w.Body.Bytes(), &responseBody)
			assert.Equal(t, "Contact created successfully", responseBody["message"])

			contactResp := responseBody["contact"].(map[string]any)
			assert.Equal(t, tt.birthday, contactResp["birthday"])
		})
	}
}

func TestUpdateContact(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	// Create a contact
	contact := models.Contact{
		UserID:    user.ID,
		Firstname: "Alice",
		Lastname:  "Johnson",
	}
	db.Create(&contact)

	// Update the contact
	updatedContact := models.ContactInput{
		Firstname: "Alice Updated",
		Lastname:  "Johnson Updated",
	}
	jsonValue, _ := json.Marshal(updatedContact)

	req, _ := http.NewRequest("PUT", "/contacts/"+strconv.Itoa(int(contact.ID)), bytes.NewBuffer(jsonValue))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var responseBody models.Contact
	json.Unmarshal(w.Body.Bytes(), &responseBody)
	assert.Equal(t, updatedContact.Firstname, responseBody.Firstname)
}

func TestDeleteContact(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	// Create a contact
	contact := models.Contact{
		UserID:    user.ID,
		Firstname: "Alice",
		Lastname:  "Johnson",
	}
	db.Create(&contact)

	// Make the request to delete the contact
	req, _ := http.NewRequest("DELETE", "/contacts/"+strconv.Itoa(int(contact.ID)), nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var responseBody map[string]string
	json.Unmarshal(w.Body.Bytes(), &responseBody)
	assert.Equal(t, "Contact deleted", responseBody["message"])
}

func TestDeleteContactCascadesEmploymentHistory(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	// Create a contact with an employment history entry
	contact := models.Contact{
		UserID:    user.ID,
		Firstname: "Erin",
		Lastname:  "Employed",
	}
	db.Create(&contact)

	entry := models.EmploymentHistory{
		UserID:       user.ID,
		ContactID:    contact.ID,
		Organization: "Acme",
		StartDate:    "2020-01-01",
	}
	db.Create(&entry)

	// Make the request to delete the contact
	req, _ := http.NewRequest("DELETE", "/contacts/"+strconv.Itoa(int(contact.ID)), nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var count int64
	db.Model(&models.EmploymentHistory{}).Where("id = ?", entry.ID).Count(&count)
	assert.Equal(t, int64(0), count, "employment history entry should be deleted when the contact is deleted")
}

func TestGetCircles(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	contacts := []models.Contact{
		{UserID: user.ID, Firstname: "Alice", Lastname: "Johnson", Circles: []string{"Friends", "Family"}},
		{UserID: user.ID, Firstname: "Bob", Lastname: "Smith", Circles: []string{"Friends", "Work"}},
	}
	db.Create(&contacts[0])
	db.Create(&contacts[1])

	// Make the request to get circles
	req, _ := http.NewRequest("GET", "/contacts/circles", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var responseBody []string
	json.Unmarshal(w.Body.Bytes(), &responseBody)
	assert.Equal(t, int(3), len(responseBody))
	assert.ElementsMatch(t, []string{"Friends", "Family", "Work"}, responseBody)
}

func TestDeleteContactKeepsPhotosForTheTrash(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	// Create a temporary directory for test photos
	tempDir, err := os.MkdirTemp("", "photo_test")
	assert.NoError(t, err)
	defer os.RemoveAll(tempDir)

	// Set the PROFILE_PHOTO_DIR environment variable
	originalDir := os.Getenv("PROFILE_PHOTO_DIR")
	os.Setenv("PROFILE_PHOTO_DIR", tempDir)
	defer os.Setenv("PROFILE_PHOTO_DIR", originalDir)

	// Create test photo files
	photoName := "test_photo.jpg"
	thumbnailName := "test_thumbnail.jpg"
	photoPath := filepath.Join(tempDir, photoName)
	thumbnailPath := filepath.Join(tempDir, thumbnailName)

	err = os.WriteFile(photoPath, []byte("fake photo data"), 0644)
	assert.NoError(t, err)
	err = os.WriteFile(thumbnailPath, []byte("fake thumbnail data"), 0644)
	assert.NoError(t, err)

	// Verify files exist
	_, err = os.Stat(photoPath)
	assert.NoError(t, err, "Photo file should exist before deletion")
	_, err = os.Stat(thumbnailPath)
	assert.NoError(t, err, "Thumbnail file should exist before deletion")

	// Create a contact with photo references
	contact := models.Contact{
		UserID:             user.ID,
		Firstname:          "Alice",
		Lastname:           "Johnson",
		Photo:              photoName,
		PhotoThumbnailFile: thumbnailName,
	}
	db.Create(&contact)

	// Make the request to delete the contact
	req, _ := http.NewRequest("DELETE", "/contacts/"+strconv.Itoa(int(contact.ID)), nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var respBody map[string]string
	json.Unmarshal(w.Body.Bytes(), &respBody)
	assert.Equal(t, "Contact deleted", respBody["message"])

	// The contact is in the trash: its files stay until it is purged from there.
	_, err = os.Stat(photoPath)
	assert.NoError(t, err, "Photo file should be kept")
	_, err = os.Stat(thumbnailPath)
	assert.NoError(t, err, "Thumbnail file should be kept")
}

func TestDeleteContactWithNoPhotos(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	// Create a contact without photos
	contact := models.Contact{
		UserID:             user.ID,
		Firstname:          "Bob",
		Lastname:           "Smith",
		Photo:              "",
		PhotoThumbnailFile: "",
	}
	db.Create(&contact)

	// Make the request to delete the contact (should not error even without photos)
	req, _ := http.NewRequest("DELETE", "/contacts/"+strconv.Itoa(int(contact.ID)), nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var respBody map[string]string
	json.Unmarshal(w.Body.Bytes(), &respBody)
	assert.Equal(t, "Contact deleted", respBody["message"])
}

func TestCreateContact_DeceasedFields(t *testing.T) {
	db, router := setupRouter()

	mountContacts(router)

	body := `{"firstname":"Jane","is_deceased":true,"deceased_date":"2020-01-15"}`
	req, _ := http.NewRequest("POST", "/contacts", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusCreated, w.Code)

	var created models.Contact
	require.NoError(t, db.Where("firstname = ?", "Jane").First(&created).Error)
	assert.True(t, created.IsDeceased)
	assert.Equal(t, "2020-01-15", created.DeceasedDate)
}

func TestUpdateContact_DeceasedFields(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	contact := models.Contact{UserID: user.ID, Firstname: "John", Lastname: "Doe"}
	require.NoError(t, db.Create(&contact).Error)

	body := `{"firstname":"John","lastname":"Doe","is_deceased":true,"deceased_date":"2019-06-01"}`
	req, _ := http.NewRequest("PUT", "/contacts/"+strconv.Itoa(int(contact.ID)), bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var updated models.Contact
	require.NoError(t, db.First(&updated, contact.ID).Error)
	assert.True(t, updated.IsDeceased)
	assert.Equal(t, "2019-06-01", updated.DeceasedDate)
}

// TestUpdateContact_RejectsDeceasedDateBeforeBirthday exercises the real
// production validation middleware (rather than the test-only withValidated
// helper, which only runs gin's "binding" tags and skips the "validate" tags
// that carry the deceased_date rule) so that the deceased_date-before-birthday
// rejection is actually enforced.
func TestUpdateContact_RejectsDeceasedDateBeforeBirthday(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	contact := models.Contact{UserID: user.ID, Firstname: "John", Lastname: "Doe", Birthday: "1990-05-01"}
	require.NoError(t, db.Create(&contact).Error)

	body := `{"firstname":"John","lastname":"Doe","birthday":"1990-05-01","is_deceased":true,"deceased_date":"1980-01-01"}`
	req, _ := http.NewRequest("PUT", "/contacts/"+strconv.Itoa(int(contact.ID)), bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

// setupEmploymentPut returns a router with PUT /contacts/:id and the test user's ID.
func setupEmploymentPut(t *testing.T) (*gorm.DB, *gin.Engine, uint) {
	t.Helper()
	db, router := setupRouter()

	var user models.User
	require.NoError(t, db.First(&user).Error)

	mountContacts(router)
	return db, router, user.ID
}

// putContact sends the body and returns the contact from the response.
func putContact(t *testing.T, router *gin.Engine, id uint, body string) models.Contact {
	t.Helper()
	w := doRequest(router, "PUT", "/contacts/"+strconv.Itoa(int(id)), bytes.NewBufferString(body), "application/json")
	require.Equal(t, http.StatusOK, w.Code)

	var got models.Contact
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	return got
}

func employmentEntries(t *testing.T, db *gorm.DB, contactID uint) []models.EmploymentHistory {
	t.Helper()
	var entries []models.EmploymentHistory
	require.NoError(t, db.Where("contact_id = ?", contactID).Order("id").Find(&entries).Error)
	return entries
}

func TestUpdateContact_EmploymentFieldsUpdateCurrentEntry(t *testing.T) {
	db, router, userID := setupEmploymentPut(t)

	contact := models.Contact{UserID: userID, Firstname: "Erin", Organization: "Acme", JobTitle: "Engineer"}
	require.NoError(t, db.Create(&contact).Error)

	got := putContact(t, router, contact.ID, `{"firstname":"Erin","organization":"Globex"}`)

	// The field left out of the body keeps its value, on the contact and on the entry.
	assert.Equal(t, "Globex", got.Organization)
	assert.Equal(t, "Engineer", got.JobTitle)
	entries := employmentEntries(t, db, contact.ID)
	require.Len(t, entries, 1, "a change corrects the current entry rather than adding one")
	assert.Equal(t, "Globex", entries[0].Organization)
	assert.Equal(t, "Engineer", entries[0].JobTitle)
	assert.Empty(t, entries[0].EndDate)
}

func TestUpdateContact_EmploymentFieldsBlankOrMissingKeepValues(t *testing.T) {
	db, router, userID := setupEmploymentPut(t)

	contact := models.Contact{UserID: userID, Firstname: "Erin", Organization: "Acme", JobTitle: "Engineer"}
	require.NoError(t, db.Create(&contact).Error)

	for _, body := range []string{
		`{"firstname":"Erin"}`,
		`{"firstname":"Erin","organization":"","department":"","job_title":"","role":""}`,
		`{"firstname":"Erin","organization":"   ","job_title":"\t"}`,
	} {
		got := putContact(t, router, contact.ID, body)
		assert.Equal(t, "Acme", got.Organization)
		assert.Equal(t, "Engineer", got.JobTitle)
	}
	entries := employmentEntries(t, db, contact.ID)
	require.Len(t, entries, 1)
	assert.Equal(t, "Acme", entries[0].Organization)
	assert.Equal(t, "Engineer", entries[0].JobTitle)
	assert.Empty(t, entries[0].EndDate)
}

func TestUpdateContact_EmploymentFieldsRoundTripAddsNoEntry(t *testing.T) {
	db, router, userID := setupEmploymentPut(t)

	contact := models.Contact{UserID: userID, Firstname: "Erin", Organization: "Acme", JobTitle: "Engineer"}
	require.NoError(t, db.Create(&contact).Error)

	// A client that sends back what it read, as many times as it likes.
	for range 2 {
		putContact(t, router, contact.ID, `{"firstname":"Erin","organization":"Acme","job_title":"Engineer"}`)
	}
	assert.Len(t, employmentEntries(t, db, contact.ID), 1)
}

func TestUpdateContact_EmploymentFieldsCreateEntryWhenNoneCurrent(t *testing.T) {
	db, router, userID := setupEmploymentPut(t)

	contact := models.Contact{UserID: userID, Firstname: "Erin"}
	require.NoError(t, db.Create(&contact).Error)

	got := putContact(t, router, contact.ID, `{"firstname":"Erin","organization":"Acme","role":"CTO"}`)

	assert.Equal(t, "Acme", got.Organization)
	assert.Equal(t, "CTO", got.Role)
	entries := employmentEntries(t, db, contact.ID)
	require.Len(t, entries, 1)
	assert.Equal(t, "Acme", entries[0].Organization)
	assert.Equal(t, "CTO", entries[0].Role)
	assert.Empty(t, entries[0].EndDate)
}

func TestUpdateContact_EmploymentFieldsDoNotReviveEndedJob(t *testing.T) {
	db, router, userID := setupEmploymentPut(t)

	contact := models.Contact{UserID: userID, Firstname: "Erin"}
	require.NoError(t, db.Create(&contact).Error)
	require.NoError(t, db.Create(&models.EmploymentHistory{
		UserID: userID, ContactID: contact.ID, Organization: "Acme", EndDate: "2020-01-01",
	}).Error)

	got := putContact(t, router, contact.ID, `{"firstname":"Erin","organization":"Acme"}`)

	assert.Empty(t, got.Organization, "the response shows the state after the stale value is dropped")
	var stored models.Contact
	require.NoError(t, db.First(&stored, contact.ID).Error)
	assert.Empty(t, stored.Organization)
	entries := employmentEntries(t, db, contact.ID)
	require.Len(t, entries, 1)
	assert.Equal(t, "2020-01-01", entries[0].EndDate)
}

func TestUpdateContact_EmploymentFieldsEndedJobDoesNotOverwriteCurrent(t *testing.T) {
	db, router, userID := setupEmploymentPut(t)

	contact := models.Contact{UserID: userID, Firstname: "Erin", Organization: "Globex"}
	require.NoError(t, db.Create(&contact).Error)
	require.NoError(t, db.Create(&models.EmploymentHistory{
		UserID: userID, ContactID: contact.ID, Organization: "Acme", EndDate: "2020-01-01",
	}).Error)

	got := putContact(t, router, contact.ID, `{"firstname":"Erin","organization":"Acme"}`)

	assert.Equal(t, "Globex", got.Organization)
	entries := employmentEntries(t, db, contact.ID)
	require.Len(t, entries, 2)
	assert.Equal(t, "Globex", entries[0].Organization)
	assert.Empty(t, entries[0].EndDate)
	assert.Equal(t, "Acme", entries[1].Organization)
}

// The ended job left department blank and the current job fills it, so merging
// before the stale check would hide the match and overwrite the current job.
func TestUpdateContact_EmploymentFieldsEndedJobWithFewerFieldsDoesNotOverwriteCurrent(t *testing.T) {
	db, router, userID := setupEmploymentPut(t)

	contact := models.Contact{UserID: userID, Firstname: "Erin", Organization: "Globex", Department: "Sales", JobTitle: "Manager"}
	require.NoError(t, db.Create(&contact).Error)
	require.NoError(t, db.Create(&models.EmploymentHistory{
		UserID: userID, ContactID: contact.ID, Organization: "Acme", JobTitle: "Engineer", EndDate: "2020-01-01",
	}).Error)

	got := putContact(t, router, contact.ID, `{"firstname":"Erin","organization":"Acme","job_title":"Engineer"}`)

	assert.Equal(t, "Globex", got.Organization)
	assert.Equal(t, "Sales", got.Department)
	assert.Equal(t, "Manager", got.JobTitle)
	entries := employmentEntries(t, db, contact.ID)
	require.Len(t, entries, 2)
	assert.Equal(t, "Globex", entries[0].Organization)
	assert.Equal(t, "Sales", entries[0].Department)
	assert.Equal(t, "Manager", entries[0].JobTitle)
}

func TestUpdateContact_EmploymentFieldsWhitespaceCreatesNoEntry(t *testing.T) {
	db, router, userID := setupEmploymentPut(t)

	contact := models.Contact{UserID: userID, Firstname: "Erin"}
	require.NoError(t, db.Create(&contact).Error)

	got := putContact(t, router, contact.ID, `{"firstname":"Erin","organization":"   "}`)

	assert.Empty(t, got.Organization)
	assert.Empty(t, employmentEntries(t, db, contact.ID))
}

// Note (vCard NOTE, issue #290) is written by update and can be requested on its own,
// which is how the contact page loads it.
func TestUpdateContact_NotePersistsAndIsSelectable(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	contact := models.Contact{UserID: user.ID, Firstname: "Jane", Lastname: "Doe"}
	require.NoError(t, db.Create(&contact).Error)

	body := `{"firstname":"Jane","lastname":"Doe","note":"Met at a wedding.\nPrefers tea."}`
	req, _ := http.NewRequest("PUT", "/contacts/"+strconv.Itoa(int(contact.ID)), bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var updated models.Contact
	require.NoError(t, db.First(&updated, contact.ID).Error)
	assert.Equal(t, "Met at a wedding.\nPrefers tea.", updated.Note)

	req, _ = http.NewRequest("GET", "/contacts?fields=firstname,note", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)

	var resp struct {
		Contacts []map[string]any `json:"contacts"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.Len(t, resp.Contacts, 1)
	assert.Equal(t, "Met at a wedding.\nPrefers tea.", resp.Contacts[0]["note"])
}

// Gender takes the user's own wording (issue #193), pronouns are a short free text, and
// both can be requested on their own, which is how the contact page loads them.
func TestUpdateContact_CustomGenderAndPronouns(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)

	mountContacts(router)

	contact := models.Contact{UserID: user.ID, Firstname: "Sam"}
	require.NoError(t, db.Create(&contact).Error)

	put := func(body string) *httptest.ResponseRecorder {
		req, _ := http.NewRequest("PUT", "/contacts/"+strconv.Itoa(int(contact.ID)), bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	w := put(`{"firstname":"Sam","gender":"` + strings.Repeat("x", 51) + `"}`)
	assert.Equal(t, http.StatusBadRequest, w.Code)

	w = put(`{"firstname":"Sam","gender":"Non-binary","pronouns":"they/them"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	req, _ := http.NewRequest("GET", "/contacts?fields=firstname,gender,pronouns", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)

	var resp struct {
		Contacts []map[string]any `json:"contacts"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.Len(t, resp.Contacts, 1)
	assert.Equal(t, "Non-binary", resp.Contacts[0]["gender"])
	assert.Equal(t, "they/them", resp.Contacts[0]["pronouns"])
}

// Paging one contact at a time (previous / next on the detail page) must visit every
// contact once, also among equal names.
func TestGetContactsEqualNamesKeepAStableOrder(t *testing.T) {
	db, router := setupRouter()
	var user models.User
	db.First(&user)
	mountContacts(router)

	var ids []uint
	for range 3 {
		ct := models.Contact{UserID: user.ID, Firstname: "Sam"}
		require.NoError(t, db.Create(&ct).Error)
		ids = append(ids, ct.ID)
	}

	pageIDs := func(order string) []uint {
		var got []uint
		for page := 1; page <= 3; page++ {
			req, _ := http.NewRequest("GET", "/contacts?sort=firstname&order="+order+"&limit=1&page="+strconv.Itoa(page), nil)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			require.Equal(t, http.StatusOK, w.Code)
			var body struct {
				Contacts []struct{ ID uint } `json:"contacts"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			require.Len(t, body.Contacts, 1)
			got = append(got, body.Contacts[0].ID)
		}
		return got
	}

	assert.Equal(t, ids, pageIDs("asc"))
	assert.Equal(t, []uint{ids[2], ids[1], ids[0]}, pageIDs("desc"))
}

// A client may send back what it was given: fields it does not own, null where it
// holds no list, and typed values without their optional parts.
func TestUpdateContact_AcceptsWhatTheOldEndpointAccepted(t *testing.T) {
	db, router := setupRouter()
	var user models.User
	db.First(&user)
	mountContacts(router)
	contact := models.Contact{UserID: user.ID, Firstname: "Jane", Circles: []string{"Friends"}}
	require.NoError(t, db.Create(&contact).Error)

	body := `{"ID":1,"CreatedAt":"2026-01-01T00:00:00Z","photo_thumbnail":"x","relationships":null,
		"firstname":"Jane","circles":null,"custom_fields":null,"urls":null,
		"emails":[{"value":"jane@example.com"}],"addresses":[{"city":"Berlin"}]}`
	req, _ := http.NewRequest("PUT", "/contacts/"+strconv.Itoa(int(contact.ID)), bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	// Lists and the custom fields are never null in a response.
	assert.JSONEq(t, `[]`, string(jsonField(t, w.Body.Bytes(), "circles")))
	assert.JSONEq(t, `[]`, string(jsonField(t, w.Body.Bytes(), "urls")))
	assert.JSONEq(t, `{}`, string(jsonField(t, w.Body.Bytes(), "custom_fields")))
	assert.JSONEq(t, `[{"type":"","value":"jane@example.com"}]`, string(jsonField(t, w.Body.Bytes(), "emails")))
	assert.JSONEq(t, `"jane@example.com"`, string(jsonField(t, w.Body.Bytes(), "email")))
	assert.JSONEq(t, `"Berlin"`, string(jsonField(t, w.Body.Bytes(), "address")))
}

func jsonField(t *testing.T, body []byte, field string) json.RawMessage {
	t.Helper()
	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(body, &fields), string(body))
	return fields[field]
}

// A selectable field missing from the response type or from toContact would come
// back empty, and the contact page would save that empty value over the real one.
func TestToContact_ReturnsEverySelectableField(t *testing.T) {
	value := map[string]any{
		"ID": 7, "is_deceased": true, "archived": true, "circles": []string{"Friends"},
		"custom_fields":   map[string]string{"k": "v"},
		"emails":          []map[string]string{{"value": "a@example.com"}},
		"phones":          []map[string]string{{"value": "+1 555 0100"}},
		"addresses":       []map[string]string{{"city": "Berlin"}},
		"urls":            []map[string]string{{"value": "https://example.com"}},
		"impps":           []map[string]string{{"value": "@a"}},
		"social_profiles": []map[string]string{{"value": "https://example.com/a"}},
		"UpdatedAt":       "2026-01-01T00:00:00Z",
	}
	for _, field := range contactSelectableFields {
		if _, ok := value[field]; !ok {
			value[field] = "x"
		}
	}
	input, err := json.Marshal(value)
	require.NoError(t, err)
	var contact models.Contact
	require.NoError(t, json.Unmarshal(input, &contact))
	contact.PhotoThumbnailFile = "abc_thumb.jpg" // photo_thumbnail is not read from JSON

	output, err := json.Marshal(toContact(contact))
	require.NoError(t, err)
	for _, field := range contactSelectableFields {
		if field == "updated_at" {
			field = "UpdatedAt" // the column name differs from the JSON key
		}
		got := string(jsonField(t, output, field))
		assert.NotContains(t, []string{"", `""`, "null", "false", "0", "[]", "{}"}, got, "%s is not returned", field)
	}
}

func TestContact_RefusesABirthdayThatDoesNotExist(t *testing.T) {
	db, router, userID := setupEmploymentPut(t)
	nextYear := strconv.Itoa(time.Now().Year()+1) + "-01-01"

	for _, birthday := range []string{"1990-02-30", "--04-31", "1991-02-29", "tomorrow"} {
		w := doJSON(t, router, http.MethodPost, "/contacts", map[string]string{"firstname": "Ada", "birthday": birthday})
		assert.Equal(t, http.StatusBadRequest, w.Code, birthday)
	}
	// One in the future is fine: an expected date of birth.
	for _, birthday := range []string{"1990-02-28", "1992-02-29", "--02-29", nextYear, ""} {
		w := doJSON(t, router, http.MethodPost, "/contacts", map[string]string{"firstname": "Ada", "birthday": birthday})
		assert.Equal(t, http.StatusCreated, w.Code, birthday+": "+w.Body.String())
	}

	// A date that an import stored before stays editable around: only a new value is checked.
	contact := models.Contact{UserID: userID, Firstname: "Old", Birthday: "1990-02-30"}
	require.NoError(t, db.Create(&contact).Error)
	path := "/contacts/" + strconv.Itoa(int(contact.ID))
	w := doJSON(t, router, http.MethodPut, path, map[string]string{"firstname": "Older", "birthday": "1990-02-30"})
	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
	w = doJSON(t, router, http.MethodPut, path, map[string]string{"firstname": "Older", "birthday": "1990-02-31"})
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

// Social profiles are a field like the websites: saved, returned by a partial fetch,
// kept by a save that does not carry them, and emptied by one that sends none.
func TestContact_SocialProfilesAreSavedAndReturned(t *testing.T) {
	_, router, _ := setupEmploymentPut(t)
	w := doJSON(t, router, http.MethodPost, "/contacts", map[string]any{
		"firstname": "Ada",
		"social_profiles": []map[string]string{
			{"type": " LinkedIn ", "value": " https://www.linkedin.com/in/example-person/ "},
			{"value": "ada"},
		},
	})
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var created struct{ Contact models.Contact }
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
	path := "/contacts/" + strconv.Itoa(int(created.Contact.ID))
	want := `[{"type":"linkedin","value":"https://www.linkedin.com/in/example-person/"},{"type":"","value":"ada"}]`

	for _, query := range []string{"", "?fields=ID,firstname,social_profiles"} {
		w := doRequest(router, "GET", path+query, nil, "")
		require.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, want, string(jsonField(t, w.Body.Bytes(), "social_profiles")), query)
	}

	w = doJSON(t, router, http.MethodPut, path, map[string]any{
		"firstname":       "Ada",
		"social_profiles": []map[string]string{{"type": "github", "value": "https://github.com/ada"}},
	})
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `[{"type":"github","value":"https://github.com/ada"}]`, string(jsonField(t, w.Body.Bytes(), "social_profiles")))

	w = doJSON(t, router, http.MethodPut, path, map[string]any{
		"firstname":       "Ada",
		"social_profiles": []map[string]string{{"type": "github", "value": "javascript:alert(1)"}},
	})
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestGetContactsSortByUpdatedAt(t *testing.T) {
	db, router := setupRouter()
	var user models.User
	db.First(&user)
	mountContacts(router)

	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var ids []uint
	// The second contact is the latest; the other two share a date.
	for _, at := range []time.Time{day, day.AddDate(0, 0, 1), day} {
		ct := models.Contact{UserID: user.ID, Firstname: "Sam"}
		require.NoError(t, db.Create(&ct).Error)
		require.NoError(t, db.Model(&ct).UpdateColumn("updated_at", at).Error)
		ids = append(ids, ct.ID)
	}

	list := func(query string) (got []uint, updated []time.Time) {
		req, _ := http.NewRequest("GET", "/contacts?"+query, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)
		var body struct {
			Contacts []struct {
				ID        uint
				UpdatedAt time.Time
			} `json:"contacts"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		for _, c := range body.Contacts {
			got = append(got, c.ID)
			updated = append(updated, c.UpdatedAt)
		}
		return got, updated
	}

	desc, _ := list("sort=updated_at&order=desc")
	assert.Equal(t, []uint{ids[1], ids[2], ids[0]}, desc)
	asc, _ := list("sort=updated_at&order=asc")
	assert.Equal(t, []uint{ids[0], ids[2], ids[1]}, asc)

	_, updated := list("fields=ID,updated_at&sort=updated_at&order=desc")
	require.Len(t, updated, 3)
	assert.True(t, updated[0].Equal(day.AddDate(0, 0, 1)), "got %s", updated[0])
}

func TestGetContactsByCircles(t *testing.T) {
	db, router := setupRouter()
	var user models.User
	db.First(&user)
	mountContacts(router)

	var ids []uint
	for _, circles := range [][]string{{"A"}, {"B"}, {"A", "B"}, {"Smith, family"}, nil} {
		ct := models.Contact{UserID: user.ID, Firstname: "Sam", Circles: circles}
		require.NoError(t, db.Create(&ct).Error)
		ids = append(ids, ct.ID)
	}
	a, b, ab, smith, none := ids[0], ids[1], ids[2], ids[3], ids[4]

	for query, want := range map[string][]uint{
		"circle=A":                           {a, ab},
		"circle=A&circle=B":                  {a, b, ab},
		"circle=A&circle=B&circle_match=any": {a, b, ab},
		"circle=A&circle=B&circle_match=all": {ab},
		"circle=A&circle=A&circle_match=all": {a, ab},
		"circle=Smith%2C%20family":           {smith},
		"circle=Smith%2C%20family&circle=A":  {a, ab, smith},
		"":                                   {a, b, ab, smith, none},
		"circle=":                            {a, b, ab, smith, none},
		"circle=B&circle=&circle_match=all":  {b, ab},
	} {
		req, _ := http.NewRequest("GET", "/contacts?"+query, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code, query)
		var body struct {
			Contacts []struct{ ID uint } `json:"contacts"`
			Total    int                 `json:"total"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		var got []uint
		for _, c := range body.Contacts {
			got = append(got, c.ID)
		}
		assert.ElementsMatch(t, want, got, query)
		assert.Equal(t, len(want), body.Total, query)
	}
}
