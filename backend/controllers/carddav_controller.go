package controllers

import (
	"context"
	"encoding/json"
	"errors"
	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/logger"
	"meerkat/models"
	"meerkat/services"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"gorm.io/gorm"
)

// RegisterCardDAVConnectionOperations adds the operations on the caller's connection
// to an external CardDAV server to a, the authenticated API.
func RegisterCardDAVConnectionOperations(a huma.API) {
	tags := []string{"carddav connection"}
	api.Register(a, huma.Operation{
		OperationID: "get-carddav-connection", Method: http.MethodGet, Path: "/carddav/connection",
		Summary: "Get the CardDAV connection", Tags: tags,
		Description: "Answers 404 when none is set up. While a sync runs, poll this: sync_running, then last_sync_status and last_sync_stats.",
	}, getCardDAVConnection)
	api.Register(a, huma.Operation{
		OperationID: "save-carddav-connection", Method: http.MethodPut, Path: "/carddav/connection",
		Summary: "Set up or replace the CardDAV connection", Tags: tags,
		Description: "Answers 201 for a new connection and 200 for a changed one. A user has one connection. " +
			"Changing the server or the address book resets the sync state; contacts pair again by their UID at the next sync.",
	}, saveCardDAVConnection)
	saved := a.OpenAPI().Paths["/carddav/connection"].Put.Responses
	saved["201"] = &huma.Response{Description: "Created", Content: saved["200"].Content}
	api.Register(a, huma.Operation{
		OperationID: "delete-carddav-connection", Method: http.MethodDelete, Path: "/carddav/connection",
		Summary: "Remove the CardDAV connection", Tags: tags,
		Description: "The contacts stay.",
	}, deleteCardDAVConnection)
	api.Register(a, huma.Operation{
		OperationID: "discover-carddav-address-books", Method: http.MethodPost, Path: "/carddav/discover",
		Summary: "List the address books on a CardDAV server", Tags: tags,
		Description: "An empty password uses the stored one, but only for the server it was stored for.",
	}, discoverCardDAVAddressBooks)
	api.Register(a, huma.Operation{
		OperationID: "sync-carddav-connection", Method: http.MethodPost, Path: "/carddav/connection/sync", DefaultStatus: http.StatusAccepted,
		Summary: "Start a contact sync", Tags: tags,
		Description: "Answers at once; the sync runs in the background. Answers 409 while one is running.",
	}, syncCardDAVConnection)
}

// CardDAVConnectionBody is the request body that sets up or replaces the CardDAV
// connection.
type CardDAVConnectionBody struct {
	api.AcceptUnknownFields
	BaseURL         string `json:"base_url" validate:"required,url,max=2048" maxLength:"2048" doc:"The server, an http or https address"`
	AddressBookPath string `json:"address_book_path" validate:"required,max=2048" maxLength:"2048" doc:"An absolute path on the server, as discovery lists it"`
	AddressBookName string `json:"address_book_name,omitempty" validate:"max=200" maxLength:"200"`
	Username        string `json:"username,omitempty" validate:"omitempty,max=200" maxLength:"200"`
	Password        string `json:"password,omitempty" validate:"omitempty,max=500" maxLength:"500" doc:"Empty on an update keeps the stored one"`
	ClearPassword   bool   `json:"clear_password,omitempty" doc:"Removes the stored password"`
	Direction       string `json:"direction,omitempty" validate:"omitempty,oneof=two_way pull push" enum:"two_way,pull,push" doc:"Left out, a new connection syncs both ways and an existing one stays as it is"`
	SyncEnabled     *bool  `json:"sync_enabled,omitempty" nullable:"true" doc:"Left out, a new connection syncs and an existing one stays as it is"`
}

func (b *CardDAVConnectionBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, b)
}

// CardDAVDiscoverBody is the request body that asks a CardDAV server for its address
// books.
type CardDAVDiscoverBody struct {
	api.AcceptUnknownFields
	BaseURL  string `json:"base_url" validate:"required,url,max=2048" maxLength:"2048" doc:"The server, an http or https address"`
	Username string `json:"username,omitempty" validate:"omitempty,max=200" maxLength:"200"`
	Password string `json:"password,omitempty" validate:"omitempty,max=500" maxLength:"500"`
}

func (b *CardDAVDiscoverBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, b)
}

// CardDAVConnection is the caller's connection to an external CardDAV server, without
// its password.
type CardDAVConnection struct {
	ID              uint              `json:"id"`
	BaseURL         string            `json:"base_url"`
	AddressBookPath string            `json:"address_book_path"`
	AddressBookName string            `json:"address_book_name"`
	Username        string            `json:"username"`
	HasPassword     bool              `json:"has_password"`
	Direction       string            `json:"direction" enum:"two_way,pull,push"`
	SyncEnabled     bool              `json:"sync_enabled"`
	SyncRunning     bool              `json:"sync_running" doc:"A sync is running now"`
	LastSyncedAt    *time.Time        `json:"last_synced_at" nullable:"true"`
	LastSyncStatus  string            `json:"last_sync_status" enum:",success,partial,error" doc:"Empty before the first sync"`
	LastSyncError   string            `json:"last_sync_error"`
	LastSyncStats   *ContactSyncStats `json:"last_sync_stats" doc:"Counts of the last finished sync, null before the first"`
	CreatedAt       time.Time         `json:"created_at"`
}

// ContactSyncStats counts what a contact sync did. The first field makes it nullable
// in the spec, which huma does not take from a tag on a field of a struct type.
type ContactSyncStats struct {
	_ struct{} `nullable:"true"`
	services.ContactSyncStats
}

func toCardDAVConnection(conn models.CardDAVConnection) CardDAVConnection {
	// A column that does not hold the stats is answered as none.
	var stats *ContactSyncStats
	if conn.LastSyncStats != "" && json.Unmarshal([]byte(conn.LastSyncStats), &stats) != nil {
		stats = nil
	}
	return CardDAVConnection{
		ID: conn.ID, BaseURL: conn.BaseURL, AddressBookPath: conn.AddressBookPath, AddressBookName: conn.AddressBookName,
		Username: conn.Username, HasPassword: conn.PasswordEncrypted != "", Direction: conn.Direction,
		SyncEnabled: conn.SyncEnabled, SyncRunning: services.IsContactSyncRunning(conn.ID),
		LastSyncedAt: conn.LastSyncedAt, LastSyncStatus: conn.LastSyncStatus, LastSyncError: conn.LastSyncError,
		LastSyncStats: stats, CreatedAt: conn.CreatedAt,
	}
}

// CardDAVAddressBooks is the address books found on a CardDAV server.
type CardDAVAddressBooks struct {
	AddressBooks []models.DiscoveredAddressBook `json:"address_books" nullable:"false"`
}

// cardDAVConnectionSaved is the saved connection: 201 for a new one, 200 for a
// changed one.
type cardDAVConnectionSaved struct {
	Status int
	Body   CardDAVConnection
}

// cardDAVConnectionOf loads the user's connection, or the 404 to answer with.
func cardDAVConnectionOf(r request) (models.CardDAVConnection, error) {
	var conn models.CardDAVConnection
	if err := r.db.Where("user_id = ?", r.userID).First(&conn).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return conn, apperrors.ErrNotFound("CardDAV connection")
		}
		return conn, apperrors.ErrDatabase("query").WithError(err)
	}
	return conn, nil
}

func getCardDAVConnection(ctx context.Context, _ *struct{}) (*out[CardDAVConnection], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	conn, err := cardDAVConnectionOf(r)
	if err != nil {
		return nil, err
	}
	return respond(toCardDAVConnection(conn)), nil
}

func saveCardDAVConnection(ctx context.Context, in *struct{ Body CardDAVConnectionBody }) (*cardDAVConnectionSaved, error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	body := in.Body

	// Store the normalized form (drops any inline credentials)
	normalized, err := services.NormalizeCardDAVURL(body.BaseURL)
	if err != nil {
		return nil, apperrors.ErrInvalidInput("base_url", "must be an http or https URL")
	}
	baseURL := normalized.String()
	if !strings.HasPrefix(body.AddressBookPath, "/") {
		return nil, apperrors.ErrInvalidInput("address_book_path", "must be an absolute path")
	}

	var conn models.CardDAVConnection
	lookupErr := r.db.Where("user_id = ?", r.userID).First(&conn).Error
	isNew := errors.Is(lookupErr, gorm.ErrRecordNotFound)
	if lookupErr != nil && !isNew {
		return nil, apperrors.ErrDatabase("query").WithError(lookupErr)
	}

	// Link state is scoped to one address book: switching servers or books
	// invalidates it, so it is wiped and rebuilt on the next sync (contacts
	// re-pair losslessly by UID).
	addressBookChanged := !isNew && (conn.BaseURL != baseURL || conn.AddressBookPath != body.AddressBookPath)

	// The stored password belongs to the origin it was entered for, so it must not
	// follow the connection to another server (discovery has the same guard).
	originChanged := false
	if !isNew {
		storedURL, urlErr := services.NormalizeCardDAVURL(conn.BaseURL)
		originChanged = urlErr != nil || !services.SameCredentialOrigin(storedURL, normalized)
	}

	conn.UserID = r.userID
	conn.BaseURL = baseURL
	conn.AddressBookPath = body.AddressBookPath
	conn.AddressBookName = body.AddressBookName
	conn.Username = body.Username
	if body.Direction != "" {
		conn.Direction = body.Direction
	} else if conn.Direction == "" {
		conn.Direction = models.CardDAVDirectionTwoWay
	}
	if body.SyncEnabled != nil {
		conn.SyncEnabled = *body.SyncEnabled
	} else if isNew {
		conn.SyncEnabled = true
	}

	if body.ClearPassword || (originChanged && body.Password == "") {
		conn.PasswordEncrypted = ""
	} else if body.Password != "" {
		passwordEncrypted, err := services.EncryptCredential(services.CredentialKeysOf(r.cfg()), body.Password)
		if err != nil {
			return nil, apperrors.ErrInternal("failed to store credentials").WithError(err)
		}
		conn.PasswordEncrypted = passwordEncrypted
	}
	if addressBookChanged {
		conn.SyncToken = ""
		conn.LastSyncedAt = nil
		conn.LastSyncStatus = ""
		conn.LastSyncError = ""
		conn.LastSyncStats = ""
	}

	if err := r.db.Transaction(func(tx *gorm.DB) error {
		if addressBookChanged {
			if err := tx.Where("connection_id = ?", conn.ID).Delete(&models.CardDAVContactLink{}).Error; err != nil {
				return err
			}
		}
		return tx.Save(&conn).Error
	}); err != nil {
		return nil, apperrors.ErrDatabase("save").WithError(err)
	}

	status := http.StatusOK
	if isNew {
		status = http.StatusCreated
	}
	return &cardDAVConnectionSaved{Status: status, Body: toCardDAVConnection(conn)}, nil
}

// deleteCardDAVConnection removes the connection and its link state. Contacts are
// kept untouched.
func deleteCardDAVConnection(ctx context.Context, _ *struct{}) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	conn, err := cardDAVConnectionOf(r)
	if err != nil {
		return nil, err
	}
	if err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("connection_id = ?", conn.ID).Delete(&models.CardDAVContactLink{}).Error; err != nil {
			return err
		}
		return tx.Delete(&conn).Error
	}); err != nil {
		return nil, apperrors.ErrDatabase("delete").WithError(err)
	}
	return respond(MessageBody{Message: "CardDAV connection deleted"}), nil
}

// discoverCardDAVAddressBooks lists the address books on a CardDAV server. With an
// empty password the stored credentials are reused so re-discovery doesn't require
// retyping them, but only when the requested URL points at the same host they were
// stored for, so they cannot be walked over to another server by a different base_url.
func discoverCardDAVAddressBooks(ctx context.Context, in *struct{ Body CardDAVDiscoverBody }) (*out[CardDAVAddressBooks], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	cfg := r.cfg()
	normalized, err := services.NormalizeCardDAVURL(in.Body.BaseURL)
	if err != nil {
		return nil, apperrors.ErrInvalidInput("base_url", "must be an http or https URL")
	}

	password := in.Body.Password
	if password == "" {
		var conn models.CardDAVConnection
		if r.db.Where("user_id = ?", r.userID).First(&conn).Error == nil {
			storedURL, urlErr := services.NormalizeCardDAVURL(conn.BaseURL)
			if urlErr == nil && services.SameCredentialOrigin(storedURL, normalized) {
				if stored, decErr := services.DecryptCredential(services.CredentialKeysOf(cfg), conn.PasswordEncrypted); decErr == nil {
					password = stored
				}
			}
		}
	}

	service := services.NewContactSyncService(cfg.CardDAVBlockPrivateURLs)
	books, err := service.Discover(r.c.Request.Context(), normalized.String(), in.Body.Username, password)
	if err != nil {
		logger.FromContext(r.c).Warn().Err(err).Msg("CardDAV discovery failed")
		return nil, contactSyncError(err)
	}
	return respond(CardDAVAddressBooks{AddressBooks: mapSlice(books, same)}), nil
}

// syncCardDAVConnection starts a sync and returns immediately. A first sync of a
// large address book runs for minutes, far longer than an HTTP request should be
// held open, so the outcome is polled from GET /carddav/connection (sync_running,
// then last_sync_status and last_sync_stats) instead of awaited.
func syncCardDAVConnection(ctx context.Context, _ *struct{}) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	conn, err := cardDAVConnectionOf(r)
	if err != nil {
		return nil, err
	}
	if !services.StartContactSync(r.db, r.cfg(), conn, r.clock()) {
		return nil, apperrors.ErrConflict("a contact sync is already running for this connection")
	}
	return respond(MessageBody{Message: "Contact sync started"}), nil
}

// contactSyncError maps the sync service's sentinel errors to API errors.
func contactSyncError(err error) *apperrors.AppError {
	switch {
	case errors.Is(err, services.ErrContactSyncInvalidURL):
		return apperrors.ErrInvalidInput("base_url", "CardDAV URL is invalid")
	// As for a calendar (calendarSyncError): what the user can put right in the connection
	// is an invalid input, a server that does not answer a bad gateway; neither is a 503.
	case errors.Is(err, services.ErrContactSyncUnauthorized):
		return apperrors.ErrInvalidInput("password", "The CardDAV server refused the sign-in. Check the username and password")
	case errors.Is(err, services.ErrContactSyncForbidden):
		return apperrors.ErrInvalidInput("username", "The CardDAV server refused the request. Check the account's permissions")
	case errors.Is(err, services.ErrContactSyncNotFound):
		return apperrors.ErrInvalidInput("base_url", "There is no address book at this URL")
	case errors.Is(err, services.ErrContactSyncPrivateAddress):
		return apperrors.ErrInvalidInput("base_url", "The URL leads to a private address, which this server does not allow")
	case errors.Is(err, services.ErrContactSyncTooLarge):
		return apperrors.ErrInvalidInput("base_url", "The server's response is too large")
	case errors.Is(err, services.ErrContactSyncTooMany):
		return apperrors.ErrInvalidInput("address_book_path", "The address book has too many contacts to sync")
	case errors.Is(err, services.ErrContactSyncMassDeletion):
		return apperrors.ErrConflict("The address book no longer lists most of the synced contacts, so nothing was changed")
	case errors.Is(err, services.ErrContactSyncNoAddressBooks):
		return apperrors.ErrInvalidInput("base_url", "No address books were found on the server")
	case errors.Is(err, services.ErrContactSyncInvalidData):
		return apperrors.ErrInvalidInput("base_url", "The URL does not answer as a CardDAV server")
	case errors.Is(err, services.ErrContactSyncServerError):
		return unreachable("CardDAV", "The CardDAV server answered with an error")
	case errors.Is(err, services.ErrContactSyncUnreachable):
		return unreachable("CardDAV", "The CardDAV server could not be reached")
	default:
		// Every caller logs the concrete error with a request ID. Internal
		// detail (database errors, internal hostnames) must not reach the client.
		return apperrors.ErrOperationFailed("Contact sync", "an unexpected error occurred")
	}
}
