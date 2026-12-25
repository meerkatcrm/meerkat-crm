package controllers

import (
	"context"
	"crypto/subtle"
	"errors"
	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/middleware"
	"net/http"

	"meerkat/config"
	"meerkat/logger"
	"meerkat/services"

	"github.com/danielgtaylor/huma/v2"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// RegisterAuthConfigOperations adds the operations that say how to sign in to a, which
// needs no login and has no sign-in rate limit: the login page asks on every load.
func RegisterAuthConfigOperations(a huma.API) {
	tags := []string{"auth"}
	api.Register(a, huma.Operation{
		OperationID: "get-auth-config", Method: http.MethodGet, Path: "/auth/config",
		Summary: "Which sign-in methods the server offers. Needs no authentication", Tags: tags,
	}, getAuthConfig)
	api.Register(a, huma.Operation{
		OperationID: "get-oidc-config", Method: http.MethodGet, Path: "/auth/oidc/config", Deprecated: true,
		Summary: "Whether single sign-on is offered. Needs no authentication", Tags: tags,
		Description: "Kept for existing clients: /auth/config says the same and more.",
	}, getOIDCConfig)
}

// AuthConfig is the sign-in methods the server offers.
type AuthConfig struct {
	OIDCEnabled          bool   `json:"oidc_enabled" doc:"Single sign-on is offered"`
	OIDCProviderName     string `json:"oidc_provider_name,omitempty" doc:"What to call the single sign-on provider; only with oidc_enabled"`
	PasswordLoginEnabled bool   `json:"password_login_enabled"`
	RegistrationEnabled  bool   `json:"registration_enabled" doc:"New accounts can be registered with a password"`
	DemoMode             bool   `json:"demo_mode,omitempty" doc:"Public demo instance: its login link may carry the demo account's password"`
}

// OIDCConfig says whether single sign-on is offered.
type OIDCConfig struct {
	Enabled      bool   `json:"enabled"`
	ProviderName string `json:"provider_name,omitempty" doc:"Only with enabled"`
}

// oidcProviderName is the provider's display name, empty without single sign-on.
func oidcProviderName(cfg config.Config) string {
	if !cfg.OIDC.Enabled {
		return ""
	}
	return services.ProviderName(cfg.OIDC.ProviderName, cfg.OIDC.ProviderURL)
}

func getAuthConfig(ctx context.Context, _ *struct{}) (*out[AuthConfig], error) {
	cfg := currentConfig(api.Gin(ctx))
	return respond(AuthConfig{
		OIDCEnabled: cfg.OIDC.Enabled, OIDCProviderName: oidcProviderName(cfg),
		PasswordLoginEnabled: cfg.PasswordLoginEnabled(), RegistrationEnabled: cfg.RegistrationEnabled(),
		DemoMode: cfg.DemoMode,
	}), nil
}

func getOIDCConfig(ctx context.Context, _ *struct{}) (*out[OIDCConfig], error) {
	cfg := currentConfig(api.Gin(ctx))
	return respond(OIDCConfig{Enabled: cfg.OIDC.Enabled, ProviderName: oidcProviderName(cfg)}), nil
}

// generates a random state and nonce, stores in cookies, then redirects the browser
func OIDCLoginHandler(provider *services.OIDCProvider, cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		state, err := services.GenerateStateToken()
		if err != nil {
			apperrors.AbortWithError(c, apperrors.ErrInternal("failed to generate state"))
			return
		}
		nonce, err := services.GenerateStateToken()
		if err != nil {
			apperrors.AbortWithError(c, apperrors.ErrInternal("failed to generate nonce"))
			return
		}

		c.SetSameSite(http.SameSiteLaxMode)
		c.SetCookie("oidc_state", state, 600, "/api/v1/auth/oidc/callback", cfg.CookieDomain, cfg.CookieSecure, true)
		c.SetCookie("oidc_nonce", nonce, 600, "/api/v1/auth/oidc/callback", cfg.CookieDomain, cfg.CookieSecure, true)

		c.Redirect(http.StatusFound, provider.BuildAuthURL(state, nonce))
	}
}

// handles the provider redirect (validates state, exchanges code, finds/creates user, sets the auth cookie, redirects to /).
func OIDCCallbackHandler(provider *services.OIDCProvider, cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		log := logger.FromContext(c)

		// Provider-side errors (e.g. user denied consent)
		if errParam := c.Query("error"); errParam != "" {
			c.Redirect(http.StatusFound, "/login?error=oidc_denied")
			return
		}

		// Retrieve and immediately clear the state and nonce cookies.
		stateCookie, err := c.Cookie("oidc_state")
		nonceCookie, nonceErr := c.Cookie("oidc_nonce")
		c.SetSameSite(http.SameSiteLaxMode)
		c.SetCookie("oidc_state", "", -1, "/api/v1/auth/oidc/callback", cfg.CookieDomain, cfg.CookieSecure, true)
		c.SetCookie("oidc_nonce", "", -1, "/api/v1/auth/oidc/callback", cfg.CookieDomain, cfg.CookieSecure, true)

		if err != nil || stateCookie == "" {
			log.Warn().Msg("OIDC callback: missing state cookie")
			c.Redirect(http.StatusFound, "/login?error=oidc_error")
			return
		}
		if nonceErr != nil || nonceCookie == "" {
			log.Warn().Msg("OIDC callback: missing nonce cookie")
			c.Redirect(http.StatusFound, "/login?error=oidc_error")
			return
		}

		stateParam := c.Query("state")
		if subtle.ConstantTimeCompare([]byte(stateCookie), []byte(stateParam)) != 1 {
			log.Warn().Msg("OIDC callback: state mismatch")
			c.Redirect(http.StatusFound, "/login?error=oidc_error")
			return
		}

		code := c.Query("code")
		if code == "" {
			log.Warn().Msg("OIDC callback: missing code")
			c.Redirect(http.StatusFound, "/login?error=oidc_error")
			return
		}

		idToken, oauthToken, err := provider.ExchangeAndVerify(c.Request.Context(), code)
		if err != nil {
			log.Error().Err(err).Msg("OIDC token exchange/verification failed")
			c.Redirect(http.StatusFound, "/login?error=oidc_error")
			return
		}

		if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(nonceCookie)) != 1 {
			log.Warn().Msg("OIDC callback: nonce mismatch")
			c.Redirect(http.StatusFound, "/login?error=oidc_error")
			return
		}

		claims, err := services.ExtractClaims(idToken, cfg.OIDC.ProviderURL)
		if err != nil {
			log.Error().Err(err).Msg("OIDC: failed to extract claims")
			c.Redirect(http.StatusFound, "/login?error=oidc_error")
			return
		}

		// some providers expose email/profile claims via the userinfo endpoint (Fallback)
		if claims.NeedsUserInfo() {
			if err := provider.EnrichFromUserInfo(c.Request.Context(), oauthToken, claims); err != nil {
				log.Warn().Err(err).Msg("OIDC: userinfo lookup failed, continuing with id_token claims only")
			}
		}

		db := c.MustGet("db").(*gorm.DB)

		user, err := services.FindOrProvisionUser(db, claims, cfg)
		if err != nil {
			if errors.Is(err, services.ErrOIDCUserNotFound) {
				c.Redirect(http.StatusFound, "/login?error=oidc_no_account")
				return
			}
			log.Error().Err(err).Msg("OIDC: failed to find or provision user")
			c.Redirect(http.StatusFound, "/login?error=oidc_error")
			return
		}

		tokenString, err := services.GenerateToken(*user, cfg, middleware.RequestNow(c))
		if err != nil {
			log.Error().Err(err).Uint("user_id", user.ID).Msg("OIDC: failed to generate JWT")
			c.Redirect(http.StatusFound, "/login?error=oidc_error")
			return
		}

		maxAge := cfg.JWTExpiryHours * 3600
		c.SetSameSite(http.SameSiteLaxMode)
		c.SetCookie("auth_token", tokenString, maxAge, "/", cfg.CookieDomain, cfg.CookieSecure, true)

		c.Redirect(http.StatusFound, "/")
	}
}
