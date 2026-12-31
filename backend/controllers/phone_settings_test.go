package controllers

import (
	"fmt"
	"net/http"
	"testing"

	"meerkat/carddav"
	"meerkat/models"
	"meerkat/services"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPhoneSettingsSearchSyncAndDuplicates(t *testing.T) {
	db, router := setupRouter()
	mountContacts(router)
	var user models.User
	require.NoError(t, db.First(&user).Error)

	// Saved before a default country exists: stays as typed.
	old := models.Contact{UserID: user.ID, Firstname: "Old", Phones: []models.ContactPhone{{Value: "06 98 76 54 32"}}}
	require.NoError(t, db.Create(&old).Error)

	patch := func(body map[string]any) int {
		return doJSON(t, router, http.MethodPatch, "/users/phone-settings", body).Code
	}
	assert.Equal(t, http.StatusBadRequest, patch(map[string]any{"default_country": "XX", "sync_typed": false}))
	require.Equal(t, http.StatusOK, patch(map[string]any{"default_country": "FR", "sync_typed": false}))

	c := models.Contact{UserID: user.ID, Firstname: "New", Phones: []models.ContactPhone{{Type: "cell", Value: "06 12 34 56 78"}}}
	require.NoError(t, db.Create(&c).Error)
	assert.Equal(t, "+33612345678", c.Phone)

	found := func(term string) []uint {
		var ids []uint
		q := applyContactSearch(db.Model(&models.Contact{}).Where("contacts.user_id = ?", user.ID), user.ID, term, "", false)
		require.NoError(t, q.Pluck("contacts.id", &ids).Error)
		return ids
	}
	assert.Equal(t, []uint{c.ID}, found("06 12 34 56 78"))
	assert.Equal(t, []uint{c.ID}, found("0612"))
	assert.Equal(t, []uint{old.ID}, found("+33698765432"))

	for _, number := range []string{"0612345678", "+33698765432"} {
		assert.NotNil(t, services.DetectDuplicate(db, user.ID, "", "", "", number), number)
		idx, err := services.NewDuplicateIndex(db, user.ID)
		require.NoError(t, err)
		assert.NotNil(t, idx.Detect("", "", "", number), number)
	}

	tel := func() string { return carddav.SyncCard(&c, "", carddav.SyncsTypedPhones(db, user.ID)).Value("TEL") }
	etag := c.ETag
	assert.Equal(t, "+33612345678", tel())
	require.Equal(t, http.StatusOK, patch(map[string]any{"default_country": "FR", "sync_typed": true}))
	assert.Equal(t, "06 12 34 56 78", tel())
	assert.Equal(t, "+33612345678", c.Phones[0].Value, "building a card does not change the contact")
	require.NoError(t, db.First(&c, c.ID).Error)
	assert.NotEqual(t, etag, c.ETag, "devices must fetch the card again")

	assert.Contains(t, doJSON(t, router, http.MethodGet, "/users/me", nil).Body.String(), `"phone_sync_typed":true`)
}

// A number stored as E.164 is the same entry as its national spelling in a merge or an import.
func TestPhoneListsUniteSpellings(t *testing.T) {
	db, router := setupRouter()
	mountContacts(router)
	var user models.User
	require.NoError(t, db.First(&user).Error)
	require.NoError(t, db.Model(&user).Update("default_country", "FR").Error)

	existing := models.Contact{UserID: user.ID, Phones: []models.ContactPhone{{Type: "home", Value: "+33612345678"}}}
	incoming := models.Contact{UserID: user.ID, Phones: []models.ContactPhone{{Type: "cell", Value: "06 12 34 56 78"}}}
	services.KeepUnlistedValues(&existing, &incoming, "FR")
	assert.Len(t, incoming.Phones, 1)
}

// A write of one column does not normalize the numbers in memory: it would not save them.
func TestArchiveAnswersTheStoredNumbers(t *testing.T) {
	db, router := setupRouter()
	mountContacts(router)
	var user models.User
	require.NoError(t, db.First(&user).Error)
	c := models.Contact{UserID: user.ID, Firstname: "Old", Phones: []models.ContactPhone{{Value: "06 98 76 54 32"}}}
	require.NoError(t, db.Create(&c).Error)
	require.NoError(t, db.Model(&user).Update("default_country", "FR").Error)

	for _, action := range []string{"archive", "unarchive"} {
		w := doJSON(t, router, http.MethodPost, fmt.Sprintf("/contacts/%d/%s", c.ID, action), nil)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Contains(t, w.Body.String(), `"value":"06 98 76 54 32"`, action)
	}
}

// A client that sends the scalar phone alone gets it normalized too.
func TestScalarPhoneAloneIsNormalized(t *testing.T) {
	db, router := setupRouter()
	mountContacts(router)
	var user models.User
	require.NoError(t, db.First(&user).Error)
	require.NoError(t, db.Model(&user).Update("default_country", "FR").Error)

	c := models.Contact{UserID: user.ID, Firstname: "Scalar", Phone: "06 12 34 56 78"}
	require.NoError(t, db.Create(&c).Error)
	assert.Equal(t, "+33612345678", c.Phone)
	assert.Equal(t, []models.ContactPhone{{Value: "+33612345678", Typed: "06 12 34 56 78"}}, c.Phones)

	odd := models.Contact{UserID: user.ID, Firstname: "Odd", Phone: "12-34"}
	require.NoError(t, db.Create(&odd).Error)
	assert.Equal(t, "12-34", odd.Phone)
	assert.Empty(t, odd.Phones)
}
