package controllers

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/models"
	"meerkat/services"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

// RegisterWebhookOperations adds the webhook operations to a, the authenticated API.
func RegisterWebhookOperations(a huma.API) {
	tags := []string{"webhooks"}
	api.Register(a, huma.Operation{
		OperationID: "list-webhooks", Method: http.MethodGet, Path: "/webhooks",
		Summary: "List the webhooks, the newest first", Tags: tags,
	}, listWebhooks)
	api.Register(a, huma.Operation{
		OperationID: "create-webhook", Method: http.MethodPost, Path: "/webhooks", DefaultStatus: http.StatusCreated,
		Summary: "Add a webhook", Tags: tags,
		Description: "The answer is the only place the signing secret appears. A user can have 20 webhooks.",
	}, createWebhook)
	api.Register(a, huma.Operation{
		OperationID: "get-webhook", Method: http.MethodGet, Path: "/webhooks/{id}",
		Summary: "Get a webhook", Tags: tags,
	}, getWebhook)
	api.Register(a, huma.Operation{
		OperationID: "update-webhook", Method: http.MethodPut, Path: "/webhooks/{id}",
		Summary: "Replace a webhook's name, URL and events", Tags: tags,
		Description: "The secret stays as it is.",
	}, updateWebhook)
	api.Register(a, huma.Operation{
		OperationID: "delete-webhook", Method: http.MethodDelete, Path: "/webhooks/{id}",
		Summary: "Delete a webhook", Tags: tags,
	}, deleteWebhook)
	api.Register(a, huma.Operation{
		OperationID: "test-webhook", Method: http.MethodPost, Path: "/webhooks/{id}/test",
		Summary: "Send a test event to a webhook", Tags: tags,
		Description: "Answers 200 with the delivery, also when the receiving server failed: see its status.",
	}, testWebhook)
	api.Register(a, huma.Operation{
		OperationID: "list-webhook-deliveries", Method: http.MethodGet, Path: "/webhooks/{id}/deliveries",
		Summary: "List a webhook's latest 50 deliveries, the newest first", Tags: tags,
	}, listWebhookDeliveries)
}

const maxWebhooksPerUser = 20

// WebhookBody is the request body that creates or replaces a webhook.
type WebhookBody struct {
	api.AcceptUnknownFields
	Name     string   `json:"name" validate:"required,min=1,max=200" maxLength:"200"`
	URL      string   `json:"url" validate:"required,http_url" doc:"Where the events are sent, an http or https address"`
	Events   []string `json:"events" nullable:"false" minItems:"1" validate:"required,min=1" enum:"contact.created,contact.updated,contact.deleted,contact.restored,note.created,note.updated,note.deleted,activity.created,activity.updated,activity.deleted,reminder.triggered,birthday.occurred,employment_history.created,employment_history.updated,employment_history.deleted,gift.created,gift.updated,gift.deleted" doc:"The events to send"`
	IsActive *bool    `json:"is_active,omitempty" nullable:"true" doc:"Left out, a new webhook is active and an existing one stays as it is"`
}

func (b *WebhookBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, b)
}

type idWebhookBodyInput struct {
	ID   uint `path:"id" minimum:"1"`
	Body WebhookBody
}

// Webhook is an address that gets the user's events, without its secret.
type Webhook struct {
	ID        uint      `json:"id"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	Events    []string  `json:"events" nullable:"false"`
	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
}

func toWebhook(wh models.Webhook) Webhook {
	return Webhook{
		ID: wh.ID, Name: wh.Name, URL: wh.URL, Events: mapSlice(wh.Events, same),
		IsActive: wh.IsActive, CreatedAt: wh.CreatedAt,
	}
}

// WebhookCreated is a new webhook with its secret, which is shown only once.
type WebhookCreated struct {
	ID        uint      `json:"id"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	Events    []string  `json:"events" nullable:"false"`
	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
	Secret    string    `json:"secret" doc:"The key that signs each delivery"`
}

// WebhookList is the caller's webhooks.
type WebhookList struct {
	Webhooks []Webhook `json:"webhooks" nullable:"false"`
}

// WebhookDelivery is one event sent, or still to be sent, to a webhook.
type WebhookDelivery struct {
	ID          uint       `json:"id"`
	WebhookID   uint       `json:"webhook_id"`
	EventType   string     `json:"event_type"`
	StatusCode  *int       `json:"status_code" nullable:"true" doc:"The receiving server's answer, null when it gave none"`
	Error       *string    `json:"error" nullable:"true"`
	Attempts    int        `json:"attempts"`
	NextRetryAt *time.Time `json:"next_retry_at" nullable:"true"`
	Status      string     `json:"status" enum:"pending,delivered,dead" doc:"pending: waiting for a try or retry; dead: given up after the last try"`
	CreatedAt   time.Time  `json:"created_at"`
}

func toWebhookDelivery(d models.WebhookDelivery) WebhookDelivery {
	return WebhookDelivery{
		ID: d.ID, WebhookID: d.WebhookID, EventType: d.EventType, StatusCode: d.StatusCode, Error: d.Error,
		Attempts: d.Attempts, NextRetryAt: d.NextRetryAt, Status: d.Status, CreatedAt: d.CreatedAt,
	}
}

// WebhookTested is the delivery a test made.
type WebhookTested struct {
	Delivery WebhookDelivery `json:"delivery"`
}

// WebhookDeliveryList is a webhook's latest deliveries.
type WebhookDeliveryList struct {
	Deliveries []WebhookDelivery `json:"deliveries" nullable:"false"`
}

func listWebhooks(ctx context.Context, _ *struct{}) (*out[WebhookList], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	var webhooks []models.Webhook
	if err := r.db.Where("user_id = ?", r.userID).Order("created_at DESC").Find(&webhooks).Error; err != nil {
		return nil, apperrors.ErrDatabase("query").WithError(err)
	}
	return respond(WebhookList{Webhooks: mapSlice(webhooks, toWebhook)}), nil
}

func createWebhook(ctx context.Context, in *struct{ Body WebhookBody }) (*out[WebhookCreated], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	var count int64
	if err := r.db.Model(&models.Webhook{}).Where("user_id = ?", r.userID).Count(&count).Error; err != nil {
		return nil, apperrors.ErrDatabase("count").WithError(err)
	}
	if count >= maxWebhooksPerUser {
		return nil, apperrors.ErrConflict("maximum of 20 webhooks per user reached")
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, apperrors.ErrInternal("secret generation failed")
	}
	wh := models.Webhook{
		UserID: r.userID, Name: in.Body.Name, URL: in.Body.URL, Events: in.Body.Events,
		Secret:   base64.RawURLEncoding.EncodeToString(raw),
		IsActive: in.Body.IsActive == nil || *in.Body.IsActive,
	}
	if err := r.db.Create(&wh).Error; err != nil {
		return nil, apperrors.ErrDatabase("insert").WithError(err)
	}
	return respond(WebhookCreated{
		ID: wh.ID, Name: wh.Name, URL: wh.URL, Events: mapSlice(wh.Events, same),
		IsActive: wh.IsActive, CreatedAt: wh.CreatedAt, Secret: wh.Secret,
	}), nil
}

func getWebhook(ctx context.Context, in *idInput) (*out[Webhook], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	wh, appErr := loadOwned[models.Webhook](r.db, r.userID, in.ID, "Webhook")
	if appErr != nil {
		return nil, appErr
	}
	return respond(toWebhook(wh)), nil
}

func updateWebhook(ctx context.Context, in *idWebhookBodyInput) (*out[Webhook], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	wh, appErr := loadOwned[models.Webhook](r.db, r.userID, in.ID, "Webhook")
	if appErr != nil {
		return nil, appErr
	}
	wh.Name = in.Body.Name
	wh.URL = in.Body.URL
	wh.Events = in.Body.Events
	if in.Body.IsActive != nil {
		wh.IsActive = *in.Body.IsActive
	}
	if err := updateLoaded(r.db, &wh); err != nil {
		return nil, saveError(err, "Webhook", "update")
	}
	return respond(toWebhook(wh)), nil
}

func deleteWebhook(ctx context.Context, in *idInput) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	wh, appErr := loadOwned[models.Webhook](r.db, r.userID, in.ID, "Webhook")
	if appErr != nil {
		return nil, appErr
	}
	if err := r.db.Delete(&wh).Error; err != nil {
		return nil, apperrors.ErrDatabase("delete").WithError(err)
	}
	return respond(MessageBody{Message: "Webhook deleted"}), nil
}

func testWebhook(ctx context.Context, in *idInput) (*out[WebhookTested], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	wh, appErr := loadOwned[models.Webhook](r.db, r.userID, in.ID, "Webhook")
	if appErr != nil {
		return nil, appErr
	}
	delivery := services.TestWebhookDelivery(r.db, r.cfg(), wh, r.clock())
	return respond(WebhookTested{Delivery: toWebhookDelivery(delivery)}), nil
}

func listWebhookDeliveries(ctx context.Context, in *idInput) (*out[WebhookDeliveryList], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	wh, appErr := loadOwned[models.Webhook](r.db, r.userID, in.ID, "Webhook")
	if appErr != nil {
		return nil, appErr
	}
	var deliveries []models.WebhookDelivery
	if err := r.db.Where("webhook_id = ?", wh.ID).Order("created_at DESC").Limit(50).Find(&deliveries).Error; err != nil {
		return nil, apperrors.ErrDatabase("query").WithError(err)
	}
	return respond(WebhookDeliveryList{Deliveries: mapSlice(deliveries, toWebhookDelivery)}), nil
}
