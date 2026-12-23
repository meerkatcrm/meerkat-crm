package models

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// DeleteContactCascade moves a contact to the trash: it soft-deletes the contact
// together with everything that hangs off it. Soft deletes do not trigger the
// database's ON DELETE CASCADE, so every path that removes a contact (API, CardDAV,
// remote sync) must go through here; otherwise its reminders keep being emailed and
// its relationships' birthdays keep showing up. Call it inside a transaction.
//
// Its activity and gift links and its photo and note image files stay, so
// RestoreContactCascade brings them back; readers of activity_contacts and gift_contacts
// leave out deleted contacts.
// HardDeleteContact removes them when the contact is purged from the trash.
func DeleteContactCascade(tx *gorm.DB, userID, contactID uint) error {
	for _, child := range contactChildren() {
		if err := tx.Where("contact_id = ? AND user_id = ?", contactID, userID).Delete(child).Error; err != nil {
			return err
		}
	}

	// Relationships of other contacts that point at this one keep their own
	// name and type, but must not link to a contact that is in the trash. A
	// restore does not link them again. Unscoped: a relationship of a contact
	// that is itself in the trash must not come back pointing here.
	if err := tx.Unscoped().Model(&Relationship{}).
		Where("related_contact_id = ? AND user_id = ?", contactID, userID).
		Update("related_contact_id", nil).Error; err != nil {
		return err
	}

	// A deleted contact can no longer be the user's own.
	if err := ClearSelfContact(tx, userID, contactID); err != nil {
		return err
	}

	return tx.Where("user_id = ?", userID).Delete(&Contact{}, contactID).Error
}

// contactChildren are the soft-deleted models that go to the trash with their contact.
func contactChildren() []any {
	return []any{&Reminder{}, &Note{}, &Relationship{}, &EmploymentHistory{}, &LifeEvent{}}
}

// deletedWithWindow is how long before a contact's own deletion its children may have
// been deleted and still count as deleted with it. DeleteContactCascade deletes them
// first, in the same transaction, so the gap is milliseconds; a note the user deleted
// by hand before that stays deleted on restore. A recorded batch would be exact, but
// contacts already in the trash have none, and no one deletes a note and then its
// contact within two seconds.
const deletedWithWindow = 2 * time.Second

// RestoreContactCascade takes a contact out of the trash, with the notes, reminders,
// relationships, employment history and life events that were deleted with it. It returns
// gorm.ErrRecordNotFound when the user has no such contact in the trash. Call it
// inside a transaction.
func RestoreContactCascade(tx *gorm.DB, userID, contactID uint) (*Contact, error) {
	var contact Contact
	if err := tx.Unscoped().Where("id = ? AND user_id = ? AND deleted_at IS NOT NULL", contactID, userID).First(&contact).Error; err != nil {
		return nil, err
	}
	deletedAt := contact.DeletedAt.Time

	for _, child := range contactChildren() {
		// Compared in Go: SQLite holds timestamps as text, which only compares
		// correctly when every value has the same UTC offset.
		var rows []struct {
			ID        uint
			DeletedAt time.Time
		}
		if err := tx.Unscoped().Model(child).Select("id", "deleted_at").
			Where("contact_id = ? AND user_id = ? AND deleted_at IS NOT NULL", contactID, userID).
			Find(&rows).Error; err != nil {
			return nil, err
		}
		var ids []uint
		for _, row := range rows {
			if gap := deletedAt.Sub(row.DeletedAt); gap >= 0 && gap <= deletedWithWindow {
				ids = append(ids, row.ID)
			}
		}
		if len(ids) == 0 {
			continue
		}
		if err := tx.Unscoped().Model(child).Where("id IN ?", ids).UpdateColumn("deleted_at", nil).Error; err != nil {
			return nil, err
		}
	}

	// UpdateColumns skips the Contact hooks and leaves updated_at alone.
	updates := map[string]any{"deleted_at": nil}
	if strings.HasSuffix(contact.VCardUID, fmt.Sprintf("-deleted-%d", contact.ID)) {
		// ReleaseDeletedVCardUID gave its UID to a newer contact. Told by the suffix
		// it appends: a UID that ends this way by itself would get a new one too,
		// which is as unlikely as it is harmless next to keeping a made-up UID.
		updates["vcard_uid"] = uuid.New().String()
	}
	if err := tx.Unscoped().Model(&Contact{}).Where("id = ? AND user_id = ?", contactID, userID).UpdateColumns(updates).Error; err != nil {
		return nil, err
	}
	// A fresh struct: loading into contact would keep its DeletedAt.
	var restored Contact
	if err := tx.Where("user_id = ?", userID).First(&restored, contactID).Error; err != nil {
		return nil, err
	}
	return &restored, nil
}

// HardDeleteContact removes a contact's row and every row that belongs to it, for
// good. Its files are the caller's to remove, after the commit. A CardDAV link of the
// contact stays: a link without a contact tells the sync that the contact was purged,
// so it deletes the remote copy or, when it only pulls, never imports it again. Call
// it inside a transaction.
func HardDeleteContact(tx *gorm.DB, userID, contactID uint) error {
	for _, child := range append(contactChildren(), &ReminderCompletion{}) {
		if err := tx.Unscoped().Where("contact_id = ? AND user_id = ?", contactID, userID).Delete(child).Error; err != nil {
			return err
		}
	}
	if err := tx.Unscoped().Model(&Relationship{}).
		Where("related_contact_id = ? AND user_id = ?", contactID, userID).
		UpdateColumn("related_contact_id", nil).Error; err != nil {
		return err
	}
	if err := tx.Exec("DELETE FROM activity_contacts WHERE contact_id = ? AND activity_id IN (SELECT id FROM activities WHERE user_id = ?)", contactID, userID).Error; err != nil {
		return err
	}
	if err := DeleteGiftLinks(tx, userID, contactID); err != nil {
		return err
	}
	if err := tx.Where("user_id = ? AND (contact_a_id = ? OR contact_b_id = ?)", userID, contactID, contactID).
		Delete(&ContactDuplicateDismissal{}).Error; err != nil {
		return err
	}
	if err := ClearSelfContact(tx, userID, contactID); err != nil {
		return err
	}
	return tx.Unscoped().Where("user_id = ?", userID).Delete(&Contact{}, contactID).Error
}

// ReleaseDeletedVCardUID frees a vCard UID that only soft-deleted contacts still
// hold. The unique (user_id, vcard_uid) index counts deleted rows, so creating a
// contact whose UID was used by a deleted one would otherwise fail on every
// retry. The tombstone keeps a recognisable UID of its own.
func ReleaseDeletedVCardUID(tx *gorm.DB, userID uint, uid string) error {
	if uid == "" {
		return nil
	}
	return tx.Unscoped().Model(&Contact{}).
		Where("user_id = ? AND vcard_uid = ? AND deleted_at IS NOT NULL", userID, uid).
		UpdateColumn("vcard_uid", gorm.Expr("vcard_uid || '-deleted-' || id")).Error
}

// ClearSelfContact drops the user's "me" mark if it points at contactID.
func ClearSelfContact(tx *gorm.DB, userID, contactID uint) error {
	return tx.Model(&User{}).
		Where("id = ? AND self_contact_id = ?", userID, contactID).
		Update("self_contact_id", nil).Error
}

// ExcludeSelfContact is a query scope on contacts that leaves out the one the user marked as
// themself, for lists that prompt the user about other people (birthdays, "stay in touch").
func ExcludeSelfContact(userID uint) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		return db.Where("contacts.id NOT IN (SELECT self_contact_id FROM users WHERE id = ? AND self_contact_id IS NOT NULL)", userID)
	}
}
