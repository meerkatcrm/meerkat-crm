package services

import (
	"path/filepath"
	"testing"
	"time"

	"meerkat/database"
	"meerkat/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// legacyPhones writes phones as a row from before this feature holds them: no save hook.
func legacyPhones(t *testing.T, db *gorm.DB, id uint, json string) models.Contact {
	t.Helper()
	require.NoError(t, db.Exec("UPDATE contacts SET phones = ? WHERE id = ?", json, id).Error)
	return reload(t, db, id)
}

func reload(t *testing.T, db *gorm.DB, id uint) models.Contact {
	t.Helper()
	var c models.Contact
	require.NoError(t, db.Unscoped().First(&c, id).Error)
	return c
}

func TestRecomputePhones(t *testing.T) {
	db, userID := setupMergeDB(t)
	id := createContact(t, db, models.Contact{UserID: userID, Firstname: "Anna"}).ID
	before := legacyPhones(t, db, id,
		`[{"type":"cell","value":"+33 6 12 34 56 78"},{"type":"cell","value":"+33612345678"}]`)

	n, err := RecomputePhones(db, userID)
	require.NoError(t, err)
	assert.Equal(t, 1, n)

	after := reload(t, db, id)
	require.Len(t, after.Phones, 2, "nothing deleted")
	assert.Equal(t, "+33612345678", after.Phones[0].Value)
	assert.Equal(t, "+33612345678", after.Phones[1].Value)
	assert.Equal(t, "+33 6 12 34 56 78", after.Phones[0].Typed)
	assert.Equal(t, "FR", after.Phones[0].Region)
	assert.Equal(t, "+33612345678", after.Phone)
	assert.NotEqual(t, before.ETag, after.ETag)
	assert.True(t, before.UpdatedAt.Equal(after.UpdatedAt))

	n, err = RecomputePhones(db, userID)
	require.NoError(t, err)
	assert.Zero(t, n)

	// A later save, here of a card that still holds the old spelling, does not revert it.
	after.Phones = []models.ContactPhone{{Type: "cell", Value: "+33 6 12 34 56 78"}}
	require.NoError(t, db.Save(&after).Error)
	saved := reload(t, db, id)
	assert.Equal(t, "+33612345678", saved.Phones[0].Value)
	assert.Equal(t, "+33 6 12 34 56 78", saved.Phones[0].Typed)
}

// What stays unconverted keeps its value and its card; a converted number is final.
func TestRecomputePhonesKeepsValues(t *testing.T) {
	db, userID := setupMergeDB(t)
	require.NoError(t, db.Model(&models.User{}).Where("id = ?", userID).Update("default_country", "CH").Error)
	trashed := createContact(t, db, models.Contact{UserID: userID, Firstname: "Ben"})
	require.NoError(t, db.Delete(&trashed).Error)
	before := legacyPhones(t, db, trashed.ID, `[{"value":"06 12 34 56 78"},`+
		`{"type":"work","value":"+33612345678 (desk)"},`+
		`{"value":"+33612345678","typed":"06 12 34 56 78","region":"FR"}]`)

	n, err := RecomputePhones(db, userID)
	require.NoError(t, err)
	assert.Equal(t, 1, n, "trashed contacts too")

	after := reload(t, db, trashed.ID)
	assert.Equal(t, []models.ContactPhone{
		// Valid where it is read, but without "+": the review asks, recompute does not.
		{Value: "06 12 34 56 78", Typed: "06 12 34 56 78"},
		{Type: "work", Value: "+33612345678 (desk)", Typed: "+33612345678 (desk)"},
		{Value: "+33612345678", Typed: "06 12 34 56 78", Region: "FR"},
	}, after.Phones)
	assert.Equal(t, before.ETag, after.ETag, "the card is the same")
}

// On the migrated schema, where contacts.user_id may be NULL.
func TestRecomputeAllPhones(t *testing.T) {
	db, err := database.InitDB(filepath.Join(t.TempDir(), "test.db"), time.Now())
	require.NoError(t, err)
	user := models.User{Username: "anna", Password: "password123", Email: "anna@example.com"}
	require.NoError(t, db.Create(&user).Error)
	id := createContact(t, db, models.Contact{UserID: user.ID, Firstname: "Anna"}).ID
	legacy := `[{"value":"+33 6 12 34 56 78"}]`
	legacyPhones(t, db, id, legacy)
	// A row from before contacts had an owner.
	require.NoError(t, db.Exec("INSERT INTO contacts (firstname) VALUES ('Orphan')").Error)

	n, err := RecomputeAllPhones(db, "1/a")
	require.NoError(t, err)
	assert.Equal(t, 1, n)

	legacyPhones(t, db, id, legacy)
	n, err = RecomputeAllPhones(db, "1/a")
	require.NoError(t, err)
	assert.Zero(t, n, "same parser")
	n, err = RecomputeAllPhones(db, "1/b")
	require.NoError(t, err)
	assert.Equal(t, 1, n, "new parser")
}
