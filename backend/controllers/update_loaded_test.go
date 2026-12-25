package controllers

import (
	"fmt"
	"net/http"
	"testing"

	"meerkat/config"
	"meerkat/models"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// A participant in the trash is no choice in the app, so an edit sends the list
// without them. They must still be on the activity when they are restored.
func TestUpdateActivity_KeepsParticipantInTheTrash(t *testing.T) {
	db := newTestDB(t)
	user := newTestUser(t, db, "owner", false)
	router := routerAs(db, user.ID, config.Config{})
	mountContacts(router)
	ada := models.Contact{UserID: user.ID, Firstname: "Ada"}
	bob := models.Contact{UserID: user.ID, Firstname: "Bob"}
	cleo := models.Contact{UserID: user.ID, Firstname: "Cleo"}
	for _, c := range []*models.Contact{&ada, &bob, &cleo} {
		require.NoError(t, db.Create(c).Error)
	}

	w := doJSON(t, router, http.MethodPost, "/activities", gin.H{"title": "Dinner", "date": "2030-05-04T00:00:00Z", "contact_ids": []uint{ada.ID, bob.ID}})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	path := fmt.Sprintf("/activities/%d", decodeJSON[ActivitySaved](t, w).Activity.ID)

	require.NoError(t, db.Transaction(func(tx *gorm.DB) error { return models.DeleteContactCascade(tx, user.ID, ada.ID) }))

	// Bob is swapped for Cleo; Ada is not in the list the app can send.
	w = doJSON(t, router, http.MethodPut, path, gin.H{"title": "Long dinner", "date": "2030-05-04T00:00:00Z", "contact_ids": []uint{cleo.ID}})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	updated := decodeJSON[Activity](t, w)
	require.Len(t, updated.Contacts, 1)
	assert.Equal(t, cleo.ID, updated.Contacts[0].ID)

	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		_, err := models.RestoreContactCascade(tx, user.ID, ada.ID)
		return err
	}))
	w = doRequest(router, http.MethodGet, path, nil, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var ids []uint
	for _, c := range decodeJSON[Activity](t, w).Contacts {
		ids = append(ids, c.ID)
	}
	assert.ElementsMatch(t, []uint{ada.ID, cleo.ID}, ids)
}

// A row deleted after it was loaded must stay deleted: Save would insert it again.
func TestUpdateLoaded_DoesNotBringBackADeletedRow(t *testing.T) {
	db := newTestDB(t)
	user := newTestUser(t, db, "owner", false)

	t.Run("contact in the trash", func(t *testing.T) {
		contact := models.Contact{UserID: user.ID, Firstname: "Ada", Phones: []models.ContactPhone{{Value: "1"}}}
		require.NoError(t, db.Create(&contact).Error)
		loaded, appErr := loadOwned[models.Contact](db, user.ID, contact.ID, "Contact")
		require.Nil(t, appErr)
		require.NoError(t, db.Transaction(func(tx *gorm.DB) error { return models.DeleteContactCascade(tx, user.ID, contact.ID) }))

		loaded.Firstname = "Changed"
		err := updateLoaded(db.Scopes(models.OmitImmichLink), &loaded)

		require.ErrorIs(t, err, gorm.ErrRecordNotFound)
		assert.Equal(t, http.StatusNotFound, saveError(err, "Contact", "x").HTTPStatus)
		var stored models.Contact
		require.NoError(t, db.Unscoped().First(&stored, contact.ID).Error)
		assert.True(t, stored.DeletedAt.Valid)
		assert.Equal(t, "Ada", stored.Firstname)
	})

	t.Run("reminder deleted for good", func(t *testing.T) {
		contact := models.Contact{UserID: user.ID, Firstname: "Bob"}
		require.NoError(t, db.Create(&contact).Error)
		reminder := models.Reminder{UserID: user.ID, ContactID: &contact.ID, Message: "Call", Recurrence: "monthly"}
		require.NoError(t, db.Create(&reminder).Error)
		loaded, appErr := loadOwned[models.Reminder](db, user.ID, reminder.ID, "Reminder")
		require.Nil(t, appErr)
		require.NoError(t, db.Unscoped().Delete(&models.Reminder{}, reminder.ID).Error)

		require.ErrorIs(t, updateLoaded(db, &loaded), gorm.ErrRecordNotFound)
		var count int64
		require.NoError(t, db.Unscoped().Model(&models.Reminder{}).Where("id = ?", reminder.ID).Count(&count).Error)
		assert.Zero(t, count)
	})

	t.Run("a row that is there is written in full, zero values included", func(t *testing.T) {
		contact := models.Contact{UserID: user.ID, Firstname: "Cleo", Nickname: "C", Phones: []models.ContactPhone{{Value: "1"}}}
		require.NoError(t, db.Create(&contact).Error)
		loaded, appErr := loadOwned[models.Contact](db, user.ID, contact.ID, "Contact")
		require.Nil(t, appErr)

		loaded.Nickname = ""
		loaded.Phones = []models.ContactPhone{{Value: "2"}}
		require.NoError(t, updateLoaded(db.Scopes(models.OmitImmichLink), &loaded))

		var stored models.Contact
		require.NoError(t, db.First(&stored, contact.ID).Error)
		assert.Empty(t, stored.Nickname)
		assert.Equal(t, "2", stored.Phone)
		assert.Equal(t, contact.CreatedAt.Unix(), stored.CreatedAt.Unix())
		assert.Equal(t, loaded.ETag, stored.ETag)
		assert.NotEqual(t, contact.ETag, stored.ETag)
	})
}

// A reminder deleted while its edit was on the way is not there to update.
func TestUpdateReminder_DeletedReminderIsNotFound(t *testing.T) {
	db := newTestDB(t)
	user := newTestUser(t, db, "owner", false)
	router := routerAs(db, user.ID, config.Config{})
	mountContacts(router)
	contact := models.Contact{UserID: user.ID, Firstname: "Ada"}
	require.NoError(t, db.Create(&contact).Error)

	w := doJSON(t, router, http.MethodPost, fmt.Sprintf("/contacts/%d/reminders", contact.ID), gin.H{"message": "Call", "remind_at": "2030-05-04T00:00:00Z", "recurrence": "monthly"})
	require.Contains(t, []int{http.StatusOK, http.StatusCreated}, w.Code, w.Body.String())
	var reminder models.Reminder
	require.NoError(t, db.First(&reminder).Error)

	// The row goes between the handler's load and its write.
	const hook = "test:delete_reminder_before_update"
	require.NoError(t, db.Callback().Update().Before("gorm:update").Register(hook, func(tx *gorm.DB) {
		if tx.Statement.Table == "reminders" {
			tx.Session(&gorm.Session{NewDB: true}).Exec("DELETE FROM reminders WHERE id = ?", reminder.ID)
		}
	}))
	t.Cleanup(func() { _ = db.Callback().Update().Remove(hook) })

	w = doJSON(t, router, http.MethodPut, fmt.Sprintf("/reminders/%d", reminder.ID), gin.H{"message": "Call again", "remind_at": "2030-05-04T00:00:00Z", "recurrence": "monthly"})
	assert.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
}

// Completing a reminder that was deleted meanwhile leaves nothing on the timeline.
func TestCompleteReminder_DeletedReminderRecordsNoCompletion(t *testing.T) {
	db := newTestDB(t)
	user := newTestUser(t, db, "owner", false)
	router := routerAs(db, user.ID, config.Config{})
	mountContacts(router)
	contact := models.Contact{UserID: user.ID, Firstname: "Ada"}
	require.NoError(t, db.Create(&contact).Error)
	w := doJSON(t, router, http.MethodPost, fmt.Sprintf("/contacts/%d/reminders", contact.ID), gin.H{"message": "Call", "remind_at": "2030-05-04T00:00:00Z", "recurrence": "monthly"})
	require.Contains(t, []int{http.StatusOK, http.StatusCreated}, w.Code, w.Body.String())
	var reminder models.Reminder
	require.NoError(t, db.First(&reminder).Error)

	const hook = "test:delete_reminder_before_complete"
	require.NoError(t, db.Callback().Update().Before("gorm:update").Register(hook, func(tx *gorm.DB) {
		if tx.Statement.Table == "reminders" {
			tx.Session(&gorm.Session{NewDB: true}).Exec("DELETE FROM reminders WHERE id = ?", reminder.ID)
		}
	}))
	t.Cleanup(func() { _ = db.Callback().Update().Remove(hook) })

	w = doRequest(router, http.MethodPost, fmt.Sprintf("/reminders/%d/complete", reminder.ID), nil, "")
	assert.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
	var completions int64
	require.NoError(t, db.Model(&models.ReminderCompletion{}).Count(&completions).Error)
	assert.Zero(t, completions)
}
