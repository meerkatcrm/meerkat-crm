package controllers

import (
	"cmp"
	"context"
	"errors"
	"image"
	"image/draw"
	"io/fs"
	"meerkat/api"
	"meerkat/carddav"
	apperrors "meerkat/errors"
	"meerkat/httputil"
	"meerkat/models"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"gorm.io/gorm"
)

// A contact's images are its photo gallery; adding, ordering and deleting them is in
// item_image_controller.go. One of them can be the profile picture. The picture itself is
// a file of its own, cut from the image (models.Image.Avatar), so everything that reads or
// replaces Contact.Photo, such as CardDAV and the imports, works without knowing of images.

func registerContactImageOperations(a huma.API, tags []string) {
	api.Register(a, huma.Operation{
		OperationID: "list-contact-images", Method: http.MethodGet, Path: "/contacts/{id}/images",
		Summary: "List a contact's images", Tags: tags,
		Description: "The contact's own images, and those of its notes and activities.",
	}, listContactImages)
	api.Register(a, huma.Operation{
		OperationID: "set-contact-profile-image", Method: http.MethodPut, Path: "/contacts/{id}/profile_image",
		Summary: "Use one of a contact's images as profile picture", Tags: tags,
		Description: "The profile picture is cut from the image, which stays as it is. A profile picture from elsewhere, " +
			"such as a sync, joins the images when it is replaced, even beyond the limit. Refused in demo mode.",
	}, setContactProfileImage)
}

// ContactImages are the pictures of a contact.
type ContactImages struct {
	ImageIDs       []uint        `json:"image_ids" nullable:"false" doc:"The contact's own images, in order. Served by GET /images/{id}."`
	ProfileImageID *uint         `json:"profile_image_id" nullable:"true" doc:"The one of image_ids that is the profile picture. null when there is no profile picture or it came from elsewhere, such as a sync"`
	Shared         []SharedImage `json:"shared" nullable:"false" doc:"Images of the contact's notes and activities, newest first"`
}

// SharedImage is an image of a note or an activity a contact is part of.
type SharedImage struct {
	ImageID uint      `json:"image_id"`
	Type    string    `json:"type" enum:"note,activity"`
	ID      uint      `json:"id" doc:"The note or activity"`
	Title   string    `json:"title" doc:"The title of the activity, or the beginning of the note"`
	Date    time.Time `json:"date"`
}

func listContactImages(ctx context.Context, in *idInput) (*out[ContactImages], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	contact, appErr := loadOwned[models.Contact](r.db, r.userID, in.ID, "Contact")
	if appErr != nil {
		return nil, appErr
	}
	failed := func(err error) error { return apperrors.ErrDatabase("Failed to retrieve images").WithError(err) }

	var own []models.Image
	if err := r.db.Where("user_id = ? AND contact_id = ?", r.userID, contact.ID).Order("position, id").Find(&own).Error; err != nil {
		return nil, failed(err)
	}
	result := ContactImages{ImageIDs: mapSlice(own, func(img models.Image) uint { return img.ID })}
	for _, img := range own {
		if img.Avatar != "" && img.Avatar == contact.Photo {
			result.ProfileImageID = &img.ID
		}
	}

	var notes, activities []SharedImage
	if err := r.db.Table("images").Joins("JOIN notes ON notes.id = images.note_id").
		Select("images.id AS image_id, 'note' AS type, notes.id AS id, substr(notes.content, 1, 100) AS title, notes.date AS date").
		Where("images.user_id = ? AND notes.user_id = ? AND notes.contact_id = ? AND notes.deleted_at IS NULL", r.userID, r.userID, contact.ID).
		Order("images.position, images.id").Scan(&notes).Error; err != nil {
		return nil, failed(err)
	}
	if err := r.db.Table("images").Joins("JOIN activities ON activities.id = images.activity_id").
		Joins("JOIN activity_contacts ON activity_contacts.activity_id = activities.id").
		Select("images.id AS image_id, 'activity' AS type, activities.id AS id, activities.title AS title, activities.date AS date").
		Where("images.user_id = ? AND activities.user_id = ? AND activity_contacts.contact_id = ? AND activities.deleted_at IS NULL", r.userID, r.userID, contact.ID).
		Order("images.position, images.id").Scan(&activities).Error; err != nil {
		return nil, failed(err)
	}
	// Stable, so the images of one note or activity keep their order.
	result.Shared = mapSlice(append(notes, activities...), func(img SharedImage) SharedImage { return img })
	slices.SortStableFunc(result.Shared, func(a, b SharedImage) int {
		return cmp.Or(b.Date.Compare(a.Date), cmp.Compare(a.Type, b.Type), cmp.Compare(b.ID, a.ID))
	})
	return respond(result), nil
}

// ImageCrop is a square part of an image, relative to its size.
type ImageCrop struct {
	X     float64 `json:"x" minimum:"0" maximum:"1" doc:"Left edge, as a fraction of the image's width"`
	Y     float64 `json:"y" minimum:"0" maximum:"1" doc:"Top edge, as a fraction of the image's height"`
	Width float64 `json:"width" exclusiveMinimum:"0" maximum:"1" doc:"Side of the square, as a fraction of the image's width"`
}

type profileImageInput struct {
	ID   uint `path:"id" minimum:"1"`
	Body struct {
		api.AcceptUnknownFields
		ImageID uint       `json:"image_id" minimum:"1" doc:"One of the contact's own images"`
		Crop    *ImageCrop `json:"crop,omitempty" doc:"The part to use; the centre of the image when missing"`
	}
}

// cut returns the part of img, moved and shrunk where it would reach over the edge.
func (c ImageCrop) cut(img image.Image) image.Image {
	b := img.Bounds()
	side := max(1, min(int(c.Width*float64(b.Dx())+0.5), b.Dx(), b.Dy()))
	x := min(int(c.X*float64(b.Dx())+0.5), b.Dx()-side)
	y := min(int(c.Y*float64(b.Dy())+0.5), b.Dy()-side)
	part := image.NewRGBA(image.Rect(0, 0, side, side))
	draw.Draw(part, part.Bounds(), img, b.Min.Add(image.Pt(x, y)), draw.Src)
	return part
}

// cutProfilePhoto stores the part of an image file as profile photo and thumbnail.
func cutProfilePhoto(dir, file string, crop *ImageCrop) (photo, thumbnail string, err error) {
	if !plainFileName(file) {
		return "", "", fs.ErrNotExist
	}
	defer httputil.AcquireImageDecode()()
	src, err := os.Open(filepath.Join(dir, file)) //nolint:gosec // plain name, directory from config
	if err != nil {
		return "", "", err
	}
	defer src.Close()
	img, _, err := image.Decode(src)
	if err != nil {
		return "", "", err
	}
	if crop == nil {
		return saveProfilePhoto(cropToSquare(img), dir)
	}
	return saveProfilePhoto(crop.cut(img), dir)
}

func setContactProfileImage(ctx context.Context, in *profileImageInput) (*out[Contact], error) {
	r, err := imageRequest(ctx)
	if err != nil {
		return nil, err
	}
	if _, appErr := loadOwned[models.Contact](r.db, r.userID, in.ID, "Contact"); appErr != nil {
		return nil, appErr
	}
	var img models.Image
	if err := r.db.Where("user_id = ? AND contact_id = ?", r.userID, in.ID).First(&img, "id = ?", in.Body.ImageID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrNotFound("Image")
		}
		return nil, apperrors.ErrDatabase("find").WithError(err)
	}
	dir := r.cfg().ProfilePhotoDir
	photo, thumbnail, err := cutProfilePhoto(dir, img.File, in.Body.Crop)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, apperrors.ErrNotFound("Image")
	}
	if err != nil {
		return nil, apperrors.ErrInternal("Failed to process image").WithError(err)
	}

	var contact models.Contact
	var unused []string
	if err := r.db.Transaction(func(tx *gorm.DB) error {
		// Read again: cutting the picture took a while.
		if err := tx.Where("user_id = ?", r.userID).First(&contact, "id = ?", in.ID).Error; err != nil {
			return err
		}
		marked := tx.Model(&models.Image{}).Where("id = ? AND user_id = ? AND contact_id = ?", img.ID, r.userID, in.ID).Update("avatar", photo)
		if marked.Error != nil {
			return marked.Error
		}
		if marked.RowsAffected == 0 {
			return gorm.ErrRecordNotFound // deleted meanwhile
		}
		old := contact
		// Asked before the photo changes, but after the image has its new avatar: when the
		// old picture was cut from this same image, no row names it any more.
		kept := false
		if old.Photo != img.Avatar {
			var err error
			if kept, err = models.KeepReplacedPhoto(tx, r.userID, contact.ID, old.Photo); err != nil {
				return err
			}
		}
		if !kept {
			unused = append(unused, old.Photo)
		}
		unused = append(unused, old.PhotoThumbnailFile)
		return updatePhotoColumns(tx, &contact, photo, thumbnail)
	}); err != nil {
		carddav.RemoveContactPhotoFile(dir, photo, thumbnail)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrNotFound("Image")
		}
		return nil, apperrors.ErrDatabase("update").WithError(err)
	}
	carddav.RemoveContactPhotoFile(dir, unused...)
	return respond(toContact(contact)), nil
}

// updatePhotoColumns writes only the photo columns: a full Save would write back every
// other field as read and undo an edit made in the meantime. UpdatedAt still moves, so
// AfterSave gives the contact a new CardDAV ETag.
func updatePhotoColumns(tx *gorm.DB, contact *models.Contact, photo, thumbnail string) error {
	return tx.Model(contact).Select("photo", "photo_thumbnail_file", "photo_thumbnail").
		Updates(map[string]any{"photo": photo, "photo_thumbnail_file": thumbnail, "photo_thumbnail": ""}).Error
}

// clearAvatarOf removes the profile picture that was cut from a deleted image, and returns
// its files.
func clearAvatarOf(tx *gorm.DB, img models.Image) ([]string, error) {
	if img.Avatar == "" {
		return nil, nil
	}
	var contact models.Contact
	err := tx.Where("user_id = ? AND photo = ?", img.UserID, img.Avatar).First(&contact, "id = ?", *img.ContactID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil // another picture took its place
	}
	if err != nil {
		return nil, err
	}
	files := []string{contact.Photo, contact.PhotoThumbnailFile}
	return files, updatePhotoColumns(tx, &contact, "", "")
}
