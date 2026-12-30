package services

import (
	"testing"

	"meerkat/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupPhoneReview(t *testing.T, phones ...models.ContactPhone) (*gorm.DB, uint, models.Contact) {
	t.Helper()
	db, userID := setupMergeDB(t)
	setCountry(t, db, userID, "FR")
	return db, userID, createContact(t, db, models.Contact{UserID: userID, Firstname: "A", Phones: phones})
}

func setCountry(t *testing.T, db *gorm.DB, userID uint, country string) {
	t.Helper()
	require.NoError(t, db.Model(&models.User{}).Where("id = ?", userID).UpdateColumn("default_country", country).Error)
}

func storedPhones(t *testing.T, db *gorm.DB, id uint) []models.ContactPhone {
	t.Helper()
	var c models.Contact
	require.NoError(t, db.First(&c, id).Error)
	return c.Phones
}

func reviews(t *testing.T, db *gorm.DB, userID uint) []PhoneReview {
	t.Helper()
	items, err := PhoneReviews(db, userID)
	require.NoError(t, err)
	return items
}

func TestPhoneReviewAccept(t *testing.T) {
	db, userID, c := setupPhoneReview(t,
		models.ContactPhone{Type: "cell", Value: "+33 6 12 34 56 78"},
		models.ContactPhone{Type: "cell", Value: "06 12 34 56 78 (mum)"})

	items := reviews(t, db, userID)
	require.Len(t, items, 1)
	assert.Equal(t, "+33612345678", items[0].Proposed)
	assert.Equal(t, "mum", items[0].ProposedType)
	assert.Equal(t, "cell", items[0].DuplicateType)

	require.NoError(t, AcceptPhoneReview(db, userID, c.ID, items[0].Value, items[0].Type, "mum", false))
	got := storedPhones(t, db, c.ID)
	require.Len(t, got, 1)
	assert.Equal(t, "mum", got[0].Type)
	assert.Equal(t, "+33 6 12 34 56 78", got[0].Typed, "the international entry's typed text is kept")
}

// Before acceptance typed is a copy of value: saving the proposal must not replace it.
func TestPhoneReviewAcceptKeepsTypedAndLabel(t *testing.T) {
	for _, newType := range []string{"mum", "cell", ""} {
		db, userID, c := setupPhoneReview(t, models.ContactPhone{Type: "cell", Value: "06 12 34 56 78 (mum)"})
		require.NoError(t, AcceptPhoneReview(db, userID, c.ID, "06 12 34 56 78 (mum)", "cell", newType, false))

		want := models.ContactPhone{Type: newType, Value: "+33612345678", Typed: "06 12 34 56 78 (mum)", Region: "FR"}
		if newType == "" {
			want.Type = "mum" // left out: the proposed label, so it is not lost
		}
		assert.Equal(t, []models.ContactPhone{want}, storedPhones(t, db, c.ID))
		assert.Empty(t, reviews(t, db, userID))

		// The label stays editable.
		var got models.Contact
		require.NoError(t, db.First(&got, c.ID).Error)
		got.Phones[0].Type = "mother"
		require.NoError(t, db.Save(&got).Error)
		want.Type = "mother"
		assert.Equal(t, []models.ContactPhone{want}, storedPhones(t, db, c.ID))
	}
}

func TestPhoneReviewKeepBoth(t *testing.T) {
	db, userID, c := setupPhoneReview(t,
		models.ContactPhone{Type: "cell", Value: "+33 6 12 34 56 78"},
		models.ContactPhone{Type: "work", Value: "06 12 34 56 78"})

	require.NoError(t, AcceptPhoneReview(db, userID, c.ID, "06 12 34 56 78", "work", "work", true))
	got := storedPhones(t, db, c.ID)
	require.Len(t, got, 2)
	assert.Equal(t, "06 12 34 56 78", got[1].Typed)
	assert.Empty(t, reviews(t, db, userID))
}

func TestPhoneReviewConvertedDuplicate(t *testing.T) {
	db, userID, c := setupPhoneReview(t,
		models.ContactPhone{Type: "cell", Value: "+33 6 12 34 56 78"},
		models.ContactPhone{Type: "cell", Value: "+33 1 23 45 67 89"},
		models.ContactPhone{Type: "work", Value: "+33612345678"})

	items := reviews(t, db, userID)
	require.Len(t, items, 1)
	assert.Equal(t, items[0].Value, items[0].Proposed)
	assert.Equal(t, "work", items[0].Type)
	assert.Equal(t, "cell", items[0].DuplicateType)
	assert.ErrorIs(t, RejectPhoneReview(db, userID, c.ID, items[0].Value, items[0].Type), ErrNoPhoneReview)
	assert.ErrorIs(t, AcceptPhoneReview(db, userID, c.ID, "+33123456789", "cell", "home", false),
		ErrNoPhoneReview, "a converted number without a duplicate is not under review")

	require.NoError(t, AcceptPhoneReview(db, userID, c.ID, items[0].Value, "work", "work", false))
	got := storedPhones(t, db, c.ID)
	require.Len(t, got, 2)
	assert.Equal(t, "work", got[0].Type, "the kept entry takes the first place: the primary number stays")
	assert.Equal(t, "+33123456789", got[1].Value)
	assert.Empty(t, reviews(t, db, userID))
}

func TestPhoneReviewReject(t *testing.T) {
	db, userID, c := setupPhoneReview(t, models.ContactPhone{Type: "cell", Value: "06 12 34 56 78"})

	require.NoError(t, RejectPhoneReview(db, userID, c.ID, "06 12 34 56 78", "cell"))
	assert.Empty(t, reviews(t, db, userID))
	assert.ErrorIs(t, AcceptPhoneReview(db, userID, c.ID, "06 12 34 56 78", "cell", "cell", false), ErrNoPhoneReview)

	setCountry(t, db, userID, "CH")
	items := reviews(t, db, userID)
	require.Len(t, items, 1)
	assert.Equal(t, "+41612345678", items[0].Proposed)
}

func TestPhoneReviewOnlyOwnValidNumbers(t *testing.T) {
	db, userID, c := setupPhoneReview(t,
		models.ContactPhone{Type: "cell", Value: "06 12 34 56 78"},
		models.ContactPhone{Type: "work", Value: "01 23 45 67 89 ext. 12"},
		models.ContactPhone{Type: "home", Value: "12345"})
	other := models.User{Username: "other", Password: "password123", Email: "other@example.com"}
	require.NoError(t, db.Create(&other).Error)
	setCountry(t, db, other.ID, "FR")

	assert.Len(t, reviews(t, db, userID), 1, "neither the extension nor the invalid number")
	assert.Empty(t, reviews(t, db, other.ID))
	assert.ErrorIs(t, AcceptPhoneReview(db, other.ID, c.ID, "06 12 34 56 78", "cell", "cell", false), gorm.ErrRecordNotFound)
	assert.ErrorIs(t, RejectPhoneReview(db, other.ID, c.ID, "06 12 34 56 78", "cell"), gorm.ErrRecordNotFound)
	assert.ErrorIs(t, AcceptPhoneReview(db, userID, c.ID, "12345", "home", "home", false), ErrNoPhoneReview)
}
