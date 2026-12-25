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
	"time"

	"github.com/danielgtaylor/huma/v2"
	"gorm.io/gorm"
)

// RegisterCalendarOperations adds the calendar subscription operations to a, the
// authenticated API.
func RegisterCalendarOperations(a huma.API) {
	tags := []string{"calendars"}
	api.Register(a, huma.Operation{
		OperationID: "list-calendar-subscriptions", Method: http.MethodGet, Path: "/calendars",
		Summary: "List the calendar subscriptions, the oldest first", Tags: tags,
	}, listCalendarSubscriptions)
	api.Register(a, huma.Operation{
		OperationID: "create-calendar-subscription", Method: http.MethodPost, Path: "/calendars", DefaultStatus: http.StatusCreated,
		Summary: "Subscribe to a calendar", Tags: tags,
		Description: "Its events become activities at each sync. A user can have 10 subscriptions.",
	}, createCalendarSubscription)
	api.Register(a, huma.Operation{
		OperationID: "update-calendar-subscription", Method: http.MethodPut, Path: "/calendars/{id}",
		Summary: "Replace a calendar subscription's settings", Tags: tags,
		Description: "An empty password keeps the stored one, unless the URL moves to another server: then it is dropped.",
	}, updateCalendarSubscription)
	api.Register(a, huma.Operation{
		OperationID: "delete-calendar-subscription", Method: http.MethodDelete, Path: "/calendars/{id}",
		Summary: "Delete a calendar subscription", Tags: tags,
		Description: "The activities it imported stay.",
	}, deleteCalendarSubscription)
	api.Register(a, huma.Operation{
		OperationID: "sync-calendar-subscription", Method: http.MethodPost, Path: "/calendars/{id}/sync",
		Summary: "Sync a calendar subscription now", Tags: tags,
		Description: "Answers when the sync is done, which can take a while for a large calendar.",
	}, syncCalendarSubscription)
}

const maxCalendarSubscriptionsPerUser = 10

// CalendarSubscriptionBody is the request body that creates or replaces a calendar
// subscription. The credentials are optional: a public calendar needs none.
type CalendarSubscriptionBody struct {
	api.AcceptUnknownFields
	Name          string `json:"name" validate:"required,min=1,max=100" maxLength:"100"`
	URL           string `json:"url" validate:"required,url,max=2048" maxLength:"2048" doc:"An http, https or webcal address"`
	Username      string `json:"username,omitempty" validate:"omitempty,max=200" maxLength:"200"`
	Password      string `json:"password,omitempty" validate:"omitempty,max=500" maxLength:"500" doc:"Empty on an update keeps the stored one"`
	ClearPassword bool   `json:"clear_password,omitempty" doc:"Removes the stored password"`
	SyncEnabled   *bool  `json:"sync_enabled,omitempty" nullable:"true" doc:"Left out, a new subscription syncs and an existing one stays as it is"`
	PastDays      *int   `json:"past_days,omitempty" nullable:"true" validate:"omitempty,min=0,max=3650" minimum:"0" maximum:"3650" doc:"How far back events are imported; 5 for a new subscription"`
	FutureDays    *int   `json:"future_days,omitempty" nullable:"true" validate:"omitempty,min=0,max=3650" minimum:"0" maximum:"3650" doc:"How far ahead events are imported; 10 for a new subscription"`
}

func (b *CalendarSubscriptionBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, b)
}

// CalendarSubscription is a calendar whose events are imported as activities,
// without its password.
type CalendarSubscription struct {
	ID             uint       `json:"id"`
	Name           string     `json:"name"`
	URL            string     `json:"url"`
	Username       string     `json:"username"`
	HasPassword    bool       `json:"has_password"`
	SyncEnabled    bool       `json:"sync_enabled"`
	PastDays       int        `json:"past_days"`
	FutureDays     int        `json:"future_days"`
	LastSyncedAt   *time.Time `json:"last_synced_at" nullable:"true"`
	LastSyncStatus string     `json:"last_sync_status" enum:",success,error" doc:"Empty before the first sync"`
	LastSyncError  string     `json:"last_sync_error"`
	CreatedAt      time.Time  `json:"created_at"`
}

func toCalendarSubscription(sub models.CalendarSubscription) CalendarSubscription {
	return CalendarSubscription{
		ID: sub.ID, Name: sub.Name, URL: sub.URL, Username: sub.Username,
		HasPassword: sub.PasswordEncrypted != "", SyncEnabled: sub.SyncEnabled,
		PastDays: sub.PastDays, FutureDays: sub.FutureDays,
		LastSyncedAt: sub.LastSyncedAt, LastSyncStatus: sub.LastSyncStatus, LastSyncError: sub.LastSyncError,
		CreatedAt: sub.CreatedAt,
	}
}

// CalendarSubscriptionList is the caller's calendar subscriptions.
type CalendarSubscriptionList struct {
	Calendars []CalendarSubscription `json:"calendars" nullable:"false"`
}

// CalendarSynced counts what a calendar sync did.
type CalendarSynced struct {
	Message string `json:"message"`
	Created int    `json:"created" doc:"Activities added"`
	Updated int    `json:"updated" doc:"Activities changed"`
	Skipped int    `json:"skipped" doc:"Events left out"`
}

type idCalendarBodyInput struct {
	ID   uint `path:"id" minimum:"1"`
	Body CalendarSubscriptionBody
}

func listCalendarSubscriptions(ctx context.Context, _ *struct{}) (*out[CalendarSubscriptionList], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	var subscriptions []models.CalendarSubscription
	if err := r.db.Where("user_id = ?", r.userID).Order("created_at ASC").Find(&subscriptions).Error; err != nil {
		return nil, apperrors.ErrDatabase("query").WithError(err)
	}
	return respond(CalendarSubscriptionList{Calendars: mapSlice(subscriptions, toCalendarSubscription)}), nil
}

func createCalendarSubscription(ctx context.Context, in *struct{ Body CalendarSubscriptionBody }) (*out[CalendarSubscription], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	var count int64
	if err := r.db.Model(&models.CalendarSubscription{}).Where("user_id = ? AND deleted_at IS NULL", r.userID).Count(&count).Error; err != nil {
		return nil, apperrors.ErrDatabase("count").WithError(err)
	}
	if count >= maxCalendarSubscriptionsPerUser {
		return nil, apperrors.ErrConflict("maximum of 10 calendar subscriptions per user reached")
	}

	body := in.Body
	if _, err := services.NormalizeCalendarURL(body.URL); err != nil {
		return nil, apperrors.ErrInvalidInput("url", "must be an http, https, or webcal URL")
	}
	passwordEncrypted, err := services.EncryptCredential(services.CredentialKeysOf(r.cfg()), body.Password)
	if err != nil {
		return nil, apperrors.ErrInternal("failed to store credentials").WithError(err)
	}

	subscription := models.CalendarSubscription{
		UserID: r.userID, Name: body.Name, URL: body.URL, Username: body.Username,
		PasswordEncrypted: passwordEncrypted,
		SyncEnabled:       body.SyncEnabled == nil || *body.SyncEnabled,
		PastDays:          5,
		FutureDays:        10,
	}
	if body.PastDays != nil {
		subscription.PastDays = *body.PastDays
	}
	if body.FutureDays != nil {
		subscription.FutureDays = *body.FutureDays
	}
	if appErr := checkedCalendar(r, &subscription); appErr != nil {
		return nil, appErr
	}
	if err := r.db.Create(&subscription).Error; err != nil {
		return nil, apperrors.ErrDatabase("insert").WithError(err)
	}
	return respond(toCalendarSubscription(subscription)), nil
}

func updateCalendarSubscription(ctx context.Context, in *idCalendarBodyInput) (*out[CalendarSubscription], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	subscription, appErr := loadOwned[models.CalendarSubscription](r.db, r.userID, in.ID, "Calendar subscription")
	if appErr != nil {
		return nil, appErr
	}

	body := in.Body
	normalized, err := services.NormalizeCalendarURL(body.URL)
	if err != nil {
		return nil, apperrors.ErrInvalidInput("url", "must be an http, https, or webcal URL")
	}

	// The stored password belongs to the origin it was entered for, so it must not
	// follow the subscription to another server.
	storedURL, urlErr := services.NormalizeCalendarURL(subscription.URL)
	originChanged := urlErr != nil || !services.SameCredentialOrigin(storedURL, normalized)

	// Where the calendar is read from, and as whom. A change to it is tried before it is
	// saved; a rename or a pause is not, so a calendar whose server is down can still be edited.
	source := func() [3]string {
		return [3]string{subscription.URL, subscription.Username, subscription.PasswordEncrypted}
	}
	before := source()

	subscription.Name = body.Name
	subscription.URL = body.URL
	subscription.Username = body.Username
	if body.SyncEnabled != nil {
		subscription.SyncEnabled = *body.SyncEnabled
	}
	if body.PastDays != nil {
		subscription.PastDays = *body.PastDays
	}
	if body.FutureDays != nil {
		subscription.FutureDays = *body.FutureDays
	}

	if body.ClearPassword || (originChanged && body.Password == "") {
		subscription.PasswordEncrypted = ""
	} else if body.Password != "" {
		passwordEncrypted, err := services.EncryptCredential(services.CredentialKeysOf(r.cfg()), body.Password)
		if err != nil {
			return nil, apperrors.ErrInternal("failed to store credentials").WithError(err)
		}
		subscription.PasswordEncrypted = passwordEncrypted
	}

	if source() != before {
		if appErr := checkedCalendar(r, &subscription); appErr != nil {
			return nil, appErr
		}
	}
	if err := updateLoaded(r.db, &subscription); err != nil {
		return nil, saveError(err, "Calendar subscription", "update")
	}
	return respond(toCalendarSubscription(subscription)), nil
}

func deleteCalendarSubscription(ctx context.Context, in *idInput) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	subscription, appErr := loadOwned[models.CalendarSubscription](r.db, r.userID, in.ID, "Calendar subscription")
	if appErr != nil {
		return nil, appErr
	}

	// Imported activities stay; only the subscription and its event links go.
	if err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("subscription_id = ?", subscription.ID).Delete(&models.CalendarEventLink{}).Error; err != nil {
			return err
		}
		return tx.Delete(&subscription).Error
	}); err != nil {
		return nil, apperrors.ErrDatabase("delete").WithError(err)
	}
	return respond(MessageBody{Message: "Calendar subscription deleted"}), nil
}

func syncCalendarSubscription(ctx context.Context, in *idInput) (*out[CalendarSynced], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	subscription, appErr := loadOwned[models.CalendarSubscription](r.db, r.userID, in.ID, "Calendar subscription")
	if appErr != nil {
		return nil, appErr
	}

	cfg := r.cfg()
	service := services.NewCalendarSyncService(cfg.CalDAVBlockPrivateURLs)
	stats, err := service.SyncSubscription(r.c.Request.Context(), r.db, cfg, &subscription, r.clock())
	if err != nil {
		logger.FromContext(r.c).Warn().Err(err).Uint("subscription_id", subscription.ID).Msg("Manual calendar sync failed")
		return nil, calendarSyncError(err)
	}
	return respond(CalendarSynced{
		Message: "Calendar sync completed",
		Created: stats.Created, Updated: stats.Updated, Skipped: stats.Skipped,
	}), nil
}

// checkCalendar tries a subscription's calendar. A variable, for tests that save
// subscriptions without a calendar server behind them.
var checkCalendar = func(r request, subscription *models.CalendarSubscription) error {
	cfg := r.cfg()
	// Well under the web app's 30 seconds for a request, so a host that never answers
	// is reported as such and not as a request that timed out. A sync may take longer.
	ctx, cancel := context.WithTimeout(r.c.Request.Context(), calendarCheckTimeout)
	defer cancel()
	return services.NewCalendarSyncService(cfg.CalDAVBlockPrivateURLs).Check(ctx, cfg, subscription, r.clock().Now())
}

const calendarCheckTimeout = 15 * time.Second

// checkedCalendar refuses a subscription whose URL does not answer with a calendar, and
// says why. Without this, any address was saved and then only ever failed to sync.
func checkedCalendar(r request, subscription *models.CalendarSubscription) *apperrors.AppError {
	err := checkCalendar(r, subscription)
	if err == nil {
		return nil
	}
	logger.FromContext(r.c).Info().Err(err).Msg("Calendar subscription refused: its calendar could not be read")
	return calendarSyncError(err)
}

// calendarSyncError maps the sync service's sentinel errors to API errors. What the
// user can put right in the subscription is an invalid input, with the reason; a server
// that does not answer is a bad gateway. Neither is Meerkat being unavailable (503).
func calendarSyncError(err error) *apperrors.AppError {
	switch {
	case errors.Is(err, services.ErrCalendarInvalidURL):
		return apperrors.ErrInvalidInput("url", "The calendar URL is invalid")
	case errors.Is(err, services.ErrCalendarUnauthorized):
		return apperrors.ErrInvalidInput("password", "The calendar server refused the sign-in. Check the username and password")
	case errors.Is(err, services.ErrCalendarNotFound):
		return apperrors.ErrInvalidInput("url", "There is no calendar at this URL")
	case errors.Is(err, services.ErrCalendarPrivateAddress):
		return apperrors.ErrInvalidInput("url", "The URL leads to a private address, which this server does not allow")
	case errors.Is(err, services.ErrCalendarTooLarge):
		return apperrors.ErrInvalidInput("url", "The calendar is too large to sync")
	case errors.Is(err, services.ErrCalendarInvalidData):
		return apperrors.ErrInvalidInput("url", "The URL does not answer with a calendar. It needs an iCalendar (.ics) feed or a CalDAV calendar")
	case errors.Is(err, services.ErrCalendarUnreachable):
		return unreachable("Calendar", "The calendar server could not be reached")
	default:
		// The caller logs the concrete error with a request ID. Internal detail
		// (database errors, internal hostnames) must not reach the client.
		return apperrors.ErrOperationFailed("Calendar sync", "an unexpected error occurred")
	}
}
