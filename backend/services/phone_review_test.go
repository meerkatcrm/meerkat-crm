package services

import (
	"strings"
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

// decide echoes a listed item, as a client does.
func decide(item PhoneReview) PhoneAcceptance {
	return PhoneAcceptance{
		PhoneDecision:   PhoneDecision{ContactID: item.ContactID, Value: item.Value, Type: item.Type, Proposed: item.Proposed},
		DuplicateLabels: item.DuplicateLabels,
	}
}

func accept(db *gorm.DB, userID uint, a PhoneAcceptance) error {
	_, err := AcceptPhoneReview(db, userID, a)
	return err
}

func labelled(item PhoneReview, label string, keepBoth bool) PhoneAcceptance {
	a := decide(item)
	a.NewType, a.KeepBoth = &label, keepBoth
	return a
}

func TestPhoneReviewAccept(t *testing.T) {
	db, userID, c := setupPhoneReview(t,
		models.ContactPhone{Type: "cell", Value: "+33 6 12 34 56 78"},
		models.ContactPhone{Type: "cell", Value: "06 12 34 56 78 (mum)"})

	items := reviews(t, db, userID)
	require.Len(t, items, 1)
	assert.Equal(t, "+33612345678", items[0].Proposed)
	assert.Equal(t, "mum", items[0].ProposedType)
	assert.Equal(t, []string{"cell"}, items[0].DuplicateLabels)

	require.NoError(t, accept(db, userID, labelled(items[0], "mum", false)))
	got := storedPhones(t, db, c.ID)
	require.Len(t, got, 1)
	assert.Equal(t, "mum", got[0].Type)
	assert.Equal(t, "+33 6 12 34 56 78", got[0].Typed, "the international entry's typed text is kept")
}

// Before acceptance typed is a copy of value: saving the proposal must not replace it.
func TestPhoneReviewAcceptKeepsTypedAndLabel(t *testing.T) {
	mum, cell, none := "mum", "cell", ""
	for _, tt := range []struct {
		newType *string
		want    string
	}{{&mum, "mum"}, {&cell, "cell"}, {&none, ""}, {nil, "mum"}} { // nil: the proposed label
		db, userID, c := setupPhoneReview(t, models.ContactPhone{Type: "cell", Value: "06 12 34 56 78 (mum)"})
		items := reviews(t, db, userID)
		require.Len(t, items, 1)
		assert.Equal(t, []string{}, items[0].DuplicateLabels)
		a := decide(items[0])
		a.NewType = tt.newType
		require.NoError(t, accept(db, userID, a))

		want := models.ContactPhone{Type: tt.want, Value: "+33612345678", Typed: "06 12 34 56 78 (mum)", Region: "FR"}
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

	require.NoError(t, accept(db, userID, labelled(reviews(t, db, userID)[0], "work", true)))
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
	assert.Equal(t, []string{"cell"}, items[0].DuplicateLabels)
	assert.ErrorIs(t, RejectPhoneReview(db, userID, decide(items[0]).PhoneDecision), ErrNoPhoneReview)
	lone := PhoneAcceptance{PhoneDecision: PhoneDecision{ContactID: c.ID, Value: "+33123456789", Type: "cell", Proposed: "+33123456789"}}
	assert.ErrorIs(t, accept(db, userID, lone), ErrNoPhoneReview, "a converted number without a duplicate is not under review")

	require.NoError(t, accept(db, userID, decide(items[0])))
	got := storedPhones(t, db, c.ID)
	require.Len(t, got, 2)
	assert.Equal(t, "work", got[0].Type, "the kept entry takes the first place: the primary number stays")
	assert.Equal(t, "+33123456789", got[1].Value)
	assert.Empty(t, reviews(t, db, userID))
}

func TestPhoneReviewReject(t *testing.T) {
	db, userID, _ := setupPhoneReview(t, models.ContactPhone{Type: "cell", Value: "06 12 34 56 78"})
	fr := reviews(t, db, userID)[0]

	require.NoError(t, RejectPhoneReview(db, userID, decide(fr).PhoneDecision))
	assert.Empty(t, reviews(t, db, userID))
	assert.ErrorIs(t, accept(db, userID, decide(fr)), ErrNoPhoneReview)

	setCountry(t, db, userID, "CH")
	items := reviews(t, db, userID)
	require.Len(t, items, 1)
	assert.Equal(t, "+41612345678", items[0].Proposed)

	// Each rejected country is remembered, also through a save of the contact.
	require.NoError(t, RejectPhoneReview(db, userID, decide(items[0]).PhoneDecision))
	var c models.Contact
	require.NoError(t, db.First(&c, fr.ContactID).Error)
	c.Phones[0].Rejected = ""
	require.NoError(t, db.Save(&c).Error)
	for _, country := range []string{"FR", "CH"} {
		setCountry(t, db, userID, country)
		assert.Empty(t, reviews(t, db, userID), country)
	}
}

func TestPhoneReviewIdenticalEntries(t *testing.T) {
	entry := models.ContactPhone{Type: "cell", Value: "06 12 34 56 78"}
	db, userID, c := setupPhoneReview(t, entry, entry)
	items := reviews(t, db, userID)
	require.Len(t, items, 2)

	require.NoError(t, RejectPhoneReview(db, userID, decide(items[0]).PhoneDecision))
	require.Len(t, reviews(t, db, userID), 1)
	require.NoError(t, accept(db, userID, decide(items[1])), "the rejected twin is not picked")
	got := storedPhones(t, db, c.ID)
	require.Len(t, got, 2)
	assert.ElementsMatch(t, []string{"06 12 34 56 78", "+33612345678"}, []string{got[0].Value, got[1].Value})
}

func TestPhoneReviewSettledPairIsNotAccepted(t *testing.T) {
	db, userID, _ := setupPhoneReview(t,
		models.ContactPhone{Type: "cell", Value: "+33612345678"},
		models.ContactPhone{Type: "work", Value: "+33612345678"})
	item := reviews(t, db, userID)[0]
	require.NoError(t, accept(db, userID, labelled(item, "work", true)))
	assert.ErrorIs(t, accept(db, userID, decide(item)), ErrNoPhoneReview)
}

func TestPhoneReviewChangedSinceListed(t *testing.T) {
	db, userID, c := setupPhoneReview(t,
		models.ContactPhone{Type: "cell", Value: "+33612345678"},
		models.ContactPhone{Type: "work", Value: "06 12 34 56 78"})
	item := reviews(t, db, userID)[0]

	var got models.Contact
	require.NoError(t, db.First(&got, c.ID).Error)
	got.Phones = append(got.Phones, models.ContactPhone{Type: "home", Value: "+33612345678"})
	require.NoError(t, db.Save(&got).Error)
	before := storedPhones(t, db, c.ID)
	require.Len(t, before, 3)
	assert.ErrorIs(t, accept(db, userID, decide(item)), ErrPhoneReviewChanged, "a duplicate the user was not shown")
	assert.Equal(t, before, storedPhones(t, db, c.ID))

	var fresh PhoneReview
	for _, i := range reviews(t, db, userID) {
		if i.Value == item.Value {
			fresh = i
		}
	}
	assert.ElementsMatch(t, []string{"cell", "home"}, fresh.DuplicateLabels)

	setCountry(t, db, userID, "CH")
	assert.ErrorIs(t, accept(db, userID, decide(fresh)), ErrPhoneReviewChanged)
	assert.ErrorIs(t, RejectPhoneReview(db, userID, decide(fresh).PhoneDecision), ErrPhoneReviewChanged)
	assert.Equal(t, before, storedPhones(t, db, c.ID))

	setCountry(t, db, userID, "FR")
	require.NoError(t, accept(db, userID, decide(fresh)))
	assert.Len(t, storedPhones(t, db, c.ID), 1)
}

func TestPhoneReviewOnlyOwnValidNumbers(t *testing.T) {
	db, userID, c := setupPhoneReview(t,
		models.ContactPhone{Type: "cell", Value: "06 12 34 56 78"},
		models.ContactPhone{Type: "work", Value: "01 23 45 67 89 ext. 12"},
		models.ContactPhone{Type: "home", Value: "12345"})
	other := models.User{Username: "other", Password: "password123", Email: "other@example.com"}
	require.NoError(t, db.Create(&other).Error)
	setCountry(t, db, other.ID, "FR")

	items := reviews(t, db, userID)
	require.Len(t, items, 1, "neither the extension nor the invalid number")
	assert.Empty(t, reviews(t, db, other.ID))
	assert.ErrorIs(t, accept(db, other.ID, decide(items[0])), gorm.ErrRecordNotFound)
	assert.ErrorIs(t, RejectPhoneReview(db, other.ID, decide(items[0]).PhoneDecision), gorm.ErrRecordNotFound)
	invalid := PhoneDecision{ContactID: c.ID, Value: "12345", Type: "home"}
	assert.ErrorIs(t, accept(db, userID, PhoneAcceptance{PhoneDecision: invalid}), ErrNoPhoneReview)
}

func TestPhoneReviewCutsALongLabel(t *testing.T) {
	long := strings.Repeat("é", 40)
	db, userID, contact := setupPhoneReview(t, models.ContactPhone{Type: long, Value: "06 12 34 56 78"})
	item := reviews(t, db, userID)[0]
	assert.Equal(t, long[:60], item.ProposedType, "30 runes, what accept takes")
	require.NoError(t, accept(db, userID, labelled(item, item.ProposedType, false)))
	assert.Equal(t, "+33612345678", storedPhones(t, db, contact.ID)[0].Value)
}

// Entries kept apart stay so when another spelling of their number is accepted; only one
// with the very same label absorbs it.
func TestPhoneReviewLeavesKeptEntriesApart(t *testing.T) {
	kept := func(label string) models.ContactPhone {
		return models.ContactPhone{Type: label, Value: "+33612345678", Typed: "+33612345678", Region: "FR", Kept: true}
	}
	for added, want := range map[string][]string{
		"06 12 34 56 78 (garden)": {"cell", "work", "garden"},
		"06 12 34 56 78 (work)":   {"cell", "work"},
	} {
		db, userID, c := setupPhoneReview(t, kept("cell"), kept("work"), models.ContactPhone{Value: added})
		items := reviews(t, db, userID)
		require.Len(t, items, 1, added)
		require.NoError(t, accept(db, userID, labelled(items[0], items[0].ProposedType, false)), added)
		var labels []string
		for _, p := range storedPhones(t, db, c.ID) {
			labels = append(labels, p.Type)
		}
		assert.Equal(t, want, labels, added)
		assert.Empty(t, reviews(t, db, userID), added)
	}
}
