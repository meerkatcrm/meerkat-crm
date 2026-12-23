package controllers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"meerkat/api"
	"meerkat/carddav"
	apperrors "meerkat/errors"
	"meerkat/immich"
	"meerkat/logger"
	"meerkat/models"
	"meerkat/services"

	"github.com/danielgtaylor/huma/v2"
	"gorm.io/gorm"
)

// RegisterImmichOperations adds the operations on the caller's connection to an
// Immich server, on the Immich person a contact is linked to and on the photos, to
// a, the authenticated API.
func RegisterImmichOperations(a huma.API) {
	tags := []string{"immich"}
	api.Register(a, huma.Operation{
		OperationID: "get-immich-connection", Method: http.MethodGet, Path: "/immich/connection",
		Summary: "Get the Immich connection", Tags: tags,
		Description: "While a sync runs, poll this: sync_running, then last_sync_error and last_sync_stats.",
	}, getImmichConnection)
	api.Register(a, huma.Operation{
		OperationID: "save-immich-connection", Method: http.MethodPut, Path: "/immich/connection",
		Summary: "Set up or change the Immich connection", Tags: tags,
		Description: "The server is asked for a person first, so a wrong address or key is refused. " +
			"The key needs the person.read permission, person.update to write birthdays, and asset.read and asset.view for the photos. Refused in demo mode, and with 409 while a sync runs.",
	}, saveImmichConnection)
	api.Register(a, huma.Operation{
		OperationID: "delete-immich-connection", Method: http.MethodDelete, Path: "/immich/connection",
		Summary: "Remove the Immich connection", Tags: tags,
		Description: "Contacts keep their photos and birthdays and lose their link to an Immich person. Answers 409 while a sync runs.",
	}, deleteImmichConnection)
	api.Register(a, huma.Operation{
		OperationID: "sync-immich", Method: http.MethodPost, Path: "/immich/sync", DefaultStatus: http.StatusAccepted,
		Summary: "Start a sync with Immich", Tags: tags,
		Description: "Links each contact to the Immich person of the same name, when the name is unique on both sides. " +
			"A linked contact without a photo or birthday gets the person's; with push_birthdays, a person without a " +
			"birthday gets the contact's. The server also runs this by itself, every IMMICH_SYNC_INTERVAL_HOURS. " +
			"Answers at once; the sync runs in the background. Answers 409 while one is running. Refused in demo mode.",
	}, syncImmich)
	api.Register(a, huma.Operation{
		OperationID: "list-immich-people", Method: http.MethodGet, Path: "/immich/people",
		Summary: "List the named people on the Immich server", Tags: tags,
	}, listImmichPeople)
	api.Register(a, huma.Operation{
		OperationID: "get-immich-person-thumbnail", Method: http.MethodGet, Path: "/immich/thumbnail",
		Summary: "Download the face picture of an Immich person", Tags: tags,
		Responses: map[string]*huma.Response{"200": {
			Description: "The picture, a JPEG file",
			Content:     map[string]*huma.MediaType{"image/jpeg": {Schema: &huma.Schema{Type: "string", Format: "binary"}}},
		}},
	}, getImmichPersonThumbnail)
	api.Register(a, huma.Operation{
		OperationID: "link-contact-immich-person", Method: http.MethodPut, Path: "/contacts/{id}/immich-person",
		Summary: "Link a contact to an Immich person", Tags: tags,
		Description: "The contact gets the person's photo and birthday as in a sync. With push_birthdays, a person without a birthday gets the contact's. " +
			"Answers 409 when another contact is linked to the person. Refused in demo mode.",
	}, linkContactImmichPerson)
	api.Register(a, huma.Operation{
		OperationID: "unlink-contact-immich-person", Method: http.MethodDelete, Path: "/contacts/{id}/immich-person",
		Summary: "Remove a contact's link to an Immich person", Tags: tags,
		Description: "The contact keeps its photo and birthday.",
	}, unlinkContactImmichPerson)
	registerImmichPhotoOperations(a, tags)
}

// ImmichConnectionBody is the request body that sets up or changes the Immich connection.
type ImmichConnectionBody struct {
	api.AcceptUnknownFields
	BaseURL       string `json:"base_url" validate:"required,url,max=2048" maxLength:"2048" doc:"The server, an http or https address"`
	APIKey        string `json:"api_key,omitempty" validate:"omitempty,max=500" maxLength:"500" doc:"Empty keeps the stored key, but only for the server it was stored for"`
	PushBirthdays bool   `json:"push_birthdays,omitempty" doc:"Let a sync write birthdays to Immich people that have none"`
}

func (b *ImmichConnectionBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, b)
}

// ImmichConnection is the caller's connection to an Immich server, without its API key.
type ImmichConnection struct {
	Connected     bool             `json:"connected" doc:"False when none is set up; the other fields are empty then"`
	BaseURL       string           `json:"base_url"`
	WebURL        string           `json:"web_url" doc:"Where a browser reaches the server: a person's page is at /people/{id}"`
	PushBirthdays bool             `json:"push_birthdays"`
	SyncRunning   bool             `json:"sync_running" doc:"A sync is running now"`
	LastSyncedAt  *time.Time       `json:"last_synced_at" nullable:"true"`
	LastSyncError string           `json:"last_sync_error" doc:"Why the last sync failed, empty when it did not"`
	LastSyncStats *ImmichSyncStats `json:"last_sync_stats" doc:"Counts of the last finished sync, null before the first"`
}

// ImmichSyncStats counts what a sync did. The first field makes it nullable in the
// spec, which huma does not take from a tag on a field of a struct type.
type ImmichSyncStats struct {
	_ struct{} `nullable:"true"`
	services.ImmichSyncStats
}

func toImmichConnection(conn models.ImmichConnection) ImmichConnection {
	var stats *ImmichSyncStats
	if conn.LastSyncStats != "" && json.Unmarshal([]byte(conn.LastSyncStats), &stats) != nil {
		stats = nil
	}
	return ImmichConnection{
		Connected: true, BaseURL: conn.BaseURL, WebURL: conn.WebURL, PushBirthdays: conn.PushBirthdays,
		SyncRunning: services.IsImmichSyncRunning(conn.UserID), LastSyncedAt: conn.LastSyncedAt,
		LastSyncError: conn.LastSyncError, LastSyncStats: stats,
	}
}

// ImmichPerson is a named person on the Immich server.
type ImmichPerson struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	BirthDate string `json:"birth_date" doc:"YYYY-MM-DD, empty when Immich has none"`
	ContactID uint   `json:"contact_id" doc:"The contact linked to the person, 0 when there is none"`
}

// ImmichPeople is the named people on the Immich server.
type ImmichPeople struct {
	People []ImmichPerson `json:"people" nullable:"false"`
}

// ImmichPersonLinkBody is the request body that links a contact to an Immich person.
type ImmichPersonLinkBody struct {
	api.AcceptUnknownFields
	PersonID string `json:"person_id" validate:"required,uuid" doc:"The person's id on the Immich server"`
	UsePhoto bool   `json:"use_photo,omitempty" doc:"Replace the contact's photo with the person's. Left out, only a contact without a photo gets it"`
}

func (b *ImmichPersonLinkBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, b)
}

// immichConnectionOf loads the user's connection; found is false when there is none.
func immichConnectionOf(r request) (conn models.ImmichConnection, found bool, err error) {
	// Find, not First: most users have none, and First would log each miss as an error.
	result := r.db.Where("user_id = ?", r.userID).Limit(1).Find(&conn)
	if result.Error != nil {
		return conn, false, apperrors.ErrDatabase("query").WithError(result.Error)
	}
	return conn, result.RowsAffected == 1, nil
}

// immichContext bounds what one request asks Immich to below the server's write
// timeout: past that the client has given up, while the handler would go on and write.
func immichContext(r request) (context.Context, context.CancelFunc) {
	limit := time.Duration(r.cfg().WriteTimeout)*time.Second - 3*time.Second
	return context.WithTimeout(r.c.Request.Context(), max(limit, 2*time.Second))
}

// immichSyncOf returns the sync of the user's connection, or the error to answer
// with: 404 without a connection, 403 in demo mode, which reaches no other server.
func immichSyncOf(r request) (*services.ImmichSync, models.ImmichConnection, error) {
	if r.cfg().DemoMode {
		return nil, models.ImmichConnection{}, errImmichDemoMode()
	}
	conn, found, err := immichConnectionOf(r)
	if err != nil {
		return nil, conn, err
	}
	if !found {
		return nil, conn, apperrors.ErrNotFound("Immich connection")
	}
	sync, err := services.NewImmichSync(r.db, r.cfg(), conn)
	if errors.Is(err, services.ErrImmichKeyMissing) {
		return nil, conn, apperrors.ErrConflict(services.ImmichErrorMessage(err))
	}
	if err != nil {
		return nil, conn, apperrors.ErrInternal("failed to read the stored API key").WithError(err)
	}
	return sync, conn, nil
}

// immichError logs a failed call to Immich and returns the error to answer with.
func immichError(r request, err error) error {
	logger.FromContext(r.c).Warn().Err(err).Msg("Immich request failed")
	return apperrors.ErrExternal("Immich", services.ImmichErrorMessage(err))
}

func getImmichConnection(ctx context.Context, _ *struct{}) (*out[ImmichConnection], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	conn, found, err := immichConnectionOf(r)
	if err != nil {
		return nil, err
	}
	if !found {
		return respond(ImmichConnection{}), nil
	}
	return respond(toImmichConnection(conn)), nil
}

func saveImmichConnection(ctx context.Context, in *struct{ Body ImmichConnectionBody }) (*out[ImmichConnection], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	cfg := r.cfg()
	if cfg.DemoMode {
		return nil, errImmichDemoMode()
	}
	// Held until the connection is stored: the checks below take a while, and a sync
	// started meanwhile would run on the connection as it was.
	release, ok := services.HoldImmichSync(r.userID)
	if !ok {
		return nil, errImmichSyncRunning()
	}
	defer release()
	immichCtx, cancel := immichContext(r)
	defer cancel()
	baseURL, err := immich.NormalizeURL(in.Body.BaseURL)
	if err != nil {
		return nil, apperrors.ErrInvalidInput("base_url", "must be an http or https URL")
	}
	conn, found, err := immichConnectionOf(r)
	if err != nil {
		return nil, err
	}

	// The stored key belongs to the server it was entered for and must not follow
	// the connection to another one.
	keys := services.CredentialKeysOf(cfg)
	apiKey := in.Body.APIKey
	if apiKey == "" && found {
		if stored, urlErr := immich.NormalizeURL(conn.BaseURL); urlErr == nil && services.SameCredentialOrigin(stored, baseURL) {
			// A stored key that is gone or cannot be read is told as that, not as a
			// key the request forgot.
			if apiKey, err = services.DecryptCredential(keys, conn.APIKeyEncrypted); err != nil || apiKey == "" {
				return nil, apperrors.ErrConflict(services.ImmichErrorMessage(services.ErrImmichKeyMissing))
			}
		}
	}
	if apiKey == "" {
		return nil, apperrors.ErrInvalidInput("api_key", "is required")
	}

	client, err := immich.NewClient(baseURL.String(), apiKey, cfg.ImmichBlockPrivateURLs)
	if err != nil {
		return nil, apperrors.ErrInvalidInput("base_url", "must be an http or https URL")
	}
	// The same server with the stored key was checked when it was stored: a changed
	// setting alone must not fail while Immich is down.
	sameAsStored := found && in.Body.APIKey == "" && conn.BaseURL == baseURL.String()
	if !sameAsStored {
		if err := client.Check(immichCtx); err != nil {
			return nil, immichError(r, err)
		}
		conn.WebURL = client.WebURL(immichCtx)
	}

	if conn.APIKeyEncrypted, err = services.EncryptCredential(keys, apiKey); err != nil {
		return nil, apperrors.ErrInternal("failed to store the API key").WithError(err)
	}
	serverChanged := found && conn.BaseURL != baseURL.String()
	conn.UserID = r.userID
	conn.BaseURL = baseURL.String()
	conn.PushBirthdays = in.Body.PushBirthdays
	err = r.db.Transaction(func(tx *gorm.DB) error {
		// Person ids mean nothing on another server.
		if serverChanged {
			conn.LastSyncedAt, conn.LastSyncError, conn.LastSyncStats = nil, "", ""
			if err := unlinkImmichPeople(tx, r.userID); err != nil {
				return err
			}
		}
		return tx.Save(&conn).Error
	})
	if err != nil {
		return nil, apperrors.ErrDatabase("save").WithError(err)
	}
	return respond(toImmichConnection(conn)), nil
}

// errImmichDemoMode answers what demo mode refuses: everything that reaches the
// Immich server or writes photos to disk. Removing the connection stays allowed.
func errImmichDemoMode() error {
	return apperrors.ErrForbidden("Immich is disabled in demo mode")
}

// errImmichSyncRunning answers a change to the connection during a sync, which would
// go on linking contacts to people of the connection as it was.
func errImmichSyncRunning() error {
	return apperrors.ErrConflict("a sync with Immich is running - try again when it is done")
}

// unlinkImmichPeople removes the link to an Immich person from all contacts of a
// user, also those in the trash.
func unlinkImmichPeople(tx *gorm.DB, userID uint) error {
	return tx.Unscoped().Model(&models.Contact{}).Where("user_id = ? AND (immich_person_id != '' OR immich_unlinked)", userID).
		UpdateColumns(map[string]any{"immich_person_id": "", "immich_unlinked": false}).Error
}

func deleteImmichConnection(ctx context.Context, _ *struct{}) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	release, ok := services.HoldImmichSync(r.userID)
	if !ok {
		return nil, errImmichSyncRunning()
	}
	defer release()
	err = r.db.Transaction(func(tx *gorm.DB) error {
		if err := unlinkImmichPeople(tx, r.userID); err != nil {
			return err
		}
		return tx.Where("user_id = ?", r.userID).Delete(&models.ImmichConnection{}).Error
	})
	if err != nil {
		return nil, apperrors.ErrDatabase("delete").WithError(err)
	}
	return respond(MessageBody{Message: "Immich connection deleted"}), nil
}

// syncImmich starts a sync and returns at once: fetching the pictures of many
// people takes longer than a request should be held open.
func syncImmich(ctx context.Context, _ *struct{}) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	if r.cfg().DemoMode {
		return nil, errImmichDemoMode()
	}
	conn, found, err := immichConnectionOf(r)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, apperrors.ErrNotFound("Immich connection")
	}
	if !services.StartImmichSync(r.db, r.cfg(), conn, r.clock()) {
		return nil, apperrors.ErrConflict("Immich is busy with a sync or a change to the connection - try again shortly")
	}
	return respond(MessageBody{Message: "Immich sync started"}), nil
}

func listImmichPeople(ctx context.Context, _ *struct{}) (*out[ImmichPeople], error) {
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
	people, err := sync.Client.People(immichCtx)
	if err != nil {
		return nil, immichError(r, err)
	}
	var linked []models.Contact
	if err := r.db.Select("id", "immich_person_id").Where("user_id = ? AND immich_person_id != ''", r.userID).
		Find(&linked).Error; err != nil {
		return nil, apperrors.ErrDatabase("query").WithError(err)
	}
	contactOf := map[string]uint{}
	for _, c := range linked {
		contactOf[c.ImmichPersonID] = c.ID
	}
	result := []ImmichPerson{}
	for _, p := range people {
		if p.Name != "" {
			result = append(result, ImmichPerson{ID: p.ID, Name: p.Name, BirthDate: p.BirthDate, ContactID: contactOf[p.ID]})
		}
	}
	return respond(ImmichPeople{People: result}), nil
}

// A query parameter: path parameters under /api/v1 are numeric row ids.
type immichPersonInput struct {
	PersonID string `query:"person_id" required:"true" format:"uuid"`
}

// getImmichPersonThumbnail serves the picture re-encoded as JPEG, so that no byte
// of the Immich server's answer is passed on to the browser.
func getImmichPersonThumbnail(ctx context.Context, in *immichPersonInput) (*huma.StreamResponse, error) {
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
	data, _, err := sync.Client.Thumbnail(immichCtx, in.PersonID)
	if errors.Is(err, immich.ErrNotFound) {
		return nil, apperrors.ErrNotFound("Thumbnail")
	}
	if err != nil {
		return nil, immichError(r, err)
	}
	picture, err := carddav.ReencodePhoto(data, "")
	if err != nil {
		return nil, apperrors.ErrExternal("Immich", "the picture could not be read")
	}
	return &huma.StreamResponse{Body: func(huma.Context) {
		// Short: the address carries no version, and the picture can change in Immich.
		r.c.Header("Cache-Control", "private, max-age=300")
		r.c.Data(http.StatusOK, "image/jpeg", picture)
	}}, nil
}

type immichPersonLinkInput struct {
	ID   uint `path:"id" minimum:"1"`
	Body ImmichPersonLinkBody
}

func linkContactImmichPerson(ctx context.Context, in *immichPersonLinkInput) (*out[Contact], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	contact, appErr := loadOwned[models.Contact](r.db, r.userID, in.ID, "Contact")
	if appErr != nil {
		return nil, appErr
	}
	sync, conn, err := immichSyncOf(r)
	if err != nil {
		return nil, err
	}
	immichCtx, cancel := immichContext(r)
	defer cancel()
	person, err := sync.Client.Person(immichCtx, in.Body.PersonID)
	if errors.Is(err, immich.ErrNotFound) {
		return nil, apperrors.ErrNotFound("Immich person")
	}
	if err != nil {
		return nil, immichError(r, err)
	}
	var taken int64
	if err := r.db.Model(&models.Contact{}).Where("user_id = ? AND immich_person_id = ? AND id != ?", r.userID, person.ID, contact.ID).
		Count(&taken).Error; err != nil {
		return nil, apperrors.ErrDatabase("query").WithError(err)
	}
	if taken > 0 {
		return nil, apperrors.ErrConflict("the Immich person is linked to another contact")
	}
	// Checked again in the write itself: a sync may have linked the person, or this
	// contact, meanwhile.
	before := contact.ImmichPersonID
	result := r.db.Model(&contact).
		Where("immich_person_id = ? AND NOT EXISTS (SELECT 1 FROM contacts o WHERE o.user_id = ? AND o.immich_person_id = ? AND o.id <> ? AND o.deleted_at IS NULL)",
			before, r.userID, person.ID, contact.ID).
		// The connection was read before Immich was asked: no link is left behind for
		// one removed, or pointed at another server, meanwhile.
		Where("EXISTS (SELECT 1 FROM immich_connections n WHERE n.id = ? AND n.base_url = ?)", conn.ID, conn.BaseURL).
		UpdateColumns(map[string]any{"immich_person_id": person.ID, "immich_unlinked": false})
	if result.Error != nil {
		return nil, apperrors.ErrDatabase("update").WithError(result.Error)
	}
	if result.RowsAffected == 0 {
		return nil, apperrors.ErrConflict("the contact, the Immich person or the connection changed meanwhile - try again")
	}
	// The link first, so nothing is taken from a person the contact did not get. Apply
	// asks Immich before it writes: when Immich fails, the link is put back and the
	// contact is as it was. Only a database or disk error after that leaves a photo
	// already written.
	if err := sync.Apply(immichCtx, &contact, person, in.Body.UsePhoto); err != nil {
		if undo := r.db.Model(&contact).Where("immich_person_id = ?", person.ID).UpdateColumn("immich_person_id", before).Error; undo != nil {
			logger.FromContext(r.c).Error().Err(undo).Msg("Putting back a contact's Immich link failed")
		}
		if errors.Is(err, services.ErrImmichNoPicture) {
			return nil, apperrors.ErrNotFound("Immich picture")
		}
		return nil, immichError(r, err)
	}
	// Read again: Apply wrote the photo and the birthday by column.
	contact, appErr = loadOwned[models.Contact](r.db, r.userID, in.ID, "Contact")
	if appErr != nil {
		return nil, appErr
	}
	return respond(toContact(contact)), nil
}

func unlinkContactImmichPerson(ctx context.Context, in *idInput) (*out[Contact], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	contact, appErr := loadOwned[models.Contact](r.db, r.userID, in.ID, "Contact")
	if appErr != nil {
		return nil, appErr
	}
	// Remembered, so the next sync does not link the contact by name again.
	if err := r.db.Model(&contact).UpdateColumns(map[string]any{"immich_person_id": "", "immich_unlinked": true}).Error; err != nil {
		return nil, apperrors.ErrDatabase("update").WithError(err)
	}
	contact.ImmichPersonID = ""
	return respond(toContact(contact)), nil
}
