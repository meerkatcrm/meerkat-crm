package models

import (
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestDeleteContactCascade(t *testing.T) {
	db := setupTestDB(t)
	if err := db.AutoMigrate(&LifeEvent{}, &Gift{}, &Reminder{}, &ReminderCompletion{}, &Note{}, &Relationship{}, &Activity{}, &User{}, &ContactDuplicateDismissal{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	gone := Contact{UserID: 1, Firstname: "Gone"}
	kept := Contact{UserID: 1, Firstname: "Kept"}
	foreign := Contact{UserID: 2, Firstname: "Foreign"}
	for _, c := range []*Contact{&gone, &kept, &foreign} {
		if err := db.Create(c).Error; err != nil {
			t.Fatalf("create contact: %v", err)
		}
	}
	// Only the deleted contact's "me" mark goes, never another user's.
	for _, u := range []User{
		{Model: gorm.Model{ID: 1}, Username: "one", Email: "one@example.com", SelfContactID: &gone.ID},
		{Model: gorm.Model{ID: 2}, Username: "two", Email: "two@example.com", SelfContactID: &foreign.ID},
	} {
		if err := db.Create(&u).Error; err != nil {
			t.Fatalf("create user: %v", err)
		}
	}
	activity := Activity{UserID: 1, Title: "Dinner", Date: time.Now(), Contacts: []Contact{gone, kept}}
	seed := []any{
		&Reminder{UserID: 1, ContactID: &gone.ID, Message: "call", RemindAt: time.Now(), Recurrence: "once"},
		&Reminder{UserID: 1, ContactID: &kept.ID, Message: "write", RemindAt: time.Now(), Recurrence: "once"},
		&Note{UserID: 1, ContactID: &gone.ID, Content: "note", Date: time.Now()},
		&ReminderCompletion{UserID: 1, ContactID: gone.ID, Message: "called", CompletedAt: time.Now()},
		&ContactDuplicateDismissal{UserID: 1, ContactAID: gone.ID, ContactBID: kept.ID},
		&EmploymentHistory{UserID: 1, ContactID: gone.ID, Organization: "Acme"},
		&Relationship{UserID: 1, ContactID: gone.ID, Name: "Kid", Type: "child"},
		&Relationship{UserID: 1, ContactID: kept.ID, Name: "Gone", Type: "friend", RelatedContactID: &gone.ID},
		&activity,
	}
	for _, row := range seed {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("seed %T: %v", row, err)
		}
	}

	// The wrong owner deletes nothing.
	if err := db.Transaction(func(tx *gorm.DB) error { return DeleteContactCascade(tx, 2, gone.ID) }); err != nil {
		t.Fatalf("cascade as other user: %v", err)
	}
	if n := count(t, db, &Contact{}, "id = ?", gone.ID); n != 1 {
		t.Fatalf("another user's cascade deleted the contact")
	}
	if n := count(t, db, &User{}, "id = 1 AND self_contact_id = ?", gone.ID); n != 1 {
		t.Fatalf("another user's cascade cleared the self contact mark")
	}

	if err := db.Transaction(func(tx *gorm.DB) error { return DeleteContactCascade(tx, 1, gone.ID) }); err != nil {
		t.Fatalf("cascade: %v", err)
	}

	for name, got := range map[string]int64{
		"contact":            count(t, db, &Contact{}, "id = ?", gone.ID),
		"reminders":          count(t, db, &Reminder{}, "contact_id = ?", gone.ID),
		"notes":              count(t, db, &Note{}, "contact_id = ?", gone.ID),
		"employment history": count(t, db, &EmploymentHistory{}, "contact_id = ?", gone.ID),
		"own relationships":  count(t, db, &Relationship{}, "contact_id = ?", gone.ID),
		"incoming link":      count(t, db, &Relationship{}, "related_contact_id = ?", gone.ID),
		"self contact mark":  count(t, db, &User{}, "id = 1 AND self_contact_id IS NOT NULL"),
	} {
		if got != 0 {
			t.Errorf("%s: %d rows left", name, got)
		}
	}
	for name, got := range map[string]int64{
		"activity membership, kept for a restore": countRaw(t, db, "SELECT COUNT(*) FROM activity_contacts WHERE contact_id = ?", gone.ID),
		"other contact":                count(t, db, &Contact{}, "id = ?", kept.ID),
		"other contact's reminder":     count(t, db, &Reminder{}, "contact_id = ?", kept.ID),
		"incoming relationship itself": count(t, db, &Relationship{}, "contact_id = ? AND name = ?", kept.ID, "Gone"),
		"activity":                     count(t, db, &Activity{}, "id = ?", activity.ID),
		"other activity membership":    countRaw(t, db, "SELECT COUNT(*) FROM activity_contacts WHERE contact_id = ?", kept.ID),
		"other user's self mark":       count(t, db, &User{}, "id = 2 AND self_contact_id = ?", foreign.ID),
	} {
		if got != 1 {
			t.Errorf("%s: want 1 row, got %d", name, got)
		}
	}

	// A note the user deleted by hand before the contact, even seconds before, stays
	// deleted when the contact comes back.
	old := Note{UserID: 1, ContactID: &gone.ID, Content: "old", Date: time.Now()}
	if err := db.Create(&old).Error; err != nil {
		t.Fatalf("seed old note: %v", err)
	}
	if err := db.Model(&old).UpdateColumn("deleted_at", time.Now().Add(-5*time.Second)).Error; err != nil {
		t.Fatalf("delete old note: %v", err)
	}

	// Restore: only the owner's, and only a contact that is in the trash.
	for name, args := range map[string][2]uint{"other user": {2, gone.ID}, "live contact": {1, kept.ID}} {
		err := db.Transaction(func(tx *gorm.DB) error {
			_, err := RestoreContactCascade(tx, args[0], args[1])
			return err
		})
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("restore as %s: want not found, got %v", name, err)
		}
	}
	var restored *Contact
	if err := db.Transaction(func(tx *gorm.DB) (err error) {
		restored, err = RestoreContactCascade(tx, 1, gone.ID)
		return err
	}); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restored.Firstname != "Gone" || restored.DeletedAt.Valid {
		t.Fatalf("restored contact: %+v", restored)
	}
	for name, got := range map[string]int64{
		"contact":             count(t, db, &Contact{}, "id = ?", gone.ID),
		"reminders":           count(t, db, &Reminder{}, "contact_id = ?", gone.ID),
		"notes":               count(t, db, &Note{}, "contact_id = ?", gone.ID),
		"employment history":  count(t, db, &EmploymentHistory{}, "contact_id = ?", gone.ID),
		"own relationships":   count(t, db, &Relationship{}, "contact_id = ?", gone.ID),
		"activity membership": countRaw(t, db, "SELECT COUNT(*) FROM activity_contacts WHERE contact_id = ?", gone.ID),
	} {
		if got != 1 {
			t.Errorf("after restore, %s: want 1 row, got %d", name, got)
		}
	}

	// Hard delete: the wrong owner removes nothing, the owner removes every row.
	if err := db.Transaction(func(tx *gorm.DB) error { return HardDeleteContact(tx, 2, gone.ID) }); err != nil {
		t.Fatalf("hard delete as other user: %v", err)
	}
	if n := count(t, db, &Note{}, "contact_id = ?", gone.ID); n != 1 {
		t.Fatalf("another user's hard delete removed notes")
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return HardDeleteContact(tx, 1, gone.ID) }); err != nil {
		t.Fatalf("hard delete: %v", err)
	}
	for _, table := range []string{"contacts WHERE id", "reminders WHERE contact_id", "reminder_completions WHERE contact_id", "notes WHERE contact_id",
		"employment_histories WHERE contact_id", "relationships WHERE contact_id", "activity_contacts WHERE contact_id", "contact_duplicate_dismissals WHERE contact_a_id"} {
		if n := countRaw(t, db, "SELECT COUNT(*) FROM "+table+" = ?", gone.ID); n != 0 {
			t.Errorf("after hard delete, %s: %d rows left", table, n)
		}
	}
	if n := count(t, db, &Contact{}, "id = ?", kept.ID); n != 1 {
		t.Errorf("hard delete removed another contact")
	}
}

// Two linked contacts are both deleted; restoring one must not link it to the other in the trash.
func TestRestoredRelationshipDoesNotPointIntoTheTrash(t *testing.T) {
	db := setupTestDB(t)
	if err := db.AutoMigrate(&LifeEvent{}, &Reminder{}, &Note{}, &Relationship{}, &User{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	ada := Contact{UserID: 1, Firstname: "Ada"}
	ben := Contact{UserID: 1, Firstname: "Ben"}
	for _, c := range []*Contact{&ada, &ben} {
		if err := db.Create(c).Error; err != nil {
			t.Fatalf("create: %v", err)
		}
	}
	if err := db.Create(&Relationship{UserID: 1, ContactID: ada.ID, Name: "Ben", Type: "friend", RelatedContactID: &ben.ID}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
	for _, id := range []uint{ada.ID, ben.ID} {
		if err := DeleteContactCascade(db, 1, id); err != nil {
			t.Fatalf("delete: %v", err)
		}
	}
	if _, err := RestoreContactCascade(db, 1, ada.ID); err != nil {
		t.Fatalf("restore: %v", err)
	}
	var rel Relationship
	if err := db.Where("contact_id = ?", ada.ID).First(&rel).Error; err != nil {
		t.Fatalf("restored relationship: %v", err)
	}
	if rel.RelatedContactID != nil {
		t.Errorf("restored relationship links to contact %d, which is in the trash", *rel.RelatedContactID)
	}
}

func TestRestoreContactCascadeReplacesAReleasedVCardUID(t *testing.T) {
	db := setupTestDB(t)
	if err := db.AutoMigrate(&LifeEvent{}, &Reminder{}, &Note{}, &Relationship{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	old := Contact{UserID: 1, Firstname: "Old", VCardUID: "uid-1"}
	if err := db.Create(&old).Error; err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := db.Delete(&old).Error; err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := ReleaseDeletedVCardUID(db, 1, "uid-1"); err != nil {
		t.Fatalf("release: %v", err)
	}
	restored, err := RestoreContactCascade(db, 1, old.ID)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restored.VCardUID == "" || strings.Contains(restored.VCardUID, "uid-1") {
		t.Errorf("restored contact kept the released UID: %q", restored.VCardUID)
	}
}

func count(t *testing.T, db *gorm.DB, model any, query string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := db.Model(model).Where(query, args...).Count(&n).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

func countRaw(t *testing.T, db *gorm.DB, query string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := db.Raw(query, args...).Scan(&n).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

func TestReleaseDeletedVCardUID(t *testing.T) {
	db := setupTestDB(t)
	if err := db.Exec("CREATE UNIQUE INDEX idx_contacts_vcard_uid_user ON contacts(user_id, vcard_uid)").Error; err != nil {
		t.Fatal(err)
	}
	deleted := Contact{UserID: 1, Firstname: "Old", VCardUID: "uid-1"}
	live := Contact{UserID: 1, Firstname: "Live", VCardUID: "uid-2"}
	for _, c := range []*Contact{&deleted, &live} {
		if err := db.Create(c).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Delete(&deleted).Error; err != nil {
		t.Fatal(err)
	}

	if err := db.Create(&Contact{UserID: 1, Firstname: "New", VCardUID: "uid-1"}).Error; err == nil {
		t.Fatal("expected the deleted contact to still hold its UID")
	}
	for _, uid := range []string{"uid-1", "uid-2"} {
		if err := ReleaseDeletedVCardUID(db, 1, uid); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&Contact{UserID: 1, Firstname: "New", VCardUID: "uid-1"}).Error; err != nil {
		t.Fatalf("UID of a deleted contact was not released: %v", err)
	}
	if n := count(t, db, &Contact{}, "vcard_uid = ?", "uid-2"); n != 1 {
		t.Errorf("a live contact's UID was touched")
	}
}
