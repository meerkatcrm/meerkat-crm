package controllers

import (
	"net/http"
	"testing"

	"meerkat/config"
	"meerkat/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPhoneCountryFilter(t *testing.T) {
	db := newTestDB(t)
	user := newTestUser(t, db, "p", false)
	other := newTestUser(t, db, "o", false)
	router := routerAs(db, user.ID, config.Config{})
	mountContacts(router)

	get := func(path string) string {
		t.Helper()
		w := doRequest(router, http.MethodGet, path, nil, "")
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		return w.Body.String()
	}
	assert.JSONEq(t, `[]`, get("/contacts/phone-countries"))

	add := func(userID uint, name, number, region string, archived bool) models.Contact {
		t.Helper()
		c := models.Contact{UserID: userID, Firstname: name, Archived: archived,
			Phones: []models.ContactPhone{{Value: number, Region: region}}}
		require.NoError(t, db.Create(&c).Error)
		return c
	}
	add(user.ID, "Fr", "+33612345678", "FR", false)
	add(user.ID, "De", "+4930901820", "DE", false)
	add(user.ID, "National", "0612345678", "", false)
	add(user.ID, "Archived", "+34912345678", "ES", true)
	add(other.ID, "Other", "+390612345678", "IT", false)
	require.NoError(t, db.Delete(&[]models.Contact{add(user.ID, "Deleted", "+3227001122", "BE", false)}).Error)
	// Legacy rows whose column is not what the model writes must not break either query.
	for _, raw := range []string{"", "0612345678", `["0612345678"]`, `"0612345678"`} {
		c := add(user.ID, "Legacy", "1", "", false)
		require.NoError(t, db.Exec("UPDATE contacts SET phones = ? WHERE id = ?", raw, c.ID).Error)
	}

	// The count and the page apply the same filter; fields leaves the unreadable column out.
	body := get("/contacts?phone_country=FR&fields=firstname")
	assert.Contains(t, body, `"total":1`)
	assert.Contains(t, body, `"firstname":"Fr"`)
	assert.Contains(t, get("/contacts?phone_country=ES&fields=firstname"), `"total":0`)
	assert.Contains(t, get("/contacts?phone_country=ES&archived=true&fields=firstname"), `"total":1`)
	assert.JSONEq(t, `["DE","FR"]`, get("/contacts/phone-countries"))
}
