package controllers

import (
	"context"
	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/models"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// RegisterLifeEventOperations adds the life event operations to a, the authenticated API.
func RegisterLifeEventOperations(a huma.API) {
	tags := []string{"life events"}
	api.Register(a, huma.Operation{
		OperationID: "list-life-events", Method: http.MethodGet, Path: "/contacts/{id}/life-events",
		Summary: "List a contact's life events, latest first", Tags: tags,
		Description: "Events without a year come last.",
	}, listLifeEvents)
	api.Register(a, huma.Operation{
		OperationID: "create-life-event", Method: http.MethodPost, Path: "/contacts/{id}/life-events", DefaultStatus: http.StatusCreated,
		Summary: "Add a life event to a contact", Tags: tags,
	}, createLifeEvent)
	api.Register(a, huma.Operation{
		OperationID: "update-life-event", Method: http.MethodPut, Path: "/contacts/{id}/life-events/{eid}",
		Summary: "Replace a life event's fields", Tags: tags,
	}, updateLifeEvent)
	api.Register(a, huma.Operation{
		OperationID: "delete-life-event", Method: http.MethodDelete, Path: "/contacts/{id}/life-events/{eid}",
		Summary: "Delete a life event", Tags: tags,
	}, deleteLifeEvent)
}

// LifeEventBody is the request body that creates or replaces a life event.
type LifeEventBody struct {
	api.AcceptUnknownFields
	models.LifeEventInput
}

func (b *LifeEventBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	b.Type = strings.TrimSpace(b.Type)
	return api.ValidateBody(prefix, &b.LifeEventInput)
}

// LifeEvent is a dated event in a contact's life.
type LifeEvent struct {
	ID        uint   `json:"ID"`
	ContactID uint   `json:"contact_id"`
	Type      string `json:"type" doc:"What happened: Anniversary, Wedding, Graduation, or any other text"`
	Date      string `json:"date" doc:"YYYY-MM-DD, or --MM-DD when the year is unknown"`
	Note      string `json:"note"`
}

func toLifeEvent(e models.LifeEvent) LifeEvent {
	return LifeEvent{ID: e.ID, ContactID: e.ContactID, Type: e.Type, Date: e.Date, Note: e.Note}
}

// LifeEventList is a contact's life events.
type LifeEventList struct {
	LifeEvents []LifeEvent `json:"life_events" nullable:"false"`
}

// LifeEventSaved is the response to creating or changing a life event.
type LifeEventSaved struct {
	LifeEvent LifeEvent `json:"life_event"`
}

type lifeEventInput struct {
	ID   uint `path:"id" minimum:"1" doc:"The contact"`
	Body LifeEventBody
}

type lifeEventIDInput struct {
	ID  uint `path:"id" minimum:"1" doc:"The contact"`
	EID uint `path:"eid" minimum:"1" doc:"The life event"`
}

type lifeEventIDBodyInput struct {
	ID   uint `path:"id" minimum:"1" doc:"The contact"`
	EID  uint `path:"eid" minimum:"1" doc:"The life event"`
	Body LifeEventBody
}

func listLifeEvents(ctx context.Context, in *idInput) (*out[LifeEventList], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	if _, appErr := loadOwned[models.Contact](r.db, r.userID, in.ID, "Contact"); appErr != nil {
		return nil, appErr
	}
	var events []models.LifeEvent
	// "--MM-DD" sorts below every year, so the events without one come last.
	if err := r.db.Where("user_id = ? AND contact_id = ?", r.userID, in.ID).
		Order("date DESC, id DESC").Find(&events).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve life events").WithError(err)
	}
	return respond(LifeEventList{LifeEvents: mapSlice(events, toLifeEvent)}), nil
}

// checkLifeEventDate refuses a date on a day that does not exist; the validator
// only checks its form.
func checkLifeEventDate(date string) *apperrors.AppError {
	if !models.IsBirthday(date) {
		return apperrors.ErrInvalidInput("date", "is not a date that exists")
	}
	return nil
}

func createLifeEvent(ctx context.Context, in *lifeEventInput) (*out[LifeEventSaved], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	contact, appErr := loadOwned[models.Contact](r.db, r.userID, in.ID, "Contact")
	if appErr != nil {
		return nil, appErr
	}
	if appErr := checkLifeEventDate(in.Body.Date); appErr != nil {
		return nil, appErr
	}
	event := models.LifeEvent{
		UserID: r.userID, ContactID: contact.ID,
		Type: in.Body.Type, Date: in.Body.Date, Note: in.Body.Note,
	}
	if err := r.db.Omit("Contact").Create(&event).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to save life event").WithError(err)
	}
	return respond(LifeEventSaved{LifeEvent: toLifeEvent(event)}), nil
}

func loadOwnedLifeEvent(r request, contactID, eventID uint) (models.LifeEvent, *apperrors.AppError) {
	return loadOwned[models.LifeEvent](r.db.Where("contact_id = ?", contactID), r.userID, eventID, "Life event")
}

func updateLifeEvent(ctx context.Context, in *lifeEventIDBodyInput) (*out[LifeEventSaved], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	event, appErr := loadOwnedLifeEvent(r, in.ID, in.EID)
	if appErr != nil {
		return nil, appErr
	}
	// As for a contact's birthday, a stored date is not checked again: a migrated one
	// that this would refuse must not block the event's other fields.
	if in.Body.Date != event.Date {
		if appErr := checkLifeEventDate(in.Body.Date); appErr != nil {
			return nil, appErr
		}
	}
	event.Type, event.Date, event.Note = in.Body.Type, in.Body.Date, in.Body.Note
	// Select names the columns: a plain Updates would skip a note that was emptied.
	if err := r.db.Model(&event).Select("type", "date", "note").Updates(&event).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to update life event").WithError(err)
	}
	return respond(LifeEventSaved{LifeEvent: toLifeEvent(event)}), nil
}

func deleteLifeEvent(ctx context.Context, in *lifeEventIDInput) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	event, appErr := loadOwnedLifeEvent(r, in.ID, in.EID)
	if appErr != nil {
		return nil, appErr
	}
	if err := r.db.Delete(&event).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to delete life event").WithError(err)
	}
	return respond(MessageBody{Message: "Life event deleted"}), nil
}
