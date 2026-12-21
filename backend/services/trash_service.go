package services

import (
	"errors"
	"time"

	"meerkat/carddav"
	"meerkat/models"

	"gorm.io/gorm"
)

// ErrNotInTrash means the contact does not exist, is not in the trash, or belongs
// to another user.
var ErrNotInTrash = errors.New("contact not in trash")

// ListTrashedContacts returns the user's deleted contacts, newest deletion first.
func ListTrashedContacts(db *gorm.DB, userID uint) ([]models.Contact, error) {
	var contacts []models.Contact
	err := db.Unscoped().Select("id", "firstname", "lastname", "nickname", "deleted_at").
		Where("user_id = ? AND deleted_at IS NOT NULL", userID).
		Order("deleted_at DESC, id DESC").
		Find(&contacts).Error
	return contacts, err
}

// RestoreTrashedContact takes a contact out of the trash, with what was deleted with it.
func RestoreTrashedContact(db *gorm.DB, userID, id uint) (*models.Contact, error) {
	var restored *models.Contact
	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		restored, err = models.RestoreContactCascade(tx, userID, id)
		if err != nil {
			return err
		}
		// Its Immich person may have been linked to another contact meanwhile: one
		// person belongs to one contact.
		return tx.Model(&models.Contact{}).
			Where("id = ? AND immich_person_id != '' AND EXISTS (SELECT 1 FROM contacts o WHERE o.user_id = ? "+
				"AND o.immich_person_id = contacts.immich_person_id AND o.id <> contacts.id AND o.deleted_at IS NULL)", id, userID).
			UpdateColumn("immich_person_id", "").Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotInTrash
	}
	return restored, err
}

// PurgeTrashedContact deletes one contact in the trash for good, with its files.
func PurgeTrashedContact(db *gorm.DB, userID, id uint, photoDir string) error {
	return purgeTrashed(db, userID, id, photoDir, nil)
}

// EmptyTrash deletes every contact in the user's trash for good and returns how many.
func EmptyTrash(db *gorm.DB, userID uint, photoDir string) (int, error) {
	var ids []uint
	if err := db.Unscoped().Model(&models.Contact{}).
		Where("user_id = ? AND deleted_at IS NOT NULL", userID).Pluck("id", &ids).Error; err != nil {
		return 0, err
	}
	return purgeEach(ids, func(id uint) error { return purgeTrashed(db, userID, id, photoDir, nil) })
}

// PurgeExpiredTrash deletes for good, for every user, the contacts that have been in
// the trash for more than retentionDays. A retention below one day purges nothing.
func PurgeExpiredTrash(db *gorm.DB, retentionDays int, photoDir string, now time.Time) (int, error) {
	if retentionDays < 1 {
		return 0, nil
	}
	cutoff := now.AddDate(0, 0, -retentionDays)
	var trashed []models.Contact
	if err := db.Unscoped().Select("id", "user_id", "deleted_at").
		Where("deleted_at IS NOT NULL").Find(&trashed).Error; err != nil {
		return 0, err
	}
	owner := make(map[uint]uint, len(trashed))
	var ids []uint
	for _, c := range trashed {
		// Compared in Go: SQLite holds timestamps as text, which only sorts
		// correctly when every value has the same UTC offset.
		if c.DeletedAt.Time.Before(cutoff) {
			owner[c.ID] = c.UserID
			ids = append(ids, c.ID)
		}
	}
	return purgeEach(ids, func(id uint) error { return purgeTrashed(db, owner[id], id, photoDir, &cutoff) })
}

// purgeEach purges every id and returns how many were still in the trash.
func purgeEach(ids []uint, purge func(id uint) error) (int, error) {
	purged := 0
	for _, id := range ids {
		if err := purge(id); errors.Is(err, ErrNotInTrash) {
			continue // restored since it was listed
		} else if err != nil {
			return purged, err
		}
		purged++
	}
	return purged, nil
}

// purgeTrashed deletes one trashed contact for good, then its photo and the images
// of its notes. With before set, only a contact deleted before then goes: the caller
// listed it outside the transaction, and it may have been restored and deleted again.
func purgeTrashed(db *gorm.DB, userID, id uint, photoDir string, before *time.Time) error {
	var files []string
	err := db.Transaction(func(tx *gorm.DB) error {
		var contact models.Contact
		if err := tx.Unscoped().Select("id", "photo", "photo_thumbnail_file", "deleted_at").
			Where("id = ? AND user_id = ? AND deleted_at IS NOT NULL", id, userID).First(&contact).Error; err != nil {
			return err
		}
		if before != nil && !contact.DeletedAt.Time.Before(*before) {
			return gorm.ErrRecordNotFound
		}
		if err := tx.Unscoped().Model(&models.Note{}).
			Where("contact_id = ? AND user_id = ? AND image <> ''", id, userID).Pluck("image", &files).Error; err != nil {
			return err
		}
		files = append(files, contact.Photo, contact.PhotoThumbnailFile)
		return models.HardDeleteContact(tx, userID, id)
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotInTrash
	}
	if err != nil {
		return err
	}
	// Files go after the commit: a failed transaction must not lose them.
	carddav.RemoveContactPhotoFile(photoDir, files...)
	return nil
}
