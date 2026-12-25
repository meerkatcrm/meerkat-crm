package controllers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/models"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"gorm.io/gorm"
)

// RegisterApiTokenOperations adds the API token operations to a, the authenticated API.
func RegisterApiTokenOperations(a huma.API) {
	tags := []string{"api tokens"}
	api.Register(a, huma.Operation{
		OperationID: "list-api-tokens", Method: http.MethodGet, Path: "/api-tokens",
		Summary: "List the API tokens, the newest first, revoked ones included", Tags: tags,
	}, listApiTokens)
	api.Register(a, huma.Operation{
		OperationID: "create-api-token", Method: http.MethodPost, Path: "/api-tokens", DefaultStatus: http.StatusCreated,
		Summary: "Create an API token", Tags: tags,
		Description: "The answer is the only place the token itself appears: it is stored as a hash.",
	}, createApiToken)
	api.Register(a, huma.Operation{
		OperationID: "revoke-api-token", Method: http.MethodDelete, Path: "/api-tokens/{id}",
		Summary: "Revoke an API token, or delete a revoked one", Tags: tags,
		Description: "The token stops working and stays in the list, marked as revoked; repeating the call changes nothing. With purge=true a token that is already revoked is removed from the list for good.",
	}, revokeApiToken)
}

// ApiTokenBody is the request body that creates an API token.
type ApiTokenBody struct {
	api.AcceptUnknownFields
	Name string `json:"name" validate:"required,min=1,max=100" maxLength:"100" doc:"What the token is for"`
}

func (b *ApiTokenBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, b)
}

// ApiToken is a token for the API, without the token itself.
type ApiToken struct {
	ID         uint       `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at" nullable:"true"`
	RevokedAt  *time.Time `json:"revoked_at" nullable:"true" doc:"Set once the token is revoked"`
}

func toApiToken(t models.ApiToken) ApiToken {
	return ApiToken{ID: t.ID, Name: t.Name, CreatedAt: t.CreatedAt, LastUsedAt: t.LastUsedAt, RevokedAt: t.RevokedAt}
}

// ApiTokenCreated is a new API token with the token itself, which is shown only once.
type ApiTokenCreated struct {
	ID         uint       `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at" nullable:"true"`
	RevokedAt  *time.Time `json:"revoked_at" nullable:"true"`
	Token      string     `json:"token" doc:"The token: send it as Authorization: Bearer"`
}

// ApiTokenList is the caller's API tokens.
type ApiTokenList struct {
	Tokens []ApiToken `json:"tokens" nullable:"false"`
}

func listApiTokens(ctx context.Context, _ *struct{}) (*out[ApiTokenList], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	var tokens []models.ApiToken
	if err := r.db.Where("user_id = ?", r.userID).Order("created_at DESC").Find(&tokens).Error; err != nil {
		return nil, apperrors.ErrDatabase("query").WithError(err)
	}
	return respond(ApiTokenList{Tokens: mapSlice(tokens, toApiToken)}), nil
}

func createApiToken(ctx context.Context, in *struct{ Body ApiTokenBody }) (*out[ApiTokenCreated], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	// A leaked token that could make more would outlive its own revocation.
	if r.c.GetBool("isAPIToken") {
		return nil, apperrors.ErrForbidden("API tokens are created in the web app, not with an API token")
	}
	created, appErr := newAPIToken(r.db, r.userID, in.Body.Name)
	if appErr != nil {
		return nil, appErr
	}
	return respond(*created), nil
}

// newAPIToken stores a new API token for the user and returns it with its plaintext,
// which exists only in this return value.
func newAPIToken(db *gorm.DB, userID uint, name string) (*ApiTokenCreated, *apperrors.AppError) {
	// Generate 32 random bytes → base64url → prepend "meerkat_"
	rawBytes := make([]byte, 32)
	if _, err := rand.Read(rawBytes); err != nil {
		return nil, apperrors.ErrInternal("token generation failed")
	}
	plaintext := "meerkat_" + base64.RawURLEncoding.EncodeToString(rawBytes)

	token := models.ApiToken{UserID: userID, Name: name, TokenHash: fmt.Sprintf("%x", sha256.Sum256([]byte(plaintext)))}
	if err := db.Create(&token).Error; err != nil {
		return nil, apperrors.ErrDatabase("insert").WithError(err)
	}
	return &ApiTokenCreated{
		ID: token.ID, Name: token.Name, CreatedAt: token.CreatedAt,
		LastUsedAt: token.LastUsedAt, RevokedAt: token.RevokedAt, Token: plaintext,
	}, nil
}

type revokeApiTokenInput struct {
	ID    uint `path:"id" minimum:"1"`
	Purge bool `query:"purge" doc:"Remove a revoked token from the list for good. Refused for a token that still works"`
}

func revokeApiToken(ctx context.Context, in *revokeApiTokenInput) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	token, appErr := loadOwned[models.ApiToken](r.db, r.userID, in.ID, "API token")
	if appErr != nil {
		return nil, appErr
	}
	if in.Purge {
		// Deleting is asked for by name, so that repeating a revoke stays harmless.
		if token.RevokedAt == nil {
			return nil, apperrors.ErrConflict("Revoke the token before deleting it")
		}
		// Not a soft delete: the row has no use left, and nothing should keep the hash.
		if err := r.db.Unscoped().Delete(&token).Error; err != nil {
			return nil, apperrors.ErrDatabase("delete").WithError(err)
		}
		return respond(MessageBody{Message: "Token deleted successfully"}), nil
	}
	if token.RevokedAt != nil {
		return respond(MessageBody{Message: "Token revoked successfully"}), nil
	}
	if err := r.db.Model(&token).Update("revoked_at", r.clock().Now()).Error; err != nil {
		return nil, apperrors.ErrDatabase("update").WithError(err)
	}
	return respond(MessageBody{Message: "Token revoked successfully"}), nil
}
