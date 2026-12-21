package controllers

import (
	"context"
	"fmt"
	"meerkat/api"
	"meerkat/clock"
	apperrors "meerkat/errors"
	"meerkat/logger"
	"meerkat/models"
	"meerkat/services"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// importSessions owns all in-progress import wizard state. Controllers only validate
// HTTP input and delegate to the manager.
var importSessions = services.NewImportSessionManager()

// SetImportClock gives the import session managers the application clock (set once at
// startup, before serving).
func SetImportClock(c clock.Clock) {
	importSessions.SetClock(c)
	monicaImportSessions.SetClock(c)
}

// RegisterImportOperations adds the contact import operations (CSV, vCard, Monica)
// to a, the authenticated API.
func RegisterImportOperations(a huma.API) {
	tags := []string{"contact import"}
	api.Register(a, huma.Operation{
		OperationID: "upload-csv-import", Method: http.MethodPost, Path: "/contacts/import/upload",
		Summary: "Upload a CSV file of contacts and get its columns", Tags: tags,
		Description: "Starts an import session, which lives in memory for a limited time. Next: the preview with " +
			"a contact field for each column, then the confirmation.",
	}, uploadCSVImport)
	api.Register(a, huma.Operation{
		OperationID: "preview-csv-import", Method: http.MethodPost, Path: "/contacts/import/preview",
		Summary: "Read the uploaded CSV rows as contacts and find duplicates", Tags: tags,
	}, previewCSVImport)
	api.Register(a, huma.Operation{
		OperationID: "confirm-csv-import", Method: http.MethodPost, Path: "/contacts/import/confirm",
		Summary: "Import the previewed CSV rows", Tags: tags,
	}, confirmCSVImport)
	api.Register(a, huma.Operation{
		OperationID: "upload-vcf-import", Method: http.MethodPost, Path: "/contacts/import/vcf/upload",
		Summary: "Upload a vCard file and get its contacts with duplicates marked", Tags: tags,
		Description: "Starts an import session, which lives in memory for a limited time. Next: the confirmation.",
	}, uploadVCFImport)
	api.Register(a, huma.Operation{
		OperationID: "confirm-vcf-import", Method: http.MethodPost, Path: "/contacts/import/vcf/confirm",
		Summary: "Import the uploaded vCards, with their photos", Tags: tags,
	}, confirmVCFImport)
	// huma documents a decoded multipart body as optional; these need their file.
	for _, path := range []string{"/contacts/import/upload", "/contacts/import/vcf/upload"} {
		a.OpenAPI().Paths[path].Post.RequestBody.Required = true
	}
	registerMonicaImportOperations(a, tags)
}

// importUploadInput is a multipart form with the file to import.
type importUploadInput struct {
	RawBody huma.MultipartFormFiles[struct {
		File huma.FormFile `form:"file" contentType:"application/octet-stream" required:"true" doc:"The file to import"`
	}]
}

// ImportPreviewBody names the contact field each CSV column goes to.
type ImportPreviewBody struct {
	api.AcceptUnknownFields
	models.ImportPreviewRequest
}

func (b *ImportPreviewBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, &b.ImportPreviewRequest)
}

// ImportConfirmBody says what to do with each previewed row.
type ImportConfirmBody struct {
	api.AcceptUnknownFields
	models.ImportConfirmRequest
}

func (b *ImportConfirmBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, &b.ImportConfirmRequest)
}

// checkedImportFile returns the uploaded file once its size and extension are
// checked. The caller closes it.
func checkedImportFile(file huma.FormFile, maxSize int64, extension, kind string) (huma.FormFile, error) {
	if file.Size > maxSize {
		file.Close()
		return file, apperrors.ErrInvalidInput("file", fmt.Sprintf("File too large. Maximum size is %d MB", maxSize/(1024*1024)))
	}
	if !strings.HasSuffix(strings.ToLower(file.Filename), extension) {
		file.Close()
		return file, apperrors.ErrInvalidInput("file", "File must be a "+kind+" file")
	}
	return file, nil
}

func uploadCSVImport(ctx context.Context, in *importUploadInput) (*out[models.ImportUploadResponse], error) {
	file, err := checkedImportFile(in.RawBody.Data().File, services.MaxCSVSize, ".csv", "CSV")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	log := logger.FromContext(r.c)

	go importSessions.CleanupExpired()

	headers, dataRows, err := services.ParseCSV(file)
	if err != nil {
		log.Warn().Err(err).Msg("Failed to parse CSV")
		return nil, apperrors.ErrInvalidInput("file", err.Error())
	}

	sessionID := importSessions.CreateCSVSession(r.userID, headers, dataRows)

	log.Info().
		Str("session_id", sessionID).
		Int("headers", len(headers)).
		Int("rows", len(dataRows)).
		Msg("CSV uploaded successfully")

	return respond(models.ImportUploadResponse{
		SessionID:         sessionID,
		Headers:           headers,
		SuggestedMappings: services.SuggestColumnMappings(headers),
		RowCount:          len(dataRows),
		SampleData:        dataRows[:min(len(dataRows), services.SampleRows)],
	}), nil
}

func uploadVCFImport(ctx context.Context, in *importUploadInput) (*out[models.ImportPreviewResponse], error) {
	file, err := checkedImportFile(in.RawBody.Data().File, services.MaxVCFSize, ".vcf", "VCF")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	log := logger.FromContext(r.c)

	go importSessions.CleanupExpired()

	vcfContacts, previews, stats, err := services.ParseVCF(file, r.db, r.userID)
	if err != nil {
		log.Warn().Err(err).Msg("Failed to parse VCF")
		return nil, apperrors.ErrInvalidInput("file", err.Error())
	}

	sessionID := importSessions.CreateVCFSession(r.userID, vcfContacts, previews)

	log.Info().
		Str("session_id", sessionID).
		Int("contacts", len(vcfContacts)).
		Int("valid", stats.ValidCount).
		Int("duplicates", stats.DuplicateCount).
		Int("errors", stats.ErrorCount).
		Msg("VCF uploaded and parsed successfully")

	return respond(models.ImportPreviewResponse{
		SessionID:      sessionID,
		Rows:           mapSlice(previews, same),
		TotalRows:      len(previews),
		ValidRows:      stats.ValidCount,
		DuplicateCount: stats.DuplicateCount,
		ErrorCount:     stats.ErrorCount,
	}), nil
}

func previewCSVImport(ctx context.Context, in *struct{ Body ImportPreviewBody }) (*out[models.ImportPreviewResponse], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	response, appErr := importSessions.PreviewCSV(r.db, r.userID, in.Body.ImportPreviewRequest)
	if appErr != nil {
		return nil, appErr
	}
	response.Rows = mapSlice(response.Rows, same)

	logger.FromContext(r.c).Info().
		Str("session_id", response.SessionID).
		Int("total", response.TotalRows).
		Int("valid", response.ValidRows).
		Int("duplicates", response.DuplicateCount).
		Int("errors", response.ErrorCount).
		Msg("Import preview generated")

	return respond(*response), nil
}

func confirmCSVImport(ctx context.Context, in *struct{ Body ImportConfirmBody }) (*out[models.ImportResult], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	result, appErr := importSessions.Confirm(r.db, r.userID, in.Body.ImportConfirmRequest, logger.FromContext(r.c))
	if appErr != nil {
		return nil, appErr
	}
	return respond(*result), nil
}

func confirmVCFImport(ctx context.Context, in *struct{ Body ImportConfirmBody }) (*out[models.ImportResult], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	cfg := r.cfg()
	result, appErr := importSessions.ConfirmVCF(r.db, r.userID, in.Body.ImportConfirmRequest, &cfg, logger.FromContext(r.c))
	if appErr != nil {
		return nil, appErr
	}
	return respond(*result), nil
}

// CleanupImportSessions drops expired CSV, VCF and Monica import sessions. They
// live in memory and hold uploaded data (and, for Monica, an API token), so the
// scheduler calls this regularly instead of waiting for the next import to start.
func CleanupImportSessions() {
	importSessions.CleanupExpired()
	monicaImportSessions.CleanupExpired()
}
