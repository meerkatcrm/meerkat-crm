package controllers

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"meerkat/api"
	"meerkat/carddav"
	apperrors "meerkat/errors"
	"meerkat/httputil"
	"meerkat/logger"
	"meerkat/models"
	"meerkat/services"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/nfnt/resize"
	"gorm.io/gorm"
)

// Notes, activities and contacts carry images: rows of the images table, each with a JPEG
// and a smaller copy of it in the profile photo directory. The image column of a note or an
// activity names the file of its first image, for clients that know one image only.

const (
	// maxItemImageSize caps the longest side of a stored image, imageThumbnailSize that of
	// the copy shown in lists: 160 CSS pixels at the pixel density of a phone.
	maxItemImageSize   = 1600
	imageThumbnailSize = 480
)

// imageItem names a soft-deletable table whose rows carry images. A table name
// rather than a shared model value: GORM writes updates back into a model.
type imageItem struct {
	Table string
	Name  string
	Owner models.ImageOwner
	Max   int // how many images one item takes
	// Event is the webhook fired when the images change, with load's result as
	// payload: the same item an update through the regular endpoint would send. Empty for
	// contacts, whose own data says nothing about their images.
	Event string
	load  func(r request, id uint) (any, error)
}

var imageItems = []imageItem{
	{Table: "notes", Name: "Note", Owner: models.ImageOfNote, Max: 20, Event: "note.updated",
		load: func(r request, id uint) (any, error) {
			notes := make([]models.Note, 1)
			if err := r.db.Where("user_id = ?", r.userID).First(&notes[0], "id = ?", id).Error; err != nil {
				return nil, err
			}
			err := loadNoteImages(r, notes)
			return notes[0], err
		}},
	{Table: "activities", Name: "Activity", Owner: models.ImageOfActivity, Max: 20, Event: "activity.updated",
		load: func(r request, id uint) (any, error) {
			activities := make([]models.Activity, 1)
			if err := r.db.Preload("Contacts", "contacts.user_id = ?", r.userID).Where("user_id = ?", r.userID).First(&activities[0], "id = ?", id).Error; err != nil {
				return nil, err
			}
			err := loadActivityImages(r, activities)
			return activities[0], err
		}},
	{Table: "contacts", Name: "Contact", Owner: models.ImageOfContact, Max: 50},
}

// loadImageIDs sets the image ids of every row, with one query.
func loadImageIDs[T any](r request, owner models.ImageOwner, rows []T, id func(*T) uint, set func(*T, []uint)) error {
	ownerIDs := make([]uint, len(rows))
	for i := range rows {
		ownerIDs[i] = id(&rows[i])
	}
	images, err := models.ImageIDs(r.db, r.userID, owner, ownerIDs)
	if err != nil {
		return apperrors.ErrDatabase("Failed to retrieve images").WithError(err)
	}
	for i := range rows {
		set(&rows[i], mapSlice(images[ownerIDs[i]], same))
	}
	return nil
}

func loadNoteImages(r request, notes []models.Note) error {
	return loadImageIDs(r, models.ImageOfNote, notes,
		func(n *models.Note) uint { return n.ID }, func(n *models.Note, ids []uint) { n.ImageIDs = ids })
}

func loadActivityImages(r request, activities []models.Activity) error {
	return loadImageIDs(r, models.ImageOfActivity, activities,
		func(a *models.Activity) uint { return a.ID }, func(a *models.Activity, ids []uint) { a.ImageIDs = ids })
}

// deleteWithImages deletes a note or activity together with its images. The files go
// after the commit, so a failed delete does not lose them.
func deleteWithImages(r request, item any, owner models.ImageOwner, id uint) error {
	var files []string
	if err := r.db.Transaction(func(tx *gorm.DB) error {
		var err error
		if files, err = models.DeleteImages(tx, r.userID, string(owner)+" = ?", id); err != nil {
			return err
		}
		return tx.Delete(item).Error
	}); err != nil {
		return err
	}
	carddav.RemoveContactPhotoFile(r.cfg().ProfilePhotoDir, files...)
	return nil
}

// imageUploadBody describes the multipart body of an upload. The handlers read the form
// themselves, after the item is found; huma would parse and validate a declared body.
func imageUploadBody() *huma.RequestBody {
	return &huma.RequestBody{
		Required: true,
		Content: map[string]*huma.MediaType{"multipart/form-data": {Schema: &huma.Schema{
			Type:       "object",
			Properties: map[string]*huma.Schema{"image": {Type: "string", Format: "binary", Description: "The image"}},
			Required:   []string{"image"},
		}}},
	}
}

func jpegResponse() map[string]*huma.Response {
	return map[string]*huma.Response{"200": {
		Description: "The image, a JPEG file",
		Content:     map[string]*huma.MediaType{"image/jpeg": {Schema: &huma.Schema{Type: "string", Format: "binary"}}},
	}}
}

const imageFormats = "Takes a JPEG, PNG or HEIC file of at most 10 MB. It is scaled down to at most 1600 pixels " +
	"on its longer side and stored as JPEG. Refused in demo mode."

// RegisterItemImageOperations adds the image operations to a, the authenticated API.
func RegisterItemImageOperations(a huma.API) {
	api.Register(a, huma.Operation{
		OperationID: "get-image", Method: http.MethodGet, Path: "/images/{id}",
		Summary: "Download an image", Tags: []string{"images"},
		Description: "An id always stands for the same picture, so the answer may be cached for good.",
		Responses:   jpegResponse(),
	}, getImage)
	api.Register(a, huma.Operation{
		OperationID: "delete-image", Method: http.MethodDelete, Path: "/images/{id}",
		Summary: "Delete an image", Tags: []string{"images"},
		Description: "Refused in demo mode.",
	}, deleteImage)

	for _, it := range imageItems {
		name, tags := strings.ToLower(it.Name), []string{it.Table}
		path := "/" + it.Table + "/{id}/images"
		api.Register(a, huma.Operation{
			OperationID: "add-" + name + "-image", Method: http.MethodPost, Path: path,
			Summary: "Add an image to " + withArticle(name), Tags: tags,
			Description: fmt.Sprintf("It goes after the images already there; %s takes at most %d. %s", withArticle(name), it.Max, imageFormats),
		}, func(ctx context.Context, in *idInput) (*out[ImageAdded], error) { return it.add(ctx, in.ID) })
		a.OpenAPI().Paths[path].Post.RequestBody = imageUploadBody()
		api.Register(a, huma.Operation{
			OperationID: "order-" + name + "-images", Method: http.MethodPut, Path: path,
			Summary: "Put the images of " + withArticle(name) + " in order", Tags: tags,
			Description: "Names every image once. Answers 409 when the images are not the ones named, because one was " +
				"added or deleted meanwhile. Refused in demo mode.",
		}, func(ctx context.Context, in *imageOrderInput) (*out[ImageOrder], error) {
			return it.order(ctx, in.ID, in.Body.ImageIDs)
		})

		if it.Owner == models.ImageOfContact {
			continue
		}
		// The operations from when an item had one image. Deprecated, but kept for the apps
		// that use them.
		path = "/" + it.Table + "/{id}/image"
		api.Register(a, huma.Operation{
			OperationID: "get-" + name + "-image", Method: http.MethodGet, Path: path, Deprecated: true,
			Summary: "Download the first image of " + withArticle(name), Tags: tags,
			Responses: jpegResponse(),
		}, func(ctx context.Context, in *idInput) (*huma.StreamResponse, error) { return it.getFirst(ctx, in.ID) })
		api.Register(a, huma.Operation{
			OperationID: "upload-" + name + "-image", Method: http.MethodPost, Path: path, Deprecated: true,
			Summary: "Set or replace the first image of " + withArticle(name), Tags: tags,
			Description: "Any other images stay. " + imageFormats,
		}, func(ctx context.Context, in *idInput) (*out[ItemImage], error) { return it.replaceFirst(ctx, in.ID) })
		a.OpenAPI().Paths[path].Post.RequestBody = imageUploadBody()
		api.Register(a, huma.Operation{
			OperationID: "delete-" + name + "-image", Method: http.MethodDelete, Path: path, Deprecated: true,
			Summary: "Remove the first image of " + withArticle(name), Tags: tags,
			Description: "The next image, if any, becomes the first. Answers 404 when there is no image. Refused in demo mode.",
		}, func(ctx context.Context, in *idInput) (*out[ItemImage], error) { return it.removeFirst(ctx, in.ID) })
	}
}

func withArticle(name string) string {
	if strings.HasPrefix(name, "a") {
		return "an " + name
	}
	return "a " + name
}

// ItemImage is the first image a note or activity has after a change.
type ItemImage struct {
	Image string `json:"image" doc:"File name of the first image, empty when there is none"`
}

// ImageAdded is the response to adding an image.
type ImageAdded struct {
	ID       uint   `json:"id" doc:"The new image"`
	ImageIDs []uint `json:"image_ids" nullable:"false" doc:"All images, in order"`
}

// ImageOrder lists all images of an item, in order.
type ImageOrder struct {
	ImageIDs []uint `json:"image_ids" nullable:"false" maxItems:"100" doc:"All images, in order"`
}

type imageOrderInput struct {
	ID   uint `path:"id" minimum:"1"`
	Body struct {
		api.AcceptUnknownFields
		ImageOrder
	}
}

// notifyImagesChanged fires the item's update webhook, so consumers learn the
// new images (a PUT that preceded the image change carried the old ones).
func (it imageItem) notifyImagesChanged(r request, id uint) {
	item, err := it.load(r, id)
	if err != nil {
		logger.FromContext(r.c).Warn().Err(err).Str("item", it.Name).Msg("Failed to load item for webhook after image change")
		return
	}
	go services.TriggerWebhooks(r.db, r.cfg(), r.userID, it.Event, item, r.clock())
}

func (it imageItem) owned(db *gorm.DB, userID, id uint) *gorm.DB {
	return db.Table(it.Table).Where("id = ? AND user_id = ? AND deleted_at IS NULL", id, userID)
}

// change runs fn on the images of the caller's item, in a transaction. fn returns the
// files that are unused once it is committed. created are the files an upload wrote for
// it; they go when it fails.
func (it imageItem) change(r request, id uint, created string, fn func(tx *gorm.DB, images []models.Image) (unused []string, err error)) error {
	dir := r.cfg().ProfilePhotoDir
	var unused []string
	err := r.db.Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := it.owned(tx, r.userID, id).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return apperrors.ErrNotFound(it.Name)
		}
		var images []models.Image
		if err := tx.Where("user_id = ? AND "+string(it.Owner)+" = ?", r.userID, id).Order("position, id").Find(&images).Error; err != nil {
			return err
		}
		var err error
		if unused, err = fn(tx, images); err != nil {
			return err
		}
		if it.Event == "" {
			return nil
		}
		return it.owned(tx, r.userID, id).Updates(map[string]any{
			"image":      gorm.Expr("COALESCE((SELECT file FROM images WHERE "+string(it.Owner)+" = ? ORDER BY position, id LIMIT 1), '')", id),
			"updated_at": r.clock().Now(),
		}).Error
	})
	if err != nil {
		if created != "" {
			carddav.RemoveContactPhotoFile(dir, created, models.ImageThumbnailFile(created))
		}
		var appErr *apperrors.AppError
		if errors.As(err, &appErr) {
			return appErr
		}
		return apperrors.ErrDatabase("Failed to change the images").WithError(err)
	}
	carddav.RemoveContactPhotoFile(dir, unused...)
	if it.Event != "" {
		it.notifyImagesChanged(r, id)
	}
	return nil
}

// newImage is the row for a file at position of the item.
func (it imageItem) newImage(r request, id uint, position int, file string) models.Image {
	img := models.Image{UserID: r.userID, Position: position, File: file, CreatedAt: r.clock().Now()}
	switch it.Owner {
	case models.ImageOfNote:
		img.NoteID = &id
	case models.ImageOfActivity:
		img.ActivityID = &id
	case models.ImageOfContact:
		img.ContactID = &id
	}
	return img
}

// checkOwned answers 404 before an upload is read, whatever its body.
func (it imageItem) checkOwned(r request, id uint) error {
	var count int64
	if err := it.owned(r.db, r.userID, id).Count(&count).Error; err != nil {
		return apperrors.ErrDatabase("find").WithError(err)
	}
	if count == 0 {
		return apperrors.ErrNotFound(it.Name)
	}
	return nil
}

func imageRequest(ctx context.Context) (request, error) {
	r, err := requestOf(ctx)
	if err != nil {
		return r, err
	}
	// Uploads are off in demo mode, so a removed image could not be put back.
	if r.cfg().DemoMode {
		return r, apperrors.ErrForbidden("Image changes are disabled in demo mode")
	}
	return r, nil
}

func (it imageItem) add(ctx context.Context, id uint) (*out[ImageAdded], error) {
	r, err := imageRequest(ctx)
	if err != nil {
		return nil, err
	}
	if err := it.checkOwned(r, id); err != nil {
		return nil, err
	}
	file, err := storeUploadedImage(r)
	if err != nil {
		return nil, err
	}
	var added ImageAdded
	if err := it.change(r, id, file, func(tx *gorm.DB, images []models.Image) ([]string, error) {
		if len(images) >= it.Max {
			return nil, apperrors.ErrValidation(fmt.Sprintf("There can be at most %d images", it.Max))
		}
		position := 0
		for _, img := range images {
			added.ImageIDs = append(added.ImageIDs, img.ID)
			position = img.Position + 1
		}
		img := it.newImage(r, id, position, file)
		if err := tx.Create(&img).Error; err != nil {
			return nil, err
		}
		added.ID, added.ImageIDs = img.ID, append(added.ImageIDs, img.ID)
		return nil, nil
	}); err != nil {
		return nil, err
	}
	return respond(added), nil
}

func (it imageItem) order(ctx context.Context, id uint, ids []uint) (*out[ImageOrder], error) {
	r, err := imageRequest(ctx)
	if err != nil {
		return nil, err
	}
	if err := it.change(r, id, "", func(tx *gorm.DB, images []models.Image) ([]string, error) {
		have := mapSlice(images, func(img models.Image) uint { return img.ID })
		if !slices.Equal(slices.Sorted(slices.Values(have)), slices.Sorted(slices.Values(ids))) {
			return nil, apperrors.ErrConflict("The images were changed by another request. Reload and try again")
		}
		for position, imageID := range ids {
			if err := tx.Model(&models.Image{}).Where("user_id = ? AND id = ?", r.userID, imageID).Update("position", position).Error; err != nil {
				return nil, err
			}
		}
		return nil, nil
	}); err != nil {
		return nil, err
	}
	return respond(ImageOrder{ImageIDs: mapSlice(ids, same)}), nil
}

// getFirst serves the first image of the item.
func (it imageItem) getFirst(ctx context.Context, id uint) (*huma.StreamResponse, error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	var files []string
	if err := it.owned(r.db, r.userID, id).Pluck("image", &files).Error; err != nil {
		return nil, apperrors.ErrDatabase("find").WithError(err)
	}
	if len(files) == 0 {
		return nil, apperrors.ErrNotFound(it.Name)
	}
	return serveImage(r, files[0], "")
}

// replaceFirst sets the first image, for a client that knows one image only.
func (it imageItem) replaceFirst(ctx context.Context, id uint) (*out[ItemImage], error) {
	r, err := imageRequest(ctx)
	if err != nil {
		return nil, err
	}
	if err := it.checkOwned(r, id); err != nil {
		return nil, err
	}
	file, err := storeUploadedImage(r)
	if err != nil {
		return nil, err
	}
	if err := it.change(r, id, file, func(tx *gorm.DB, images []models.Image) (unused []string, err error) {
		position := 0
		if len(images) > 0 {
			position = images[0].Position
			if unused, err = models.DeleteImages(tx, r.userID, "id = ?", images[0].ID); err != nil {
				return nil, err
			}
			// The new row has a higher id, so it would come after one at the same position.
			if len(images) > 1 && images[1].Position == position {
				position--
			}
		}
		img := it.newImage(r, id, position, file)
		return unused, tx.Create(&img).Error
	}); err != nil {
		return nil, err
	}
	return respond(ItemImage{Image: file}), nil
}

func (it imageItem) removeFirst(ctx context.Context, id uint) (*out[ItemImage], error) {
	r, err := imageRequest(ctx)
	if err != nil {
		return nil, err
	}
	next := ""
	if err := it.change(r, id, "", func(tx *gorm.DB, images []models.Image) ([]string, error) {
		if len(images) == 0 {
			return nil, apperrors.ErrNotFound("Image")
		}
		if len(images) > 1 {
			next = images[1].File
		}
		return models.DeleteImages(tx, r.userID, "id = ?", images[0].ID)
	}); err != nil {
		return nil, err
	}
	return respond(ItemImage{Image: next}), nil
}

// ownedImage loads an image of the caller's and the kind of item it belongs to. An
// image of an item in the trash is as gone as the item.
func ownedImage(r request, id uint) (models.Image, imageItem, uint, error) {
	var img models.Image
	err := r.db.Where("user_id = ?", r.userID).First(&img, "id = ?", id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return img, imageItem{}, 0, apperrors.ErrNotFound("Image")
		}
		return img, imageItem{}, 0, apperrors.ErrDatabase("find").WithError(err)
	}
	owners := map[models.ImageOwner]*uint{
		models.ImageOfNote: img.NoteID, models.ImageOfActivity: img.ActivityID, models.ImageOfContact: img.ContactID,
	}
	for _, it := range imageItems {
		if ownerID := owners[it.Owner]; ownerID != nil {
			if err := it.checkOwned(r, *ownerID); err != nil {
				return img, it, 0, apperrors.ErrNotFound("Image")
			}
			return img, it, *ownerID, nil
		}
	}
	return img, imageItem{}, 0, apperrors.ErrNotFound("Image")
}

type getImageInput struct {
	ID        uint `path:"id" minimum:"1"`
	Thumbnail bool `query:"thumbnail" doc:"true for a copy of at most 480 pixels on its longer side"`
}

func getImage(ctx context.Context, in *getImageInput) (*huma.StreamResponse, error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	img, _, _, err := ownedImage(r, in.ID)
	if err != nil {
		return nil, err
	}
	file, cacheControl := img.File, "private, max-age=31536000, immutable"
	if in.Thumbnail {
		if file, err = ensureThumbnail(r.cfg().ProfilePhotoDir, img.File); err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				logger.FromContext(r.c).Warn().Err(err).Uint("image_id", img.ID).Msg("Failed to make a thumbnail")
			}
			// The picture itself does as well, only slower. Not for good: the next try may work.
			file, cacheControl = img.File, "private, no-cache"
		}
	}
	return serveImage(r, file, cacheControl)
}

func deleteImage(ctx context.Context, in *idInput) (*out[MessageBody], error) {
	r, err := imageRequest(ctx)
	if err != nil {
		return nil, err
	}
	img, it, ownerID, err := ownedImage(r, in.ID)
	if err != nil {
		return nil, err
	}
	if err := it.change(r, ownerID, "", func(tx *gorm.DB, _ []models.Image) ([]string, error) {
		files, err := models.DeleteImages(tx, r.userID, "id = ?", img.ID)
		if err == nil && files == nil {
			return nil, apperrors.ErrNotFound("Image")
		}
		if err != nil || it.Owner != models.ImageOfContact {
			return files, err
		}
		avatar, err := clearAvatarOf(tx, img)
		return append(files, avatar...), err
	}); err != nil {
		return nil, err
	}
	return respond(MessageBody{Message: "Image deleted"}), nil
}

// plainFileName tells whether name is a file directly in the photo directory.
func plainFileName(name string) bool {
	return name != "" && !strings.Contains(name, "..") && !strings.ContainsAny(name, `/\`)
}

// serveImage serves a file of the photo directory. It is written by Gin, so that ranges
// and If-Modified-Since work as for any file.
func serveImage(r request, file, cacheControl string) (*huma.StreamResponse, error) {
	if !plainFileName(file) {
		return nil, apperrors.ErrNotFound("Image")
	}
	filePath := filepath.Join(r.cfg().ProfilePhotoDir, file)
	if _, err := os.Stat(filePath); err != nil {
		return nil, apperrors.ErrNotFound("Image")
	}
	return &huma.StreamResponse{Body: func(huma.Context) {
		if cacheControl != "" {
			r.c.Header("Cache-Control", cacheControl)
		}
		r.c.File(filePath)
	}}, nil
}

// storeUploadedImage reads the multipart field "image" and stores the picture with its
// thumbnail. It returns the file name.
func storeUploadedImage(r request) (string, error) {
	const maxFileSize = 10 * 1024 * 1024
	upload, err := r.c.FormFile("image")
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) || (err == nil && upload.Size > maxFileSize) {
		return "", apperrors.ErrValidation("File too large. Maximum size is 10MB")
	}
	if err != nil {
		return "", apperrors.ErrMissingField("image")
	}

	defer httputil.AcquireImageDecode()()
	img, err := decodeUploadedImage(upload)
	if err != nil {
		if errors.Is(err, errInvalidPhoto) {
			return "", apperrors.ErrValidation("Unsupported or damaged image. Use a JPEG, PNG or HEIC file")
		}
		return "", apperrors.ErrInternal("Failed to process image").WithError(err)
	}

	dir := r.cfg().ProfilePhotoDir
	if err := os.MkdirAll(dir, os.ModePerm); err != nil {
		return "", apperrors.ErrInternal("Failed to create upload directory").WithError(err)
	}
	// Thumbnail keeps the aspect ratio and never upscales.
	img = resize.Thumbnail(maxItemImageSize, maxItemImageSize, img, resize.Lanczos3)
	file := uuid.New().String() + "_image.jpg"
	err = saveImage(filepath.Join(dir, file), img)
	if err == nil {
		err = saveThumbnail(dir, file, img)
	}
	if err != nil {
		// A failed encode can leave a partial file that no row refers to.
		carddav.RemoveContactPhotoFile(dir, file, models.ImageThumbnailFile(file))
		return "", apperrors.ErrInternal("Failed to save image").WithError(err)
	}
	return file, nil
}

// saveThumbnail writes the thumbnail under a name of its own first: another request may
// be serving, or making, the same one.
func saveThumbnail(dir, file string, img image.Image) error {
	temp := filepath.Join(dir, uuid.New().String()+".tmp")
	if err := saveImage(temp, resize.Thumbnail(imageThumbnailSize, imageThumbnailSize, img, resize.Bilinear)); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return os.Rename(temp, filepath.Join(dir, models.ImageThumbnailFile(file)))
}

// ensureThumbnail returns the name of an image's thumbnail. It makes one for an image
// stored by a version that made none.
func ensureThumbnail(dir, file string) (string, error) {
	if !plainFileName(file) {
		return "", fs.ErrNotExist
	}
	thumbnail := models.ImageThumbnailFile(file)
	path := filepath.Join(dir, thumbnail)
	if _, err := os.Stat(path); err == nil {
		return thumbnail, nil
	}
	defer httputil.AcquireImageDecode()()
	// Made while this request waited for its turn.
	if _, err := os.Stat(path); err == nil {
		return thumbnail, nil
	}
	src, err := os.Open(filepath.Join(dir, file)) //nolint:gosec // plain name, directory from config
	if err != nil {
		return "", err
	}
	defer src.Close()
	img, _, err := image.Decode(src)
	if err != nil {
		return "", err
	}
	return thumbnail, saveThumbnail(dir, file, img)
}
