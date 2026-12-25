package controllers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/middleware"
	"meerkat/models"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Sign-in for native apps, modelled on OAuth 2.0 Device Authorization (RFC 8628): the app
// starts a request and shows the user a URL and a short code, the user approves it in a
// browser where they are signed in (by password or SSO), and the app's poll then returns
// an API token. The app never sees a password or a session.
//
// It is not an OAuth server: no client registration, scopes or refresh tokens. Responses
// use the RFC's field names; errors use its codes in the AppError format.

const (
	deviceAuthLifetime = 10 * time.Minute
	deviceAuthInterval = 5 * time.Second
	// Consonants only, as RFC 8628 section 6.1 suggests: easy to type, no accidental words.
	// 20^8 codes, a few minutes of life and the API rate limit make guessing one hopeless.
	userCodeAlphabet = "BCDFGHJKLMNPQRSTVWXZ"
	userCodeLength   = 8
	// DeviceAuthPath is the frontend page where the user approves a request.
	DeviceAuthPath = "/device"
)

// RegisterDeviceAuthOperations adds the app's side to public, which needs no login, and
// the user's side to protected.
func RegisterDeviceAuthOperations(public, protected huma.API) {
	tags := []string{"device-auth"}
	api.Register(public, huma.Operation{
		OperationID: "start-device-auth", Method: http.MethodPost, Path: "/device-auth",
		Summary: "Start a native app's sign-in. Needs no authentication", Tags: tags,
	}, startDeviceAuth)
	api.Register(public, huma.Operation{
		OperationID: "poll-device-auth", Method: http.MethodPost, Path: "/device-auth/token",
		Summary: "Fetch the API token of an approved sign-in, once. Needs no authentication", Tags: tags,
		Description: "Until then it answers 400 with the error code authorization_pending, slow_down (polled faster than the interval), access_denied, or expired_token (expired, already used or unknown).",
	}, pollDeviceAuth)
	api.Register(protected, huma.Operation{
		OperationID: "get-device-auth-request", Method: http.MethodGet, Path: "/device-auth/request",
		Summary: "Look up a pending sign-in by its user code", Tags: tags,
	}, getDeviceAuthRequest)
	api.Register(protected, huma.Operation{
		OperationID: "approve-device-auth", Method: http.MethodPost, Path: "/device-auth/approve",
		Summary: "Approve a pending sign-in: the app gets an API token for your account", Tags: tags,
	}, approveDeviceAuth)
	api.Register(protected, huma.Operation{
		OperationID: "deny-device-auth", Method: http.MethodPost, Path: "/device-auth/deny",
		Summary: "Deny a pending sign-in", Tags: tags,
	}, denyDeviceAuth)
}

// DeviceAuthStartBody is the request body that starts a sign-in.
type DeviceAuthStartBody struct {
	api.AcceptUnknownFields
	Name string `json:"name" validate:"required,min=1,max=100" maxLength:"100" doc:"Name of the API token to create, shown to the user when they approve. Typically the app and device, such as \"Meerkat for iPhone\"."`
}

func (b *DeviceAuthStartBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, b)
}

// DeviceAuthStarted is the response to starting a sign-in (RFC 8628 section 3.2).
type DeviceAuthStarted struct {
	DeviceCode              string `json:"device_code" doc:"Secret the app polls with. Never show it to the user."`
	UserCode                string `json:"user_code" doc:"Code the user types at verification_uri."`
	VerificationURI         string `json:"verification_uri" doc:"Page the user opens in a browser."`
	VerificationURIComplete string `json:"verification_uri_complete" doc:"The same page with the user code filled in, for a link or QR code."`
	ExpiresIn               int    `json:"expires_in" doc:"Seconds until the request expires."`
	Interval                int    `json:"interval" doc:"Minimum seconds between polls."`
}

// DeviceAuthPollBody is the request body of a poll.
type DeviceAuthPollBody struct {
	api.AcceptUnknownFields
	DeviceCode string `json:"device_code" validate:"required,max=200" maxLength:"200"`
}

func (b *DeviceAuthPollBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, b)
}

// DeviceAuthToken is the API token a successful poll returns, as POST /api-tokens does.
type DeviceAuthToken struct {
	ID        uint      `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	Token     string    `json:"token" doc:"The API token. Send it as Authorization: Bearer <token>. It is shown only here."`
}

// DeviceAuthUserCodeBody names a pending sign-in by its user code.
type DeviceAuthUserCodeBody struct {
	api.AcceptUnknownFields
	UserCode string `json:"user_code" validate:"required,max=50" maxLength:"50" doc:"Case and separators are ignored."`
}

func (b *DeviceAuthUserCodeBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, b)
}

// DeviceAuthPending is a pending sign-in as the approval page shows it.
type DeviceAuthPending struct {
	Name string `json:"name" doc:"The token name the app asked for. The app chose it: nothing verifies it."`
}

func startDeviceAuth(ctx context.Context, in *struct{ Body DeviceAuthStartBody }) (*out[DeviceAuthStarted], error) {
	c := api.Gin(ctx)
	db := c.MustGet("db").(*gorm.DB)
	now := middleware.RequestNow(c).UTC()

	// Expired requests are removed here, so the table needs no cleanup job.
	if err := db.Where("expires_at <= ?", now).Delete(&models.DeviceAuthRequest{}).Error; err != nil {
		return nil, apperrors.ErrDatabase("delete").WithError(err)
	}

	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, apperrors.ErrInternal("code generation failed")
	}
	deviceCode := base64.RawURLEncoding.EncodeToString(secret)
	userCode := make([]byte, userCodeLength)
	for i := range userCode {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(userCodeAlphabet))))
		if err != nil {
			return nil, apperrors.ErrInternal("code generation failed")
		}
		userCode[i] = userCodeAlphabet[n.Int64()]
	}

	req := models.DeviceAuthRequest{
		CreatedAt: now, ExpiresAt: now.Add(deviceAuthLifetime),
		DeviceCodeHash: hashDeviceCode(deviceCode), UserCode: string(userCode),
		Name: in.Body.Name, Status: models.DeviceAuthPending,
	}
	if err := db.Create(&req).Error; err != nil {
		return nil, apperrors.ErrDatabase("insert").WithError(err)
	}

	shown := string(userCode[:userCodeLength/2]) + "-" + string(userCode[userCodeLength/2:])
	page := publicBaseURL(c) + DeviceAuthPath
	return respond(DeviceAuthStarted{
		DeviceCode: deviceCode, UserCode: shown,
		VerificationURI: page, VerificationURIComplete: page + "?user_code=" + url.QueryEscape(shown),
		ExpiresIn: int(deviceAuthLifetime.Seconds()), Interval: int(deviceAuthInterval.Seconds()),
	}), nil
}

func pollDeviceAuth(ctx context.Context, in *struct{ Body DeviceAuthPollBody }) (*out[DeviceAuthToken], error) {
	c := api.Gin(ctx)
	db := c.MustGet("db").(*gorm.DB)
	now := middleware.RequestNow(c).UTC()

	// An unknown, used and expired code get the same answer.
	expired := deviceAuthError("expired_token", "The sign-in request has expired or was already used. Start a new one.")
	var req models.DeviceAuthRequest
	if err := db.Where("device_code_hash = ?", hashDeviceCode(in.Body.DeviceCode)).First(&req).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, expired
		}
		return nil, apperrors.ErrDatabase("query").WithError(err)
	}
	if !now.Before(req.ExpiresAt) {
		return nil, expired
	}
	if req.LastPolledAt != nil && now.Sub(*req.LastPolledAt) < deviceAuthInterval {
		return nil, deviceAuthError("slow_down", fmt.Sprintf("Polling too fast. Wait at least %d seconds between polls.", int(deviceAuthInterval.Seconds())))
	}
	if err := db.Model(&req).Update("last_polled_at", now).Error; err != nil {
		return nil, apperrors.ErrDatabase("update").WithError(err)
	}

	switch req.Status {
	case models.DeviceAuthPending:
		return nil, deviceAuthError("authorization_pending", "The user has not approved the sign-in yet.")
	case models.DeviceAuthDenied:
		return nil, deviceAuthError("access_denied", "The user denied the sign-in.")
	}

	// Approved. The token is created only now, so its plaintext goes straight into this
	// response and is never stored. Deleting the request in the same transaction makes it
	// single use: of two polls racing here, one deletes nothing and gets expired_token.
	var token *ApiTokenCreated
	err := db.Transaction(func(tx *gorm.DB) error {
		claim := tx.Where("id = ? AND status = ?", req.ID, models.DeviceAuthApproved).Delete(&models.DeviceAuthRequest{})
		if claim.Error != nil {
			return apperrors.ErrDatabase("delete").WithError(claim.Error)
		}
		if claim.RowsAffected == 0 || req.UserID == nil {
			return expired
		}
		created, appErr := newAPIToken(tx, *req.UserID, req.Name)
		if appErr != nil {
			return appErr
		}
		token = created
		return nil
	})
	if err != nil {
		return nil, err
	}
	return respond(DeviceAuthToken{ID: token.ID, Name: token.Name, CreatedAt: token.CreatedAt, Token: token.Token}), nil
}

func getDeviceAuthRequest(ctx context.Context, in *struct {
	UserCode string `query:"user_code" required:"true" maxLength:"50"`
}) (*out[DeviceAuthPending], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	var req models.DeviceAuthRequest
	if err := pendingDeviceAuth(r, in.UserCode).First(&req).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrNotFound("Sign-in request")
		}
		return nil, apperrors.ErrDatabase("query").WithError(err)
	}
	return respond(DeviceAuthPending{Name: req.Name}), nil
}

func approveDeviceAuth(ctx context.Context, in *struct{ Body DeviceAuthUserCodeBody }) (*out[MessageBody], error) {
	// Approving hands out a new API token: not something a token may do for itself.
	if r, err := requestOf(ctx); err == nil && r.c.GetBool("isAPIToken") {
		return nil, apperrors.ErrForbidden("A sign-in is approved in the web app, not with an API token")
	}
	return decideDeviceAuth(ctx, in.Body.UserCode, models.DeviceAuthApproved, "Sign-in approved")
}

func denyDeviceAuth(ctx context.Context, in *struct{ Body DeviceAuthUserCodeBody }) (*out[MessageBody], error) {
	return decideDeviceAuth(ctx, in.Body.UserCode, models.DeviceAuthDenied, "Sign-in denied")
}

// decideDeviceAuth settles a pending request as the signed-in user. A request can be
// decided once: afterwards it is no longer pending and answers 404.
func decideDeviceAuth(ctx context.Context, userCode, status, message string) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	decided := pendingDeviceAuth(r, userCode).Model(&models.DeviceAuthRequest{}).
		Updates(map[string]any{"status": status, "user_id": r.userID})
	if decided.Error != nil {
		return nil, apperrors.ErrDatabase("update").WithError(decided.Error)
	}
	if decided.RowsAffected == 0 {
		return nil, apperrors.ErrNotFound("Sign-in request")
	}
	return respond(MessageBody{Message: message}), nil
}

// pendingDeviceAuth selects the request with the user code, if it is still open. Users
// type the code, so case and separators do not matter.
func pendingDeviceAuth(r request, userCode string) *gorm.DB {
	code := strings.Map(func(ch rune) rune {
		if ch >= 'a' && ch <= 'z' {
			ch -= 'a' - 'A'
		}
		if ch < 'A' || ch > 'Z' {
			return -1
		}
		return ch
	}, userCode)
	return r.db.Where("user_code = ? AND status = ? AND expires_at > ?", code, models.DeviceAuthPending, middleware.RequestNow(r.c).UTC())
}

func hashDeviceCode(code string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(code)))
}

// deviceAuthError is a poll outcome with an RFC 8628 error code; the RFC answers them all with 400.
func deviceAuthError(code, message string) *apperrors.AppError {
	return apperrors.NewError(code, message, http.StatusBadRequest)
}

// publicBaseURL is the origin users reach the app at: FRONTEND_URL, which the OIDC
// redirect URL is built from too. Left at "*" (development), it is the origin of the
// request, as the reverse proxy forwards it.
func publicBaseURL(c *gin.Context) string {
	if base := currentConfig(c).FrontendURL; base != "" && base != "*" {
		return strings.TrimRight(base, "/")
	}
	scheme := "http"
	if c.Request.TLS != nil || strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + c.Request.Host
}
