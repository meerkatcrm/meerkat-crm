package controllers

import (
	"context"
	"errors"
	"meerkat/api"
	"meerkat/carddav"
	apperrors "meerkat/errors"
	"meerkat/logger"
	"meerkat/models"
	"meerkat/services"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/nfnt/resize"
	"gorm.io/gorm"
)

// Notes and activities can carry one optional image each. The image is a JPEG
// in the profile photo directory; the row's image column holds its filename.

// maxItemImageSize caps the longest side of a stored note or activity image.
const maxItemImageSize = 1600

// imageItem names a soft-deletable table with an image column. A table name
// rather than a shared model value: GORM writes updates back into a model.
type imageItem struct {
	Table string
	Name  string
	// Event is the webhook fired when the image changes, with load's result as
	// payload: the same item an update through the regular endpoint would send.
	Event string
	load  func(db *gorm.DB, id, userID uint) (any, error)
}

var imageItems = []imageItem{
	{Table: "notes", Name: "Note", Event: "note.updated",
		load: func(db *gorm.DB, id, userID uint) (any, error) {
			var note models.Note
			err := db.Where("user_id = ?", userID).First(&note, "id = ?", id).Error
			return note, err
		}},
	{Table: "activities", Name: "Activity", Event: "activity.updated",
		load: func(db *gorm.DB, id, userID uint) (any, error) {
			var activity models.Activity
			err := db.Preload("Contacts", "contacts.user_id = ?", userID).Where("user_id = ?", userID).First(&activity, "id = ?", id).Error
			return activity, err
		}},
}

// RegisterItemImageOperations adds the image operations of notes and activities to a,
// the authenticated API.
func RegisterItemImageOperations(a huma.API) {
	for _, it := range imageItems {
		name, path, tags := strings.ToLower(it.Name), "/"+it.Table+"/{id}/image", []string{it.Table}
		api.Register(a, huma.Operation{
			OperationID: "get-" + name + "-image", Method: http.MethodGet, Path: path,
			Summary: "Download the image of " + withArticle(name), Tags: tags,
			Responses: map[string]*huma.Response{"200": {
				Description: "The image, a JPEG file",
				Content:     map[string]*huma.MediaType{"image/jpeg": {Schema: &huma.Schema{Type: "string", Format: "binary"}}},
			}},
		}, func(ctx context.Context, in *idInput) (*huma.StreamResponse, error) { return it.get(ctx, in.ID) })
		api.Register(a, huma.Operation{
			OperationID: "upload-" + name + "-image", Method: http.MethodPost, Path: path,
			Summary: "Set or replace the image of " + withArticle(name), Tags: tags,
			Description: "Takes a JPEG, PNG or HEIC file of at most 10 MB. It is scaled down to at most 1600 pixels " +
				"on its longer side and stored as JPEG. Refused in demo mode.",
		}, func(ctx context.Context, in *idInput) (*out[ItemImage], error) { return it.upload(ctx, in.ID) })
		// The handler reads the form itself, after the item is found, so the body is
		// described here: huma would parse and validate a body the operation declares.
		a.OpenAPI().Paths[path].Post.RequestBody = &huma.RequestBody{
			Required: true,
			Content: map[string]*huma.MediaType{"multipart/form-data": {Schema: &huma.Schema{
				Type:       "object",
				Properties: map[string]*huma.Schema{"image": {Type: "string", Format: "binary", Description: "The image"}},
				Required:   []string{"image"},
			}}},
		}
		api.Register(a, huma.Operation{
			OperationID: "delete-" + name + "-image", Method: http.MethodDelete, Path: path,
			Summary: "Remove the image of " + withArticle(name), Tags: tags,
			Description: "Answers 404 when there is no image. Refused in demo mode.",
		}, func(ctx context.Context, in *idInput) (*out[ItemImage], error) { return it.remove(ctx, in.ID) })
	}
}

func withArticle(name string) string {
	if strings.HasPrefix(name, "a") {
		return "an " + name
	}
	return "a " + name
}

// ItemImage is the image a note or activity has after a change.
type ItemImage struct {
	Image string `json:"image" doc:"File name of the image, empty when it was removed"`
}

// notifyImageChanged fires the item's update webhook, so consumers learn the
// new filename (a PUT that preceded the image change carried the old one).
func (it imageItem) notifyImageChanged(r request, id uint) {
	item, err := it.load(r.db, id, r.userID)
	if err != nil {
		logger.FromContext(r.c).Warn().Err(err).Str("item", it.Name).Msg("Failed to load item for webhook after image change")
		return
	}
	go services.TriggerWebhooks(r.db, r.cfg(), r.userID, it.Event, item, r.clock())
}

func (it imageItem) owned(r request, id uint) *gorm.DB {
	return r.db.Table(it.Table).Where("id = ? AND user_id = ? AND deleted_at IS NULL", id, r.userID)
}

// ownedImage returns the image filename of the caller's item.
func (it imageItem) ownedImage(r request, id uint) (string, error) {
	var images []string
	if err := it.owned(r, id).Pluck("image", &images).Error; err != nil {
		return "", apperrors.ErrDatabase("find").WithError(err)
	}
	if len(images) == 0 {
		return "", apperrors.ErrNotFound(it.Name)
	}
	return images[0], nil
}

// setImage replaces the image filename only if it is still oldImage, so of two
// concurrent changes one fails with 409 instead of leaving the other's file orphaned.
func (it imageItem) setImage(r request, id uint, oldImage, image string) error {
	result := it.owned(r, id).Where("image = ?", oldImage).
		Updates(map[string]any{"image": image, "updated_at": r.clock().Now()})
	if result.Error != nil {
		return apperrors.ErrDatabase("update").WithError(result.Error)
	}
	if result.RowsAffected > 0 {
		return nil
	}
	var count int64
	if err := it.owned(r, id).Count(&count).Error; err != nil {
		return apperrors.ErrDatabase("update").WithError(err)
	}
	if count == 0 {
		// Deleted since it was looked up.
		return apperrors.ErrNotFound(it.Name)
	}
	return apperrors.ErrConflict("The image was changed by another request. Reload and try again")
}

// get serves the image file. It is written by Gin, so that ranges, ETag and
// If-Modified-Since work as for any file.
func (it imageItem) get(ctx context.Context, id uint) (*huma.StreamResponse, error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	image, err := it.ownedImage(r, id)
	if err != nil {
		return nil, err
	}
	if image == "" || strings.Contains(image, "..") || filepath.IsAbs(image) {
		return nil, apperrors.ErrNotFound("Image")
	}
	filePath := filepath.Join(r.cfg().ProfilePhotoDir, image)
	if _, err := os.Stat(filePath); err != nil {
		return nil, apperrors.ErrNotFound("Image")
	}
	return &huma.StreamResponse{Body: func(huma.Context) { r.c.File(filePath) }}, nil
}

// upload sets or replaces the image from the multipart field "image".
func (it imageItem) upload(ctx context.Context, id uint) (*out[ItemImage], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	cfg := r.cfg()
	if cfg.DemoMode {
		return nil, apperrors.ErrForbidden("Image changes are disabled in demo mode")
	}
	oldImage, err := it.ownedImage(r, id)
	if err != nil {
		return nil, err
	}

	const maxFileSize = 10 * 1024 * 1024
	file, err := r.c.FormFile("image")
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) || (err == nil && file.Size > maxFileSize) {
		return nil, apperrors.ErrValidation("File too large. Maximum size is 10MB")
	}
	if err != nil {
		return nil, apperrors.ErrMissingField("image")
	}

	img, err := decodeUploadedImage(file)
	if err != nil {
		if errors.Is(err, errInvalidPhoto) {
			return nil, apperrors.ErrValidation("Unsupported or damaged image. Use a JPEG, PNG or HEIC file")
		}
		return nil, apperrors.ErrInternal("Failed to process image").WithError(err)
	}

	if err := os.MkdirAll(cfg.ProfilePhotoDir, os.ModePerm); err != nil {
		return nil, apperrors.ErrInternal("Failed to create upload directory").WithError(err)
	}
	// Thumbnail keeps the aspect ratio and never upscales.
	img = resize.Thumbnail(maxItemImageSize, maxItemImageSize, img, resize.Lanczos3)
	image := uuid.New().String() + "_image.jpg"
	if err := saveImage(filepath.Join(cfg.ProfilePhotoDir, image), img); err != nil {
		// A failed encode can leave a partial file that no row refers to.
		carddav.RemoveContactPhotoFile(cfg.ProfilePhotoDir, image)
		return nil, apperrors.ErrInternal("Failed to save image").WithError(err)
	}

	if err := it.setImage(r, id, oldImage, image); err != nil {
		carddav.RemoveContactPhotoFile(cfg.ProfilePhotoDir, image)
		return nil, err
	}
	carddav.RemoveContactPhotoFile(cfg.ProfilePhotoDir, oldImage)
	it.notifyImageChanged(r, id)
	return respond(ItemImage{Image: image}), nil
}

// remove removes the image.
func (it imageItem) remove(ctx context.Context, id uint) (*out[ItemImage], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	cfg := r.cfg()
	// Uploads are off in demo mode, so a removed image could not be put back.
	if cfg.DemoMode {
		return nil, apperrors.ErrForbidden("Image changes are disabled in demo mode")
	}
	image, err := it.ownedImage(r, id)
	if err != nil {
		return nil, err
	}
	if image == "" {
		return nil, apperrors.ErrNotFound("Image")
	}
	if err := it.setImage(r, id, image, ""); err != nil {
		return nil, err
	}
	carddav.RemoveContactPhotoFile(cfg.ProfilePhotoDir, image)
	it.notifyImageChanged(r, id)
	return respond(ItemImage{Image: ""}), nil
}
