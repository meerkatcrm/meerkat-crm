package models

import (
	"strings"
	"time"

	"gorm.io/gorm"
)

// Image is a picture of a note, an activity or a contact: exactly one of the three ids
// is set. It has no soft delete, as its file goes with the row.
type Image struct {
	ID         uint  `gorm:"primaryKey;autoIncrement"`
	UserID     uint  `gorm:"not null;index"`
	NoteID     *uint `gorm:"index"`
	ActivityID *uint `gorm:"index"`
	ContactID  *uint `gorm:"index"`
	// Position orders the images of one owner; gaps are fine, ties go by id.
	Position int    `gorm:"not null;default:0"`
	File     string `gorm:"not null"` // name of a JPEG in the profile photo directory
	// Avatar is the file the contact's profile picture was cut to from this image. The
	// image is the profile picture while Contact.Photo names that file.
	Avatar    string `gorm:"not null;default:''"`
	CreatedAt time.Time
}

// ImageThumbnailFile is the name of the scaled-down copy of an image file.
func ImageThumbnailFile(file string) string {
	return strings.TrimSuffix(file, ".jpg") + "_thumb.jpg"
}

// ImageOwner is what an image belongs to: the column of images that holds its id.
type ImageOwner string

const (
	ImageOfNote     ImageOwner = "note_id"
	ImageOfActivity ImageOwner = "activity_id"
	ImageOfContact  ImageOwner = "contact_id"
)

// ImageIDs returns the ids of the images of each owner, in order.
func ImageIDs(db *gorm.DB, userID uint, owner ImageOwner, ownerIDs []uint) (map[uint][]uint, error) {
	ids := map[uint][]uint{}
	if len(ownerIDs) == 0 {
		return ids, nil
	}
	var rows []struct{ ID, OwnerID uint }
	if err := db.Model(&Image{}).Select("id", string(owner)+" AS owner_id").
		Where("user_id = ? AND "+string(owner)+" IN ?", userID, ownerIDs).
		Order("position, id").Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		ids[row.OwnerID] = append(ids[row.OwnerID], row.ID)
	}
	return ids, nil
}

// DeleteImages deletes the images that match and returns their files, thumbnails
// included, for the caller to remove once the transaction has committed.
func DeleteImages(tx *gorm.DB, userID uint, query string, args ...any) (files []string, err error) {
	var images []Image
	if err := tx.Where("user_id = ?", userID).Where(query, args...).Find(&images).Error; err != nil {
		return nil, err
	}
	if len(images) == 0 {
		return nil, nil
	}
	for _, image := range images {
		files = append(files, image.File, ImageThumbnailFile(image.File))
	}
	return files, tx.Delete(&images).Error
}

// KeepReplacedPhoto adds a contact's profile picture to its images before another takes
// its place, unless it was cut from one of them. A picture that came from a sync or an
// import would be lost otherwise. It reports whether an image now uses the file.
func KeepReplacedPhoto(tx *gorm.DB, userID, contactID uint, photo string) (bool, error) {
	if photo == "" {
		return false, nil
	}
	images := tx.Model(&Image{}).Where("user_id = ? AND contact_id = ?", userID, contactID).Session(&gorm.Session{})
	var known int64
	if err := images.Where("avatar = ?", photo).Count(&known).Error; err != nil || known > 0 {
		return false, err
	}
	var position int
	if err := images.Select("COALESCE(MAX(position) + 1, 0)").Scan(&position).Error; err != nil {
		return false, err
	}
	return true, tx.Create(&Image{UserID: userID, ContactID: &contactID, Position: position, File: photo}).Error
}
