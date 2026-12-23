package controllers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"meerkat/api"
	"meerkat/carddav"
	apperrors "meerkat/errors"
	"meerkat/immich"
	"meerkat/models"

	"github.com/danielgtaylor/huma/v2"
)

// The photos on the Immich server, to pick the image of a note or an activity from.
// The picked photo is fetched by the browser and uploaded like a file from disk, so
// nothing here writes.

// immichPhotoPageSize is how many photos one request asks Immich for.
const immichPhotoPageSize = 100

func registerImmichPhotoOperations(a huma.API, tags []string) {
	api.Register(a, huma.Operation{
		OperationID: "list-immich-photos", Method: http.MethodGet, Path: "/immich/photos",
		Summary: "List photos on the Immich server", Tags: tags,
		Description: "Newest first, narrowed to the days they were taken on, to the Immich person a contact is linked to, " +
			"or both. The key needs the asset.read permission. Refused in demo mode.",
	}, listImmichPhotos)
	api.Register(a, huma.Operation{
		OperationID: "get-immich-photo", Method: http.MethodGet, Path: "/immich/photo",
		Summary: "Download a photo from the Immich server, scaled down", Tags: tags,
		Description: "The key needs the asset.view permission. Refused in demo mode.",
		Responses: map[string]*huma.Response{"200": {
			Description: "The photo, a JPEG file",
			Content:     map[string]*huma.MediaType{"image/jpeg": {Schema: &huma.Schema{Type: "string", Format: "binary"}}},
		}},
	}, getImmichPhoto)
}

// ImmichPhoto is a photo on the Immich server.
type ImmichPhoto struct {
	ID       string `json:"id"`
	FileName string `json:"file_name"`
	TakenOn  string `json:"taken_on" doc:"The day it was taken where it was taken, YYYY-MM-DD; empty when Immich has no time for it"`
}

// ImmichPhotos is one page of photos on the Immich server.
type ImmichPhotos struct {
	Photos   []ImmichPhoto `json:"photos" nullable:"false"`
	NextPage int           `json:"next_page" doc:"The page to ask for next, 0 when this is the last"`
	Unlinked bool          `json:"unlinked" doc:"The contact asked for is linked to no Immich person: there are no photos to list"`
}

type immichPhotosInput struct {
	From      string `query:"from" format:"date" doc:"First day the photos were taken on"`
	To        string `query:"to" format:"date" doc:"Last day, only with from; left out, the first day alone"`
	ContactID uint   `query:"contact_id" doc:"Only photos the Immich person this contact is linked to is in"`
	Page      int    `query:"page" minimum:"1" default:"1"`
}

func listImmichPhotos(ctx context.Context, in *immichPhotosInput) (*out[ImmichPhotos], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	sync, _, err := immichSyncOf(r)
	if err != nil {
		return nil, err
	}
	query := immich.AssetQuery{Page: in.Page, Size: immichPhotoPageSize}
	if in.ContactID != 0 {
		contact, appErr := loadOwned[models.Contact](r.db, r.userID, in.ContactID, "Contact")
		if appErr != nil {
			return nil, appErr
		}
		if contact.ImmichPersonID == "" {
			return respond(ImmichPhotos{Photos: []ImmichPhoto{}, Unlinked: true}), nil
		}
		query.PersonID = contact.ImmichPersonID
	}
	from, to := in.From, in.To
	if to == "" {
		to = from
	}
	if from == "" && to != "" {
		return nil, apperrors.ErrInvalidInput("from", "is required with to")
	}
	if from != "" {
		first, errFrom := time.Parse(time.DateOnly, from)
		last, errTo := time.Parse(time.DateOnly, to)
		// huma has refused a value that is not a date.
		if errFrom != nil || errTo != nil || last.Before(first) {
			return nil, apperrors.ErrInvalidInput("to", "must be a day on or after from")
		}
		// Immich compares with the UTC time of a photo, and a day begins up to 14
		// hours before UTC's and ends up to 12 after it. The photos of the days next
		// to the ones asked for that this lets in are dropped below.
		query.TakenAfter = first.Add(-14 * time.Hour)
		query.TakenBefore = last.Add(36 * time.Hour)
	}

	immichCtx, cancel := immichContext(r)
	defer cancel()
	result := ImmichPhotos{Photos: []ImmichPhoto{}}
	// A page may hold only photos of the days next to the ones asked for: go on, a
	// few pages at most, so an empty page is not taken for the end.
	for range 5 {
		assets, more, err := sync.Client.Assets(immichCtx, query)
		if err != nil {
			return nil, immichPhotoError(r, err)
		}
		for _, asset := range assets {
			// A photo Immich has no time for is in no day, and still one to choose.
			day := ""
			if !asset.TakenAt.IsZero() {
				day = asset.TakenAt.Format(time.DateOnly)
			}
			if immich.ValidID(asset.ID) && (from == "" || (day >= from && day <= to)) {
				result.Photos = append(result.Photos, ImmichPhoto{ID: asset.ID, FileName: asset.FileName, TakenOn: day})
			}
		}
		result.NextPage = 0
		if more {
			result.NextPage = query.Page + 1
		}
		if !more || len(result.Photos) > 0 {
			break
		}
		query.Page++
	}
	return respond(result), nil
}

// immichPhotoError is immichError for the photos: a key that works for the people
// and is refused here lacks a permission. Immich answers a key it no longer knows
// the same way, so the message names the permissions as what the key needs.
func immichPhotoError(r request, err error) error {
	if errors.Is(err, immich.ErrUnauthorized) {
		return apperrors.ErrExternal("Immich", "the API key was refused for the photos - check that it is valid and has the asset.read and asset.view permissions")
	}
	return immichError(r, err)
}

type immichPhotoInput struct {
	AssetID string `query:"asset_id" required:"true" format:"uuid"`
	Size    string `query:"size" enum:"thumbnail,preview" default:"thumbnail" doc:"thumbnail for a list, preview to use the photo"`
}

// getImmichPhoto serves the photo re-encoded as JPEG, as getImmichPersonThumbnail does.
func getImmichPhoto(ctx context.Context, in *immichPhotoInput) (*huma.StreamResponse, error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	sync, _, err := immichSyncOf(r)
	if err != nil {
		return nil, err
	}
	immichCtx, cancel := immichContext(r)
	defer cancel()
	data, _, err := sync.Client.AssetImage(immichCtx, in.AssetID, in.Size == "preview")
	if errors.Is(err, immich.ErrNotFound) {
		return nil, apperrors.ErrNotFound("Photo")
	}
	if err != nil {
		return nil, immichPhotoError(r, err)
	}
	picture, err := carddav.ReencodePhoto(data, "")
	if err != nil {
		return nil, apperrors.ErrExternal("Immich", "the picture could not be read")
	}
	return &huma.StreamResponse{Body: func(huma.Context) {
		r.c.Header("Cache-Control", "private, max-age=3600")
		r.c.Data(http.StatusOK, "image/jpeg", picture)
	}}, nil
}
