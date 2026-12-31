package controllers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"meerkat/api"
	"meerkat/config"
	"meerkat/database"
	"meerkat/models"
	"meerkat/services"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type trashFixture struct {
	db      *gorm.DB
	dir     string
	owner   models.User
	contact models.Contact
	friend  models.Contact
	router  *gin.Engine
}

// setupTrashFixture gives the owner a contact with a photo, a note with an image, a
// reminder, a relationship, an employment entry and an activity shared with a friend,
// on a database with foreign keys enforced, as in production.
func setupTrashFixture(t *testing.T) trashFixture {
	t.Helper()
	db, err := database.InitDB(filepath.Join(t.TempDir(), "trash.db"), time.Now())
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { sqlDB.Close() })

	f := trashFixture{db: db, dir: t.TempDir(), owner: newTestUser(t, db, "owner", false)}
	f.friend = newTestContact(t, db, f.owner.ID, "Friend")
	f.contact = models.Contact{UserID: f.owner.ID, Firstname: "Ada", Lastname: "Lovelace", Photo: "photo.jpg", PhotoThumbnailFile: "thumb.jpg"}
	require.NoError(t, db.Create(&f.contact).Error)
	seedContactData(t, db, f.owner.ID, f.contact, f.friend)
	var note models.Note
	require.NoError(t, db.Where("contact_id = ?", f.contact.ID).First(&note).Error)
	require.NoError(t, db.Create(&models.Image{UserID: f.owner.ID, NoteID: &note.ID, File: "note.jpg"}).Error)
	seedCardDAVLink(t, db, f.owner.ID, f.contact.ID)
	for _, name := range []string{"photo.jpg", "thumb.jpg", "note.jpg", "note_thumb.jpg", "unrelated.jpg"} {
		require.NoError(t, os.WriteFile(filepath.Join(f.dir, name), []byte("x"), 0o644))
	}
	f.router = f.routerFor(f.owner.ID)
	return f
}

// seedCardDAVLink links the contact to a remote address book. The link must outlive the
// contact's row: the sync reads a link without a contact as "purged".
func seedCardDAVLink(t *testing.T, db *gorm.DB, userID, contactID uint) {
	t.Helper()
	conn := models.CardDAVConnection{UserID: userID, BaseURL: "https://dav.example.com", AddressBookPath: "/book/"}
	require.NoError(t, db.Where("user_id = ?", userID).FirstOrCreate(&conn).Error)
	require.NoError(t, db.Create(&models.CardDAVContactLink{
		ConnectionID: conn.ID, UserID: userID, ContactID: contactID,
		RemoteUID: fmt.Sprintf("uid-%d", contactID), RemotePath: fmt.Sprintf("/book/%d.vcf", contactID),
	}).Error)
}

func cardDAVLinks(t *testing.T, db *gorm.DB, contactID uint) (n int64) {
	t.Helper()
	require.NoError(t, db.Model(&models.CardDAVContactLink{}).Where("contact_id = ?", contactID).Count(&n).Error)
	return n
}

func (f trashFixture) routerFor(userID uint) *gin.Engine {
	router := routerAs(f.db, userID, config.Config{ProfilePhotoDir: f.dir, TrashRetentionDays: 30})
	mountContacts(router)
	RegisterTrashOperations(api.Mount(router, &router.RouterGroup, api.NewSpec()))
	return router
}

func (f trashFixture) trash(t *testing.T, router *gin.Engine) Trash {
	t.Helper()
	w := doRequest(router, http.MethodGet, "/trash/contacts", nil, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var trash Trash
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &trash))
	return trash
}

func (f trashFixture) deleteContact(t *testing.T) {
	t.Helper()
	w := doRequest(f.router, http.MethodDelete, fmt.Sprintf("/contacts/%d", f.contact.ID), nil, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

func (f trashFixture) files(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(f.dir)
	require.NoError(t, err)
	names := []string{}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

// rowsOf counts what belongs to the fixture's contact, deleted or not.
func (f trashFixture) rowsOf(t *testing.T, unscoped bool) map[string]int64 {
	t.Helper()
	counts := map[string]int64{}
	for name, model := range map[string]any{
		"contact": &models.Contact{}, "notes": &models.Note{}, "reminders": &models.Reminder{},
		"relationships": &models.Relationship{}, "employment": &models.EmploymentHistory{}, "completions": &models.ReminderCompletion{},
	} {
		q := f.db.Model(model)
		if unscoped {
			q = q.Unscoped()
		}
		column := "contact_id"
		if name == "contact" {
			column = "id"
		}
		var n int64
		require.NoError(t, q.Where(column+" = ?", f.contact.ID).Count(&n).Error)
		counts[name] = n
	}
	var links int64
	require.NoError(t, f.db.Raw("SELECT COUNT(*) FROM activity_contacts WHERE contact_id = ?", f.contact.ID).Scan(&links).Error)
	counts["activity links"] = links
	return counts
}

func TestTrash_DeletedContactIsListedAndKeepsItsFiles(t *testing.T) {
	f := setupTrashFixture(t)
	assert.Empty(t, f.trash(t, f.router).Contacts)

	f.deleteContact(t)

	trash := f.trash(t, f.router)
	require.Len(t, trash.Contacts, 1)
	listed := trash.Contacts[0]
	assert.Equal(t, f.contact.ID, listed.ID)
	assert.Equal(t, "Ada", listed.Firstname)
	assert.Equal(t, 30, trash.RetentionDays)
	require.NotNil(t, listed.PurgeAt)
	assert.Equal(t, listed.DeletedAt.AddDate(0, 0, 30), *listed.PurgeAt)
	assert.Len(t, f.files(t), 5, "files stay until the contact is purged")

	// The activity no longer shows the deleted contact, though the link is kept.
	var activity models.Activity
	require.NoError(t, f.db.Preload("Contacts").First(&activity).Error)
	require.Len(t, activity.Contacts, 1)
	assert.Equal(t, f.friend.ID, activity.Contacts[0].ID)
}

func TestTrash_NeverEmptiedAutomaticallyHasNoPurgeDate(t *testing.T) {
	f := setupTrashFixture(t)
	f.deleteContact(t)
	router := routerAs(f.db, f.owner.ID, config.Config{})
	RegisterTrashOperations(api.Mount(router, &router.RouterGroup, api.NewSpec()))

	trash := f.trash(t, router)
	require.Len(t, trash.Contacts, 1)
	assert.Nil(t, trash.Contacts[0].PurgeAt)
	assert.Zero(t, trash.RetentionDays)
}

func TestTrash_RestoreBringsBackTheContactAndItsData(t *testing.T) {
	f := setupTrashFixture(t)
	before := f.rowsOf(t, false)
	f.deleteContact(t)

	w := doRequest(f.router, http.MethodPost, fmt.Sprintf("/trash/contacts/%d/restore", f.contact.ID), nil, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	assert.Equal(t, before, f.rowsOf(t, false))
	assert.Empty(t, f.trash(t, f.router).Contacts)
	assert.Len(t, f.files(t), 5)
	var activity models.Activity
	require.NoError(t, f.db.Preload("Contacts").First(&activity).Error)
	assert.Len(t, activity.Contacts, 2, "the restored contact is on its activity again")

	// Restoring twice, or restoring a contact that was never deleted, finds nothing.
	for _, id := range []uint{f.contact.ID, f.friend.ID, 9999} {
		w := doRequest(f.router, http.MethodPost, fmt.Sprintf("/trash/contacts/%d/restore", id), nil, "")
		assert.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
	}
}

func TestTrash_PurgeRemovesRowsAndFilesForGood(t *testing.T) {
	f := setupTrashFixture(t)

	// A live contact cannot be purged.
	path := fmt.Sprintf("/trash/contacts/%d", f.contact.ID)
	assert.Equal(t, http.StatusNotFound, doRequest(f.router, http.MethodDelete, path, nil, "").Code)

	f.deleteContact(t)
	w := doRequest(f.router, http.MethodDelete, path, nil, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	for name, n := range f.rowsOf(t, true) {
		assert.Zero(t, n, name)
	}
	assert.Equal(t, []string{"unrelated.jpg"}, f.files(t))
	assert.EqualValues(t, 1, cardDAVLinks(t, f.db, f.contact.ID), "the link stays, to tell the sync the contact was purged")
	assert.Empty(t, f.trash(t, f.router).Contacts)
	var kept int64
	require.NoError(t, f.db.Model(&models.Contact{}).Where("id = ?", f.friend.ID).Count(&kept).Error)
	assert.EqualValues(t, 1, kept)
	assert.Equal(t, http.StatusNotFound, doRequest(f.router, http.MethodDelete, path, nil, "").Code)
}

func TestTrash_EmptyPurgesOnlyTheCallersTrash(t *testing.T) {
	f := setupTrashFixture(t)
	other := newTestUser(t, f.db, "other", false)
	theirs := newTestContact(t, f.db, other.ID, "Theirs")
	require.NoError(t, f.db.Delete(&theirs).Error)
	f.deleteContact(t)
	require.NoError(t, f.db.Delete(&f.friend).Error)

	w := doRequest(f.router, http.MethodDelete, "/trash/contacts", nil, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"purged":2}`, w.Body.String())

	var left []uint
	require.NoError(t, f.db.Unscoped().Model(&models.Contact{}).Pluck("id", &left).Error)
	assert.Equal(t, []uint{theirs.ID}, left)
}

func TestTrash_AnotherUsersTrashIsOutOfReach(t *testing.T) {
	f := setupTrashFixture(t)
	f.deleteContact(t)
	intruder := f.routerFor(newTestUser(t, f.db, "intruder", false).ID)

	assert.Empty(t, f.trash(t, intruder).Contacts)
	for _, route := range [][2]string{
		{http.MethodPost, fmt.Sprintf("/trash/contacts/%d/restore", f.contact.ID)},
		{http.MethodDelete, fmt.Sprintf("/trash/contacts/%d", f.contact.ID)},
	} {
		assert.Equal(t, http.StatusNotFound, doRequest(intruder, route[0], route[1], nil, "").Code, route[1])
	}
	w := doRequest(intruder, http.MethodDelete, "/trash/contacts", nil, "")
	assert.JSONEq(t, `{"purged":0}`, w.Body.String())

	require.Len(t, f.trash(t, f.router).Contacts, 1)
	assert.Len(t, f.files(t), 5)
}

func TestPurgeExpiredTrash(t *testing.T) {
	f := setupTrashFixture(t)
	f.deleteContact(t)
	require.NoError(t, f.db.Delete(&f.friend).Error)
	now := time.Now()
	require.NoError(t, f.db.Unscoped().Model(&models.Contact{}).Where("id = ?", f.contact.ID).
		UpdateColumn("deleted_at", now.AddDate(0, 0, -31)).Error)

	// Deleted before this database had a trash: the retention counts from then.
	n, err := services.PurgeExpiredTrash(f.db, 30, f.dir, now)
	require.NoError(t, err)
	assert.Zero(t, n, "a contact deleted before the trash existed is kept for the retention")
	purgeAt := f.trash(t, f.router).Contacts[1].PurgeAt
	require.NotNil(t, purgeAt)
	assert.WithinDuration(t, now.AddDate(0, 0, 30), *purgeAt, time.Minute, "the trash names the day it is really purged")
	require.NoError(t, f.db.Exec("UPDATE trash_epoch SET started_at = ?", now.AddDate(0, 0, -60)).Error)

	// No retention: nothing is purged, however old.
	n, err = services.PurgeExpiredTrash(f.db, 0, f.dir, now)
	require.NoError(t, err)
	assert.Zero(t, n)

	n, err = services.PurgeExpiredTrash(f.db, 30, f.dir, now)
	require.NoError(t, err)
	assert.Equal(t, 1, n)

	trash := f.trash(t, f.router)
	require.Len(t, trash.Contacts, 1, "the contact deleted today stays")
	assert.Equal(t, f.friend.ID, trash.Contacts[0].ID)
	assert.Equal(t, []string{"unrelated.jpg"}, f.files(t))
}

func TestTrash_RestoreDropsAnImmichLinkAnotherContactTookMeanwhile(t *testing.T) {
	f := setupTrashFixture(t)
	const person = "00000000-0000-4000-8000-00000000000a"
	// The heir is there before the delete, so the test writes nothing while the
	// delete's webhook still runs; it takes the person only in the story.
	require.NoError(t, f.db.Model(&f.contact).UpdateColumn("immich_person_id", person).Error)
	require.NoError(t, f.db.Create(&models.Contact{UserID: f.contact.UserID, Firstname: "Heir", ImmichPersonID: person}).Error)
	f.deleteContact(t)

	w := doRequest(f.router, http.MethodPost, fmt.Sprintf("/trash/contacts/%d/restore", f.contact.ID), nil, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var restored models.Contact
	require.NoError(t, f.db.First(&restored, f.contact.ID).Error)
	assert.Empty(t, restored.ImmichPersonID, "one person belongs to one contact")
}
