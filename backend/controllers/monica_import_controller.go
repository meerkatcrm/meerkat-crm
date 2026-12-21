package controllers

import (
	"context"
	"net/http"

	"meerkat/api"
	"meerkat/logger"
	"meerkat/models"
	"meerkat/services"

	"github.com/danielgtaylor/huma/v2"
)

// monicaImportSessions owns all in-progress Monica import wizard state,
// including the API tokens (in memory only). Controllers only validate HTTP
// input and delegate to the manager.
var monicaImportSessions = services.NewMonicaImportManager()

func registerMonicaImportOperations(a huma.API, tags []string) {
	api.Register(a, huma.Operation{
		OperationID: "connect-monica-import", Method: http.MethodPost, Path: "/contacts/import/monica/connect",
		Summary: "Check a Monica instance and its API token, and count what it holds", Tags: tags,
		Description: "Starts an import session. The token is kept in memory only, until the session ends or expires. " +
			"Next: the fetch, its status until the phase is ready, the preview, then the confirmation.",
	}, connectMonicaImport)
	api.Register(a, huma.Operation{
		OperationID: "fetch-monica-import", Method: http.MethodPost, Path: "/contacts/import/monica/fetch", DefaultStatus: http.StatusAccepted,
		Summary: "Start fetching the Monica account's data in the background", Tags: tags,
	}, fetchMonicaImport)
	api.Register(a, huma.Operation{
		OperationID: "get-monica-import-status", Method: http.MethodGet, Path: "/contacts/import/monica/status",
		Summary: "Report how far the fetch or the import is", Tags: tags,
	}, getMonicaImportStatus)
	api.Register(a, huma.Operation{
		OperationID: "preview-monica-import", Method: http.MethodGet, Path: "/contacts/import/monica/preview",
		Summary: "List the fetched contacts with duplicates marked", Tags: tags,
	}, previewMonicaImport)
	api.Register(a, huma.Operation{
		OperationID: "confirm-monica-import", Method: http.MethodPost, Path: "/contacts/import/monica/confirm",
		Summary: "Import the fetched contacts and what belongs to them", Tags: tags,
		Description: "Photos are downloaded afterwards; the status reports them.",
	}, confirmMonicaImport)
	api.Register(a, huma.Operation{
		OperationID: "cancel-monica-import", Method: http.MethodDelete, Path: "/contacts/import/monica/session",
		Summary: "End a Monica import session and forget its API token", Tags: tags,
	}, cancelMonicaImport)
}

// MonicaConnectBody is the Monica instance to import from.
type MonicaConnectBody struct {
	api.AcceptUnknownFields
	models.MonicaConnectRequest
}

func (b *MonicaConnectBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, &b.MonicaConnectRequest)
}

// MonicaFetchBody says what to fetch besides contacts, activities, notes and reminders.
type MonicaFetchBody struct {
	api.AcceptUnknownFields
	models.MonicaFetchRequest
}

func (b *MonicaFetchBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, &b.MonicaFetchRequest)
}

// MonicaConfirmBody says what to do with each previewed contact.
type MonicaConfirmBody struct {
	api.AcceptUnknownFields
	models.MonicaConfirmRequest
}

func (b *MonicaConfirmBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, &b.MonicaConfirmRequest)
}

// MonicaSessionRef names a Monica import session.
type MonicaSessionRef struct {
	SessionID string `json:"session_id"`
}

// MonicaImportCancelled is the response to ending a session.
type MonicaImportCancelled struct {
	Status string `json:"status" enum:"cancelled"`
}

type monicaSessionInput struct {
	SessionID string `query:"session_id" required:"true" minLength:"1" doc:"The import session"`
}

func connectMonicaImport(ctx context.Context, in *struct{ Body MonicaConnectBody }) (*out[models.MonicaConnectResponse], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	log := logger.FromContext(r.c)

	go monicaImportSessions.CleanupExpired()

	resp, appErr := monicaImportSessions.Connect(r.c.Request.Context(), r.userID, in.Body.MonicaConnectRequest, r.cfg().MonicaBlockPrivateURLs)
	if appErr != nil {
		log.Warn().Str("code", appErr.Code).Msg("Monica connect failed")
		return nil, appErr
	}

	log.Info().
		Str("session_id", resp.SessionID).
		Int("contacts", resp.Totals.Contacts).
		Msg("Monica import session connected")

	return respond(*resp), nil
}

func fetchMonicaImport(ctx context.Context, in *struct{ Body MonicaFetchBody }) (*out[MonicaSessionRef], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	req := in.Body.MonicaFetchRequest
	if appErr := monicaImportSessions.StartFetch(r.db, r.userID, req, logger.FromContext(r.c)); appErr != nil {
		return nil, appErr
	}
	return respond(MonicaSessionRef{SessionID: req.SessionID}), nil
}

func getMonicaImportStatus(ctx context.Context, in *monicaSessionInput) (*out[models.MonicaImportStatus], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	status, appErr := monicaImportSessions.Status(r.userID, in.SessionID)
	if appErr != nil {
		return nil, appErr
	}
	return respond(*status), nil
}

func previewMonicaImport(ctx context.Context, in *monicaSessionInput) (*out[models.MonicaPreviewResponse], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	preview, appErr := monicaImportSessions.Preview(r.userID, in.SessionID)
	if appErr != nil {
		return nil, appErr
	}
	preview.Rows = mapSlice(preview.Rows, same)
	return respond(*preview), nil
}

func confirmMonicaImport(ctx context.Context, in *struct{ Body MonicaConfirmBody }) (*out[models.MonicaImportResult], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	cfg := r.cfg()
	result, appErr := monicaImportSessions.Confirm(r.db, r.userID, in.Body.MonicaConfirmRequest, &cfg, logger.FromContext(r.c))
	if appErr != nil {
		return nil, appErr
	}
	return respond(*result), nil
}

func cancelMonicaImport(ctx context.Context, in *monicaSessionInput) (*out[MonicaImportCancelled], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	// Only the session's owner may end it.
	if _, appErr := monicaImportSessions.Status(r.userID, in.SessionID); appErr != nil {
		return nil, appErr
	}
	monicaImportSessions.Delete(in.SessionID)
	return respond(MonicaImportCancelled{Status: "cancelled"}), nil
}
