package controllers

import (
	"encoding/json"
	"meerkat/models"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLifeEvents(t *testing.T) {
	db, router := setupRouter()
	var user models.User
	db.First(&user)
	mountContacts(router)

	contact := models.Contact{UserID: user.ID, Firstname: "Ada"}
	require.NoError(t, db.Create(&contact).Error)
	path := "/contacts/" + strconv.Itoa(int(contact.ID)) + "/life-events"

	created := func(body map[string]string) LifeEvent {
		w := doJSON(t, router, http.MethodPost, path, body)
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		var saved LifeEventSaved
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &saved))
		return saved.LifeEvent
	}
	wedding := created(map[string]string{"type": " Wedding ", "date": "2015-06-01", "note": "By the lake"})
	assert.Equal(t, "Wedding", wedding.Type, "trimmed")
	created(map[string]string{"type": "Anniversary", "date": "--06-01"})
	created(map[string]string{"type": "Moved to Berlin", "date": "2020-01-15"}) // any text is a type

	for name, body := range map[string]map[string]string{
		"no type":         {"date": "2015-06-01"},
		"no date":         {"type": "Wedding"},
		"not a date":      {"type": "Wedding", "date": "June 2015"},
		"no such day":     {"type": "Wedding", "date": "2015-06-31"},
		"only blanks":     {"type": "  ", "date": "2015-06-01"},
		"a type too long": {"type": string(make([]byte, 51)), "date": "2015-06-01"},
	} {
		assert.Equal(t, http.StatusBadRequest, doJSON(t, router, http.MethodPost, path, body).Code, name)
	}

	list := func() []LifeEvent {
		w := doJSON(t, router, http.MethodGet, path, nil)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var got LifeEventList
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		return got.LifeEvents
	}
	events := list()
	require.Len(t, events, 3)
	assert.Equal(t, []string{"2020-01-15", "2015-06-01", "--06-01"}, []string{events[0].Date, events[1].Date, events[2].Date}, "latest first, no year last")

	// An update replaces every field, so a note left out is emptied.
	one := path + "/" + strconv.Itoa(int(wedding.ID))
	longAgo := time.Now().Add(-time.Hour)
	require.NoError(t, db.Model(&models.LifeEvent{}).Where("id = ?", wedding.ID).UpdateColumn("updated_at", longAgo).Error)
	w := doJSON(t, router, http.MethodPut, one, map[string]string{"type": "Engagement", "date": "2014-02-14"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var stored models.LifeEvent
	require.NoError(t, db.First(&stored, wedding.ID).Error)
	assert.Equal(t, []string{"Engagement", "2014-02-14", ""}, []string{stored.Type, stored.Date, stored.Note})
	assert.WithinDuration(t, time.Now(), stored.UpdatedAt, time.Minute, "an update moves updated_at")

	// Another contact's path does not reach the event.
	other := models.Contact{UserID: user.ID, Firstname: "Bob"}
	require.NoError(t, db.Create(&other).Error)
	wrong := "/contacts/" + strconv.Itoa(int(other.ID)) + "/life-events/" + strconv.Itoa(int(wedding.ID))
	assert.Equal(t, http.StatusNotFound, doJSON(t, router, http.MethodDelete, wrong, nil).Code)

	assert.Equal(t, http.StatusOK, doJSON(t, router, http.MethodDelete, one, nil).Code)
	assert.Len(t, list(), 2)
	assert.Equal(t, http.StatusNotFound, doJSON(t, router, http.MethodDelete, one, nil).Code)

	// In the trash and back with the contact. The event deleted by hand stays deleted:
	// it went well before the contact did (see models.deletedWithWindow).
	require.NoError(t, db.Unscoped().Model(&models.LifeEvent{}).Where("id = ?", wedding.ID).
		UpdateColumn("deleted_at", time.Now().Add(-time.Minute)).Error)
	require.NoError(t, models.DeleteContactCascade(db, user.ID, contact.ID))
	var left int64
	db.Model(&models.LifeEvent{}).Where("contact_id = ?", contact.ID).Count(&left)
	assert.Zero(t, left)
	_, err := models.RestoreContactCascade(db, user.ID, contact.ID)
	require.NoError(t, err)
	assert.Len(t, list(), 2)
}
