package controllers

import (
	"context"
	apperrors "meerkat/errors"
	"meerkat/logger"
	"meerkat/services"

	"github.com/danielgtaylor/huma/v2"
)

type dataImportInput struct {
	// A value that cannot be read is refused: it must not fall back to a real import.
	DryRun  bool `query:"dry_run" doc:"Report what the import would do, without saving anything"`
	RawBody huma.MultipartFormFiles[struct {
		File huma.FormFile `form:"file" contentType:"application/octet-stream" required:"true" doc:"The CSV file from GET /export"`
	}]
}

// importData re-imports a file produced by GET /export into the caller's account.
func importData(ctx context.Context, in *dataImportInput) (*out[services.DataImportResult], error) {
	file, err := checkedImportFile(in.RawBody.Data().File, services.MaxDataImportSize, ".csv", "CSV")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	log := logger.FromContext(r.c)

	parsed, err := services.ParseDataExport(file)
	if err != nil {
		return nil, apperrors.ErrInvalidInput("file", err.Error())
	}

	result, err := services.ImportDataExport(r.db, r.userID, parsed, in.DryRun)
	if err != nil {
		log.Error().Err(err).Msg("Data import failed")
		return nil, apperrors.ErrDatabase("Import failed").WithError(err)
	}

	log.Info().
		Bool("dry_run", in.DryRun).
		Int("contacts_created", result.Contacts.Created).
		Int("contacts_existing", result.Contacts.Existing).
		Int("activities_created", result.Activities.Created).
		Int("notes_created", result.Notes.Created).
		Int("reminders_created", result.Reminders.Created).
		Int("relationships_created", result.Relationships.Created).
		Msg("Data import completed")

	return respond(*result), nil
}
