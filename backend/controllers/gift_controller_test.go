package controllers

import (
	"encoding/json"
	"fmt"
	"meerkat/models"
	"meerkat/services"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func giftRouter(t *testing.T) (*gorm.DB, *gin.Engine, models.User) {
	t.Helper()
	db := newTestDB(t)
	user := newTestUser(t, db, "giver", false)
	router := routerForUser(db, user.ID)
	mountContacts(router)
	return db, router, user
}

func giftsOf(t *testing.T, router http.Handler, contactID uint) []Gift {
	t.Helper()
	w := doRequest(router, http.MethodGet, fmt.Sprintf("/contacts/%d/gifts", contactID), nil, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var list GiftList
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	return list.Gifts
}

func TestGiftForSeveralContactsShowsOnEachAndFollowsItsEdits(t *testing.T) {
	db, router, user := giftRouter(t)
	anna := newTestContact(t, db, user.ID, "Anna")
	ben := newTestContact(t, db, user.ID, "Ben")
	cleo := newTestContact(t, db, user.ID, "Cleo")

	w := doJSON(t, router, http.MethodPost, "/gifts", map[string]any{
		"title": "Board game", "status": "idea", "url": "https://example.com/game", "contact_ids": []uint{anna.ID, ben.ID},
	})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var gift Gift
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &gift))
	require.Len(t, gift.Contacts, 2)

	for _, contact := range []models.Contact{anna, ben} {
		gifts := giftsOf(t, router, contact.ID)
		require.Len(t, gifts, 1)
		require.Equal(t, "Board game", gifts[0].Title)
		require.Len(t, gifts[0].Contacts, 2)
	}
	require.Empty(t, giftsOf(t, router, cleo.ID))

	// Given, and now to Ben and Cleo.
	w = doJSON(t, router, http.MethodPut, fmt.Sprintf("/gifts/%d", gift.ID), map[string]any{
		"title": "Board game", "status": "given", "date": "2026-12-24", "contact_ids": []uint{ben.ID, cleo.ID},
	})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Empty(t, giftsOf(t, router, anna.ID))
	// Linking a contact to a gift leaves the contact's row alone, so a sync does not
	// see it as changed.
	for _, before := range []models.Contact{anna, ben, cleo} {
		var after models.Contact
		require.NoError(t, db.First(&after, before.ID).Error)
		require.True(t, after.UpdatedAt.Equal(before.UpdatedAt), "%s was saved again", before.Firstname)
	}
	gifts := giftsOf(t, router, cleo.ID)
	require.Len(t, gifts, 1)
	require.Equal(t, "given", gifts[0].Status)
	require.Equal(t, "2026-12-24", gifts[0].Date)
	require.Empty(t, gifts[0].URL, "a field left out of the update is cleared")

	w = doRequest(router, http.MethodDelete, fmt.Sprintf("/gifts/%d", gift.ID), nil, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Empty(t, giftsOf(t, router, ben.ID))
	var rows int64
	require.NoError(t, db.Unscoped().Model(&models.Gift{}).Count(&rows).Error)
	require.Zero(t, rows, "a deleted gift is gone, not kept out of sight")
	var links int64
	require.NoError(t, db.Table("gift_contacts").Count(&links).Error)
	require.Zero(t, links, "a deleted gift keeps no link to a contact")
}

func TestGiftIsRefusedWithoutContactOrWithBadInput(t *testing.T) {
	db, router, user := giftRouter(t)
	anna := newTestContact(t, db, user.ID, "Anna")
	stranger := newTestContact(t, db, newTestUser(t, db, "other", false).ID, "Stranger")

	for name, tc := range map[string]struct {
		status int
		field  string // named in the error's details; "" when the answer has none
		body   map[string]any
	}{
		"no contact":        {http.StatusBadRequest, "contact_ids", map[string]any{"title": "Book", "status": "idea", "contact_ids": []uint{}}},
		"unknown status":    {http.StatusBadRequest, "status", map[string]any{"title": "Book", "status": "wished", "contact_ids": []uint{anna.ID}}},
		"no title":          {http.StatusBadRequest, "title", map[string]any{"title": "", "status": "idea", "contact_ids": []uint{anna.ID}}},
		"title of spaces":   {http.StatusBadRequest, "title", map[string]any{"title": "   ", "status": "idea", "contact_ids": []uint{anna.ID}}},
		"bad date":          {http.StatusBadRequest, "date", map[string]any{"title": "Book", "status": "given", "date": "last year", "contact_ids": []uint{anna.ID}}},
		"script as link":    {http.StatusBadRequest, "url", map[string]any{"title": "Book", "status": "idea", "url": "javascript:alert(1)", "contact_ids": []uint{anna.ID}}},
		"another's contact": {http.StatusNotFound, "", map[string]any{"title": "Book", "status": "idea", "contact_ids": []uint{anna.ID, stranger.ID}}},
	} {
		w := doJSON(t, router, http.MethodPost, "/gifts", tc.body)
		require.Equal(t, tc.status, w.Code, "%s: %s", name, w.Body.String())
		if tc.field != "" {
			require.Contains(t, w.Body.String(), `"`+tc.field+`"`, name)
		}
	}
	var count int64
	require.NoError(t, db.Model(&models.Gift{}).Count(&count).Error)
	require.Zero(t, count)
}

func TestGiftOfAnotherUserIsNotFound(t *testing.T) {
	db, router, _ := giftRouter(t)
	other := newTestUser(t, db, "other", false)
	theirs := newTestContact(t, db, other.ID, "Theirs")
	gift := models.Gift{UserID: other.ID, Title: "Secret", Status: models.GiftIdea, Contacts: []models.Contact{theirs}}
	require.NoError(t, db.Create(&gift).Error)

	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		w := doRequest(router, method, fmt.Sprintf("/gifts/%d", gift.ID), nil, "")
		require.Equal(t, http.StatusNotFound, w.Code, method)
	}
	w := doRequest(router, http.MethodGet, fmt.Sprintf("/contacts/%d/gifts", theirs.ID), nil, "")
	require.Equal(t, http.StatusNotFound, w.Code)
}

// A gift outlives the trash: it comes back with its contact, keeps a contact in the trash
// through an edit, and is gone for good only with the last contact it was for.
func TestGiftsFollowTheirContactsThroughTrashPurgeAndMerge(t *testing.T) {
	db, router, user := giftRouter(t)
	anna := newTestContact(t, db, user.ID, "Anna")
	ben := newTestContact(t, db, user.ID, "Ben")
	shared := models.Gift{UserID: user.ID, Title: "Shared", Status: models.GiftIdea, Contacts: []models.Contact{anna, ben}}
	onlyAnna := models.Gift{UserID: user.ID, Title: "Only Anna", Status: models.GiftGiven, Contacts: []models.Contact{anna}}
	require.NoError(t, db.Create(&shared).Error)
	require.NoError(t, db.Create(&onlyAnna).Error)

	require.NoError(t, db.Transaction(func(tx *gorm.DB) error { return models.DeleteContactCascade(tx, user.ID, anna.ID) }))
	gifts := giftsOf(t, router, ben.ID)
	require.Len(t, gifts, 1)
	require.Len(t, gifts[0].Contacts, 1, "a contact in the trash is not listed")

	w := doJSON(t, router, http.MethodPut, fmt.Sprintf("/gifts/%d", shared.ID), map[string]any{
		"title": "Shared", "status": "idea", "contact_ids": []uint{ben.ID},
	})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		_, err := models.RestoreContactCascade(tx, user.ID, anna.ID)
		return err
	}))
	require.Len(t, giftsOf(t, router, anna.ID), 2, "the edit made while Anna was in the trash kept her gift")

	// Merging Anna into Ben moves her gifts; the shared one keeps a single link.
	preview, err := services.PreviewContactMerge(db, user.ID, ben.ID, anna.ID)
	require.NoError(t, err)
	require.EqualValues(t, 2, preview.Moved.Gifts)
	_, err = services.MergeContacts(db, user.ID, ben.ID, anna.ID, nil)
	require.NoError(t, err)
	gifts = giftsOf(t, router, ben.ID)
	require.Len(t, gifts, 2)
	for _, gift := range gifts {
		require.Len(t, gift.Contacts, 1)
	}

	// Purging Ben removes the gifts that were for no one else.
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error { return models.HardDeleteContact(tx, user.ID, ben.ID) }))
	var left int64
	require.NoError(t, db.Unscoped().Model(&models.Gift{}).Count(&left).Error)
	require.Zero(t, left)
}

func TestGiftsTabCanBeHidden(t *testing.T) {
	_, router, _ := giftRouter(t)
	w := doJSON(t, router, http.MethodPatch, "/users/hidden-contact-tabs", map[string]any{"tabs": []string{"gifts"}})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.JSONEq(t, `{"hidden_contact_tabs":["gifts"]}`, w.Body.String())
}

func TestGiftChangesAreSentToWebhooks(t *testing.T) {
	db, router, user := giftRouter(t)
	anna := newTestContact(t, db, user.ID, "Anna")
	hook := models.Webhook{
		UserID: user.ID, Name: "Gifts", URL: "http://127.0.0.1:1/hook", Secret: "s", IsActive: true,
		Events: []string{"gift.created", "gift.updated", "gift.deleted"},
	}
	require.NoError(t, db.Create(&hook).Error)
	// The newest delivery of the hook, once there are n of them
	sent := func(n int) models.WebhookDelivery {
		t.Helper()
		var deliveries []models.WebhookDelivery
		require.Eventually(t, func() bool {
			return db.Where("webhook_id = ?", hook.ID).Order("id").Find(&deliveries).Error == nil && len(deliveries) == n
		}, 5*time.Second, 10*time.Millisecond)
		return deliveries[n-1]
	}

	body := map[string]any{"title": "Board game", "status": "idea", "contact_ids": []uint{anna.ID}}
	w := doJSON(t, router, http.MethodPost, "/gifts", body)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var gift Gift
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &gift))
	created := sent(1)
	assert.Equal(t, "gift.created", created.EventType)
	assert.Contains(t, created.Payload, `"title":"Board game"`)
	assert.Contains(t, created.Payload, `"firstname":"Anna"`)

	body["status"] = "given"
	w = doJSON(t, router, http.MethodPut, fmt.Sprintf("/gifts/%d", gift.ID), body)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	updated := sent(2)
	assert.Equal(t, "gift.updated", updated.EventType)
	assert.Contains(t, updated.Payload, `"status":"given"`)

	w = doRequest(router, http.MethodDelete, fmt.Sprintf("/gifts/%d", gift.ID), nil, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	deleted := sent(3)
	assert.Equal(t, "gift.deleted", deleted.EventType)
	assert.Contains(t, deleted.Payload, fmt.Sprintf(`"data":{"id":%d}`, gift.ID))
}
