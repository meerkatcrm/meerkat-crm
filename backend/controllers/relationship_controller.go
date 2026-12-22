package controllers

import (
	"context"
	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/middleware"
	"meerkat/models"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"gorm.io/gorm"
)

// RegisterRelationshipOperations adds the relationship operations to a, the authenticated API.
func RegisterRelationshipOperations(a huma.API) {
	tags := []string{"relationships"}
	api.Register(a, huma.Operation{
		OperationID: "list-relationships", Method: http.MethodGet, Path: "/contacts/{id}/relationships",
		Summary: "List a contact's relationships to other people", Tags: tags,
	}, listRelationships)
	api.Register(a, huma.Operation{
		OperationID: "list-incoming-relationships", Method: http.MethodGet, Path: "/contacts/{id}/incoming-relationships",
		Summary: "List the relationships other contacts have to a contact", Tags: tags,
	}, listIncomingRelationships)
	api.Register(a, huma.Operation{
		OperationID: "create-relationship", Method: http.MethodPost, Path: "/contacts/{id}/relationships", DefaultStatus: http.StatusCreated,
		Summary: "Add a relationship to a contact", Tags: tags,
	}, createRelationship)
	api.Register(a, huma.Operation{
		OperationID: "update-relationship", Method: http.MethodPut, Path: "/contacts/{id}/relationships/{rid}",
		Summary: "Replace a relationship's fields", Tags: tags,
	}, updateRelationship)
	api.Register(a, huma.Operation{
		OperationID: "delete-relationship", Method: http.MethodDelete, Path: "/contacts/{id}/relationships/{rid}",
		Summary: "Delete a relationship", Tags: tags,
	}, deleteRelationship)
}

// RelationshipBody is the request body that creates or replaces a relationship.
type RelationshipBody struct {
	api.AcceptUnknownFields
	models.RelationshipInput
}

func (b *RelationshipBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, &b.RelationshipInput)
}

// RelationshipList is a contact's relationships, each with the contact it points to, if any.
type RelationshipList struct {
	Relationships []Relationship `json:"relationships" nullable:"false"`
}

// IncomingRelationshipList is the relationships that point to a contact, each with
// the contact it belongs to.
type IncomingRelationshipList struct {
	IncomingRelationships []Relationship `json:"incoming_relationships" nullable:"false"`
}

// RelationshipSaved is the response to creating a relationship.
type RelationshipSaved struct {
	Relationship Relationship `json:"relationship"`
}

type relationshipInput struct {
	ID   uint `path:"id" minimum:"1" doc:"The contact"`
	Body RelationshipBody
}

type relationshipIDInput struct {
	ID  uint `path:"id" minimum:"1" doc:"The contact"`
	RID uint `path:"rid" minimum:"1" doc:"The relationship"`
}

type relationshipIDBodyInput struct {
	ID   uint `path:"id" minimum:"1" doc:"The contact"`
	RID  uint `path:"rid" minimum:"1" doc:"The relationship"`
	Body RelationshipBody
}

func listRelationships(ctx context.Context, in *idInput) (*out[RelationshipList], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	if _, appErr := loadOwned[models.Contact](r.db, r.userID, in.ID, "Contact"); appErr != nil {
		return nil, appErr
	}

	var relationships []models.Relationship
	if err := r.db.Preload("RelatedContact", func(db *gorm.DB) *gorm.DB {
		return db.Select("ID", "Firstname", "Lastname", "Gender", "Birthday").Where("user_id = ?", r.userID)
	}).Where("user_id = ? AND contact_id = ?", r.userID, in.ID).Find(&relationships).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve relationships").WithError(err)
	}
	return respond(RelationshipList{Relationships: mapSlice(relationships, toRelationship)}), nil
}

func listIncomingRelationships(ctx context.Context, in *idInput) (*out[IncomingRelationshipList], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	if _, appErr := loadOwned[models.Contact](r.db, r.userID, in.ID, "Contact"); appErr != nil {
		return nil, appErr
	}

	var incoming []models.Relationship
	if err := r.db.Preload("SourceContact", func(db *gorm.DB) *gorm.DB {
		return db.Select("ID", "Firstname", "Lastname").Where("user_id = ?", r.userID)
	}).Where("user_id = ? AND related_contact_id = ?", r.userID, in.ID).Find(&incoming).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve incoming relationships").WithError(err)
	}
	return respond(IncomingRelationshipList{IncomingRelationships: mapSlice(incoming, toRelationship)}), nil
}

// checkRelationship rejects dates that make no period and a related contact that
// is not the caller's.
func checkRelationship(r request, input *models.RelationshipInput) error {
	if err := validatePeriodDates(input.StartDate, input.EndDate, middleware.RequestNow(r.c)); err != nil {
		return err
	}
	if input.RelatedContactID != nil {
		if _, appErr := loadOwned[models.Contact](r.db, r.userID, *input.RelatedContactID, "Related contact"); appErr != nil {
			return appErr
		}
	}
	return nil
}

func createRelationship(ctx context.Context, in *relationshipInput) (*out[RelationshipSaved], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	input := &in.Body.RelationshipInput
	if _, appErr := loadOwned[models.Contact](r.db, r.userID, in.ID, "Contact"); appErr != nil {
		return nil, appErr
	}
	if err := checkRelationship(r, input); err != nil {
		return nil, err
	}
	if err := checkBirthday(input.Birthday); err != nil {
		return nil, err
	}

	relationship := models.Relationship{
		Name:             input.Name,
		Type:             input.Type,
		Gender:           input.Gender,
		Birthday:         input.Birthday,
		StartDate:        input.StartDate,
		EndDate:          input.EndDate,
		RelatedContactID: input.RelatedContactID,
		ContactID:        in.ID,
		UserID:           r.userID,
	}
	if err := r.db.Create(&relationship).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to save relationship").WithError(err)
	}
	return respond(RelationshipSaved{Relationship: toRelationship(relationship)}), nil
}

func updateRelationship(ctx context.Context, in *relationshipIDBodyInput) (*out[Relationship], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	relationship, appErr := loadOwned[models.Relationship](r.db.Where("contact_id = ?", in.ID), r.userID, in.RID, "Relationship")
	if appErr != nil {
		return nil, appErr
	}
	input := &in.Body.RelationshipInput
	if err := checkRelationship(r, input); err != nil {
		return nil, err
	}
	if input.Birthday != relationship.Birthday {
		if err := checkBirthday(input.Birthday); err != nil {
			return nil, err
		}
	}

	// The contact it belongs to stays the same.
	relationship.Name = input.Name
	relationship.Type = input.Type
	relationship.Gender = input.Gender
	relationship.Birthday = input.Birthday
	relationship.StartDate = input.StartDate
	relationship.EndDate = input.EndDate
	relationship.RelatedContactID = input.RelatedContactID
	if err := r.db.Save(&relationship).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to update relationship").WithError(err)
	}
	return respond(toRelationship(relationship)), nil
}

func deleteRelationship(ctx context.Context, in *relationshipIDInput) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	relationship, appErr := loadOwned[models.Relationship](r.db.Where("contact_id = ?", in.ID), r.userID, in.RID, "Relationship")
	if appErr != nil {
		return nil, appErr
	}
	if err := r.db.Delete(&relationship).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to delete relationship").WithError(err)
	}
	return respond(MessageBody{Message: "Relationship deleted"}), nil
}
