package controllers

import (
	"bytes"
	"encoding/json"
	"meerkat/models"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetRelationships(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)
	mountContacts(router)

	// Create a contact and relationships
	contact := models.Contact{
		UserID:    user.ID,
		Firstname: "Jane",
		Lastname:  "Doe",
	}
	db.Create(&contact)

	relationship1 := models.Relationship{
		UserID:           user.ID,
		Name:             "Brother",
		Type:             "Sibling",
		Gender:           "Male",
		ContactID:        contact.ID,
		RelatedContactID: nil, // Using no linked contact for this test
	}
	relationship2 := models.Relationship{
		UserID:           user.ID,
		Name:             "Sister",
		Type:             "Sibling",
		Gender:           "Female",
		ContactID:        contact.ID,
		RelatedContactID: nil,
	}
	db.Create(&relationship1)
	db.Create(&relationship2)

	req, _ := http.NewRequest("GET", "/contacts/"+strconv.Itoa(int(contact.ID))+"/relationships", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var responseBody map[string]any
	json.Unmarshal(w.Body.Bytes(), &responseBody)
	assert.Len(t, responseBody["relationships"], 2) // Should return both relationships for the contact
}

func TestCreateRelationship(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)
	mountContacts(router)

	// Create a contact to associate with the relationship
	contact := models.Contact{
		UserID:    user.ID,
		Firstname: "Alice",
		Lastname:  "Wonderland",
	}
	db.Create(&contact)

	// Create a new relationship
	newRelationship := models.Relationship{
		UserID: user.ID,
		Name:   "Best Friend",
		Type:   "Friendship",
		Gender: "female",
	}

	jsonValue, _ := json.Marshal(newRelationship)
	req, _ := http.NewRequest("POST", "/contacts/"+strconv.Itoa(int(contact.ID))+"/relationships", bytes.NewBuffer(jsonValue))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusCreated, w.Code)

	var responseBody map[string]any
	json.Unmarshal(w.Body.Bytes(), &responseBody)
	assert.Equal(t, newRelationship.Name, responseBody["relationship"].(map[string]any)["name"]) // Checking if the created relationship name matches
}

func TestUpdateRelationship(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)
	mountContacts(router)

	// Create a relationship to update
	existingRelationship := models.Relationship{
		UserID:    user.ID,
		ContactID: 1,
		Name:      "Colleague",
		Type:      "Work",
		Gender:    "male",
	}
	db.Create(&existingRelationship)

	// Update the relationship
	updatedRelationship := models.Relationship{
		UserID: user.ID,
		Name:   "Close Colleague",
		Type:   "Work",
		Gender: "male",
	}
	jsonValue, _ := json.Marshal(updatedRelationship)

	// Under another contact the relationship is not found.
	wrong, _ := http.NewRequest("PUT", "/contacts/2/relationships/"+strconv.Itoa(int(existingRelationship.ID)), bytes.NewBuffer(jsonValue))
	wrong.Header.Set("Content-Type", "application/json")
	wrongW := httptest.NewRecorder()
	router.ServeHTTP(wrongW, wrong)
	assert.Equal(t, http.StatusNotFound, wrongW.Code)

	req, _ := http.NewRequest("PUT", "/contacts/1/relationships/"+strconv.Itoa(int(existingRelationship.ID)), bytes.NewBuffer(jsonValue))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var responseBody models.Relationship
	json.Unmarshal(w.Body.Bytes(), &responseBody)
	assert.Equal(t, updatedRelationship.Name, responseBody.Name) // Checking if the updated relationship name matches
}

func TestDeleteRelationship(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)
	mountContacts(router)

	// Create a relationship to delete
	relationshipToDelete := models.Relationship{
		UserID:    user.ID,
		ContactID: 1,
		Name:      "Cousin",
		Type:      "Family",
		Gender:    "female",
	}
	db.Create(&relationshipToDelete)

	// Make the request to delete the relationship
	// Under another contact the relationship is not found.
	wrong, _ := http.NewRequest("DELETE", "/contacts/2/relationships/"+strconv.Itoa(int(relationshipToDelete.ID)), nil)
	wrongW := httptest.NewRecorder()
	router.ServeHTTP(wrongW, wrong)
	assert.Equal(t, http.StatusNotFound, wrongW.Code)

	req, _ := http.NewRequest("DELETE", "/contacts/1/relationships/"+strconv.Itoa(int(relationshipToDelete.ID)), nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var responseBody map[string]string
	json.Unmarshal(w.Body.Bytes(), &responseBody)
	assert.Equal(t, "Relationship deleted", responseBody["message"])

	// Verify relationship has been deleted
	var deletedRelationship models.Relationship
	result := db.First(&deletedRelationship, relationshipToDelete.ID)
	assert.Error(t, result.Error) // This should return an error as it has been deleted
}

func TestRelationshipStartAndEndDates(t *testing.T) {
	db, router := setupRouter()

	var user models.User
	db.First(&user)
	mountContacts(router)

	contact := models.Contact{UserID: user.ID, Firstname: "Dana"}
	db.Create(&contact)
	base := "/contacts/" + strconv.Itoa(int(contact.ID)) + "/relationships"

	send := func(method, url string, body map[string]any) *httptest.ResponseRecorder {
		jsonValue, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, url, bytes.NewBuffer(jsonValue))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	// Create with both dates: persisted as sent.
	w := send("POST", base, map[string]any{"name": "Sam", "type": "Spouse", "start_date": "2010-05", "end_date": "2018"})
	assert.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var created struct {
		Relationship models.Relationship `json:"relationship"`
	}
	json.Unmarshal(w.Body.Bytes(), &created)
	var stored models.Relationship
	db.First(&stored, created.Relationship.ID)
	assert.Equal(t, "2010-05", stored.StartDate)
	assert.Equal(t, "2018", stored.EndDate)

	// Only an end date (start unknown) is fine.
	w = send("POST", base, map[string]any{"name": "Kim", "type": "Partner", "end_date": "2019-02-03"})
	assert.Equal(t, http.StatusCreated, w.Code, w.Body.String())

	// A start date in the future is allowed (e.g. an upcoming wedding).
	future := time.Now().AddDate(1, 0, 0).Format("2006-01-02")
	w = send("POST", base, map[string]any{"name": "Lee", "type": "Fiance", "start_date": future})
	assert.Equal(t, http.StatusCreated, w.Code, w.Body.String())

	// Rejected: end before start, end in the future, malformed date.
	for name, body := range map[string]map[string]any{
		"end before start": {"name": "X", "type": "Spouse", "start_date": "2015", "end_date": "2014-12"},
		"end in future":    {"name": "X", "type": "Spouse", "end_date": future},
		"malformed":        {"name": "X", "type": "Spouse", "end_date": "2014/12"},
	} {
		w = send("POST", base, body)
		assert.Equal(t, http.StatusBadRequest, w.Code, name)
	}

	// Update: an unrelated edit that resends the dates keeps them; clearing works too.
	rid := strconv.Itoa(int(created.Relationship.ID))
	w = send("PUT", base+"/"+rid, map[string]any{"name": "Samuel", "type": "Spouse", "start_date": "2010-05", "end_date": "2018"})
	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
	db.First(&stored, created.Relationship.ID)
	assert.Equal(t, "Samuel", stored.Name)
	assert.Equal(t, "2010-05", stored.StartDate)
	assert.Equal(t, "2018", stored.EndDate)

	w = send("PUT", base+"/"+rid, map[string]any{"name": "Samuel", "type": "Spouse", "start_date": "2016", "end_date": "2015"})
	assert.Equal(t, http.StatusBadRequest, w.Code)

	w = send("PUT", base+"/"+rid, map[string]any{"name": "Samuel", "type": "Spouse", "start_date": "2010-05", "end_date": ""})
	assert.Equal(t, http.StatusOK, w.Code)
	db.First(&stored, created.Relationship.ID)
	assert.Equal(t, "", stored.EndDate)
}

func TestRelationship_RefusesABirthdayThatDoesNotExist(t *testing.T) {
	db, router, userID := setupEmploymentPut(t)
	contact := models.Contact{UserID: userID, Firstname: "Ada"}
	require.NoError(t, db.Create(&contact).Error)
	path := "/contacts/" + strconv.Itoa(int(contact.ID)) + "/relationships"
	child := func(birthday string) map[string]string {
		return map[string]string{"name": "Kim", "type": "child", "birthday": birthday}
	}

	assert.Equal(t, http.StatusBadRequest, doJSON(t, router, http.MethodPost, path, child("2020-02-30")).Code)
	assert.Equal(t, http.StatusCreated, doJSON(t, router, http.MethodPost, path, child("2020-02-29")).Code)

	// One stored before stays editable around: only a new value is checked.
	stored := models.Relationship{UserID: userID, ContactID: contact.ID, Name: "Kim", Type: "child", Birthday: "--04-31"}
	require.NoError(t, db.Create(&stored).Error)
	path += "/" + strconv.Itoa(int(stored.ID))
	assert.Equal(t, http.StatusOK, doJSON(t, router, http.MethodPut, path, child("--04-31")).Code)
	assert.Equal(t, http.StatusBadRequest, doJSON(t, router, http.MethodPut, path, child("--02-30")).Code)
}
