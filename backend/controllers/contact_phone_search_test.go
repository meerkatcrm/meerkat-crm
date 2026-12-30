package controllers

import (
	"net/url"
	"testing"

	"meerkat/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPhoneSearchFindsTheNumberAsTyped(t *testing.T) {
	db, r, u := searchRouter(t)
	require.NoError(t, db.Model(&u).Update("default_country", "FR").Error)
	require.NoError(t, db.Create(&[]models.Contact{
		{UserID: u.ID, Firstname: "Marie", Phones: []models.ContactPhone{{Value: "+33612345678", Typed: "06 12 34 56 78", Region: "FR"}}},
		{UserID: u.ID, Firstname: "Jo", Phones: []models.ContactPhone{{Value: "+33798765432", Typed: "+33798765432", Region: "FR"}}},
		{UserID: u.ID, Firstname: "Nb", Phones: []models.ContactPhone{{Value: "04\u00a011\u202f22\t33 44"}}},
		{UserID: u.ID, Firstname: "Flo", Phones: []models.ContactPhone{{Value: "+18003569377", Typed: "1 800 FLOWERS", Region: "US"}}},
	}).Error)

	for term, want := range map[string]string{
		"06 12 34": "Marie", "+33612": "Marie", // substring search
		"flowers": "Flo", // full-text search
		// Spacing and punctuation do not count, and a national number is read in FR.
		"07 98 76 54 32": "Jo", "0411223344": "Nb", "0612345678": "Marie", "+33 6 12 34 56 78": "Marie", "06.12.34": "Marie", "18003569377": "Flo",
	} {
		assert.Equal(t, []string{want}, contactField(getJSON(t, r, "/contacts", url.Values{"search": {term}}), "firstname"), term)
	}

	contacts := searchItems(getJSON(t, r, "/search", url.Values{"q": {"06 12 34"}}), "contacts")
	require.Len(t, contacts, 1)
	assert.Equal(t, "phones", contacts[0]["detail_field"])
	assert.Equal(t, "[06 12 34] 56 78", markedText(contacts[0]["detail"]))
}
