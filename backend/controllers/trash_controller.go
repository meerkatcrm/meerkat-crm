package controllers

import (
	"context"
	"errors"
	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/services"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

// RegisterTrashOperations adds the operations on deleted contacts to a, the authenticated API.
func RegisterTrashOperations(a huma.API) {
	tags := []string{"trash"}
	api.Register(a, huma.Operation{
		OperationID: "list-trash", Method: http.MethodGet, Path: "/trash/contacts",
		Summary: "List the deleted contacts, newest deletion first", Tags: tags,
	}, listTrash)
	api.Register(a, huma.Operation{
		OperationID: "empty-trash", Method: http.MethodDelete, Path: "/trash/contacts",
		Summary: "Delete every contact in the trash for good", Tags: tags,
	}, emptyTrash)
	api.Register(a, huma.Operation{
		OperationID: "restore-contact", Method: http.MethodPost, Path: "/trash/contacts/{id}/restore",
		Summary: "Restore a deleted contact with its notes, reminders, relationships and employment history", Tags: tags,
	}, restoreContact)
	api.Register(a, huma.Operation{
		OperationID: "purge-contact", Method: http.MethodDelete, Path: "/trash/contacts/{id}",
		Summary: "Delete a contact in the trash for good", Tags: tags,
	}, purgeContact)
}

// TrashedContact is a deleted contact as the trash lists it.
type TrashedContact struct {
	ID        uint       `json:"ID"`
	Firstname string     `json:"firstname"`
	Lastname  string     `json:"lastname"`
	Nickname  string     `json:"nickname"`
	DeletedAt time.Time  `json:"deleted_at"`
	PurgeAt   *time.Time `json:"purge_at" nullable:"true" doc:"When it is deleted for good; null when the trash is never emptied automatically."`
}

// Trash is the list of deleted contacts.
type Trash struct {
	Contacts      []TrashedContact `json:"contacts" nullable:"false"`
	RetentionDays int              `json:"retention_days" doc:"Days a contact stays in the trash (TRASH_RETENTION_DAYS); 0 keeps it until it is deleted by hand."`
}

// TrashEmptied is the response to emptying the trash.
type TrashEmptied struct {
	Purged int `json:"purged"`
}

func listTrash(ctx context.Context, _ *struct{}) (*out[Trash], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := services.ListTrashedContacts(r.db, r.userID)
	if err != nil {
		return nil, apperrors.ErrDatabase("Failed to load the trash").WithError(err)
	}
	epoch, err := services.TrashEpoch(r.db)
	if err != nil {
		return nil, apperrors.ErrDatabase("Failed to load the trash").WithError(err)
	}
	trash := Trash{Contacts: make([]TrashedContact, len(rows)), RetentionDays: r.cfg().TrashRetentionDays}
	for i, c := range rows {
		trash.Contacts[i] = TrashedContact{ID: c.ID, Firstname: c.Firstname, Lastname: c.Lastname, Nickname: c.Nickname, DeletedAt: c.DeletedAt.Time}
		if trash.RetentionDays > 0 {
			purgeAt := services.InTrashSince(c.DeletedAt.Time, epoch).AddDate(0, 0, trash.RetentionDays)
			trash.Contacts[i].PurgeAt = &purgeAt
		}
	}
	return respond(trash), nil
}

func restoreContact(ctx context.Context, in *idInput) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	contact, err := services.RestoreTrashedContact(r.db, r.userID, in.ID)
	if err != nil {
		return nil, trashError(err, "Failed to restore the contact")
	}
	go services.TriggerWebhooks(r.db, r.cfg(), r.userID, "contact.restored", contact, r.clock())
	return respond(MessageBody{Message: "Contact restored"}), nil
}

func purgeContact(ctx context.Context, in *idInput) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	if err := services.PurgeTrashedContact(r.db, r.userID, in.ID, r.cfg().ProfilePhotoDir); err != nil {
		return nil, trashError(err, "Failed to delete the contact")
	}
	return respond(MessageBody{Message: "Contact deleted for good"}), nil
}

func emptyTrash(ctx context.Context, _ *struct{}) (*out[TrashEmptied], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	purged, err := services.EmptyTrash(r.db, r.userID, r.cfg().ProfilePhotoDir)
	if err != nil {
		return nil, apperrors.ErrDatabase("Failed to empty the trash").WithError(err)
	}
	return respond(TrashEmptied{Purged: purged}), nil
}

func trashError(err error, message string) error {
	if errors.Is(err, services.ErrNotInTrash) {
		return apperrors.ErrNotFound("Contact")
	}
	return apperrors.ErrDatabase(message).WithError(err)
}
