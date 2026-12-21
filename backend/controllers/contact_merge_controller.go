package controllers

import (
	"context"
	"errors"
	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/logger"
	"meerkat/models"
	"meerkat/services"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// registerDuplicateOperations adds the operations that find and merge duplicate contacts.
func registerDuplicateOperations(a huma.API, tags []string) {
	api.Register(a, huma.Operation{
		OperationID: "list-duplicate-contacts", Method: http.MethodGet, Path: "/contacts/duplicates",
		Summary: "List pairs of contacts that probably describe the same person", Tags: tags,
	}, listDuplicateContacts)
	api.Register(a, huma.Operation{
		OperationID: "dismiss-duplicate-contacts", Method: http.MethodPost, Path: "/contacts/duplicates/dismiss",
		Summary: "Mark two contacts as not being duplicates of each other", Tags: tags,
	}, dismissDuplicateContacts)
	api.Register(a, huma.Operation{
		OperationID: "preview-contact-merge", Method: http.MethodGet, Path: "/contacts/{id}/merge-preview",
		Summary: "Show what merging another contact into this one would do", Tags: tags,
	}, previewContactMerge)
	api.Register(a, huma.Operation{
		OperationID: "merge-contact", Method: http.MethodPost, Path: "/contacts/{id}/merge",
		Summary: "Merge another contact into this one and delete the other", Tags: tags,
		Description: "A field only one of the two fills is kept. Where both fill it differently, resolutions " +
			"names the winner; without one this contact's value stays. Lists are joined, and the other " +
			"contact's notes, activities, reminders, relationships and employment history move over.",
	}, mergeContact)
}

// DuplicateList is the pairs of contacts that probably describe the same person.
type DuplicateList struct {
	Duplicates []models.DuplicatePair `json:"duplicates" nullable:"false"`
}

// DuplicateDismissBody names the two contacts that are not duplicates.
type DuplicateDismissBody struct {
	api.AcceptUnknownFields
	models.DuplicateDismissInput
}

func (b *DuplicateDismissBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, &b.DuplicateDismissInput)
}

// ContactMergeBody names the contact to merge into the one in the path.
type ContactMergeBody struct {
	api.AcceptUnknownFields
	models.ContactMergeInput
}

func (b *ContactMergeBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, &b.ContactMergeInput)
}

// MergePreview describes what merging source into target would do.
type MergePreview struct {
	Target    Contact                 `json:"target"`
	Source    Contact                 `json:"source"`
	Conflicts []models.MergeConflict  `json:"conflicts" nullable:"false"`
	Moved     models.MergeMovedCounts `json:"moved"`
}

func listDuplicateContacts(ctx context.Context, _ *struct{}) (*out[DuplicateList], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	pairs, err := services.FindDuplicateContacts(r.db, r.userID)
	if err != nil {
		return nil, apperrors.ErrDatabase("Failed to detect duplicate contacts").WithError(err)
	}
	return respond(DuplicateList{Duplicates: mapSlice(pairs, same)}), nil
}

func dismissDuplicateContacts(ctx context.Context, in *struct{ Body DuplicateDismissBody }) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	if err := services.DismissDuplicatePair(r.db, r.userID, in.Body.ContactAID, in.Body.ContactBID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrNotFound("Contact")
		}
		return nil, apperrors.ErrDatabase("Failed to dismiss duplicate").WithError(err)
	}
	return respond(MessageBody{Message: "Duplicate dismissed"}), nil
}

type previewContactMergeInput struct {
	ID       uint `path:"id" minimum:"1" doc:"The contact that stays"`
	SourceID uint `query:"source_id" required:"true" minimum:"1" doc:"The contact that would be merged into it"`
}

func previewContactMerge(ctx context.Context, in *previewContactMergeInput) (*out[MergePreview], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	preview, err := services.PreviewContactMerge(r.db, r.userID, in.ID, in.SourceID)
	if err != nil {
		return nil, mergeError(err, "Failed to preview contact merge")
	}
	return respond(MergePreview{
		Target: toContact(preview.Target.Contact), Source: toContact(preview.Source.Contact),
		Conflicts: mapSlice(preview.Conflicts, same), Moved: preview.Moved,
	}), nil
}

type mergeContactInput struct {
	ID   uint `path:"id" minimum:"1" doc:"The contact that stays"`
	Body ContactMergeBody
}

func mergeContact(ctx context.Context, in *mergeContactInput) (*out[Contact], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	result, err := services.MergeContacts(r.db, r.userID, in.ID, in.Body.SourceID, in.Body.Resolutions)
	if err != nil {
		return nil, mergeError(err, "Failed to merge contacts")
	}

	// File deletion cannot be rolled back, so it waits for the commit.
	deleteContactPhotos(r.c, result.DiscardedPhoto)

	logger.FromContext(r.c).Info().Uint("target_id", in.ID).Uint("source_id", result.SourceID).Msg("Merged contacts")

	cfg, clk := r.cfg(), r.clock()
	go services.TriggerWebhooks(r.db, cfg, r.userID, "contact.updated", result.Contact, clk)
	go services.TriggerWebhooks(r.db, cfg, r.userID, "contact.deleted", gin.H{"id": result.SourceID}, clk)
	return respond(toContact(result.Contact)), nil
}

func mergeError(err error, operation string) *apperrors.AppError {
	switch {
	case errors.Is(err, services.ErrMergeSameContact):
		return apperrors.ErrInvalidInput("source_id", "must differ from the target contact")
	case errors.Is(err, gorm.ErrRecordNotFound):
		return apperrors.ErrNotFound("Contact")
	default:
		return apperrors.ErrDatabase(operation).WithError(err)
	}
}
