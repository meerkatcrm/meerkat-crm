package middleware

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"meerkat/config"
	apperrors "meerkat/errors"
	"meerkat/logger"
	"meerkat/models"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v4"
	"gorm.io/gorm"
)

// APITokenPrefix starts every API token, which tells one apart from a JWT or a password.
const APITokenPrefix = "meerkat_"

// apiTokenTouchInterval bounds how often a token's last use is written, so a client that sends
// many requests in a row (a CardDAV sync) does not cause a write for each of them.
const apiTokenTouchInterval = time.Minute

// FindAPIToken returns the token with this plaintext value unless it is unknown or revoked.
// Whether its user still exists is for the caller to check.
func FindAPIToken(db *gorm.DB, plaintext string) (models.ApiToken, error) {
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(plaintext)))
	var apiToken models.ApiToken
	err := db.Where("token_hash = ? AND revoked_at IS NULL", hash).First(&apiToken).Error
	return apiToken, err
}

// TouchAPIToken records in the background that the token was used at now.
func TouchAPIToken(db *gorm.DB, apiToken models.ApiToken, now time.Time) {
	if apiToken.LastUsedAt != nil && now.Sub(*apiToken.LastUsedAt) < apiTokenTouchInterval {
		return
	}
	go func() {
		if err := db.Model(&models.ApiToken{}).Where("id = ?", apiToken.ID).Update("last_used_at", now).Error; err != nil {
			logger.Logger.Warn().Err(err).Uint("api_token_id", apiToken.ID).Msg("Failed to update api token last_used_at")
		}
	}()
}

func AuthMiddleware(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		var tokenString string
		fromCookie := false

		// First, try to get token from httpOnly cookie
		if cookie, err := c.Cookie("auth_token"); err == nil && cookie != "" {
			tokenString = cookie
			fromCookie = true
		} else {
			// Fall back to Authorization header (for API clients like CardDAV)
			authHeader := c.GetHeader("Authorization")
			if authHeader == "" {
				apperrors.AbortWithError(c, apperrors.ErrUnauthorized("Authorization token required"))
				return
			}

			// Check if Authorization header is formatted properly
			if !strings.HasPrefix(authHeader, "Bearer ") {
				apperrors.AbortWithError(c, apperrors.ErrUnauthorized("Authorization header must start with Bearer"))
				return
			}

			tokenString = strings.TrimPrefix(authHeader, "Bearer ")
		}

		if strings.HasPrefix(tokenString, APITokenPrefix) {
			db := c.MustGet("db").(*gorm.DB)
			apiToken, err := FindAPIToken(db, tokenString)
			if err != nil {
				apperrors.AbortWithError(c, apperrors.ErrTokenInvalid())
				return
			}
			// Tokens of users deleted before tokens were removed with the account still exist
			if !requireExistingUser(c, db, apiToken.UserID) {
				return
			}
			c.Set("userID", apiToken.UserID)
			c.Set("isAPIToken", true)
			TouchAPIToken(db, apiToken, RequestNow(c))
			c.Next()
			return
		}

		token, err := jwt.Parse(tokenString, func(token *jwt.Token) (any, error) {
			if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
				return nil, fmt.Errorf("unexpected signing method")
			}
			return []byte(cfg.JWTSecretKey), nil
		})

		if err != nil {
			if errors.Is(err, jwt.ErrTokenExpired) {
				apperrors.AbortWithError(c, apperrors.ErrTokenExpired())
				return
			}
			if errors.Is(err, jwt.ErrTokenMalformed) {
				apperrors.AbortWithError(c, apperrors.ErrTokenInvalid())
				return
			}
			if errors.Is(err, jwt.ErrSignatureInvalid) {
				apperrors.AbortWithError(c, apperrors.ErrTokenInvalid())
				return
			}
			apperrors.AbortWithError(c, apperrors.ErrTokenInvalid())
			return
		}

		if !token.Valid {
			apperrors.AbortWithError(c, apperrors.ErrTokenInvalid())
			return
		}

		if claims, ok := token.Claims.(jwt.MapClaims); ok && token.Valid {
			if username, exists := claims["username"].(string); exists {
				c.Set("username", username)
			}

			if idValue, exists := claims["user_id"]; exists {
				switch v := idValue.(type) {
				case float64:
					c.Set("userID", uint(v))
				case int:
					c.Set("userID", uint(v))
				case uint:
					c.Set("userID", v)
				default:
					apperrors.AbortWithError(c, apperrors.ErrTokenInvalid())
					return
				}
			} else {
				apperrors.AbortWithError(c, apperrors.ErrTokenInvalid())
				return
			}
		}

		// A valid signature says nothing about whether the account still exists,
		// or whether its password is still the one this session signed in with.
		id, ok := c.MustGet("userID").(uint)
		if !ok || !requireLiveSession(c, c.MustGet("db").(*gorm.DB), id, token.Claims.(jwt.MapClaims)) {
			return
		}

		if fromCookie {
			refreshCookie(c, cfg, token.Claims.(jwt.MapClaims))
		}

		c.Next()
	}
}

// requireExistingUser aborts the request unless the user exists. Only a missing user is a 401,
// because the frontend logs out on 401 and a database error should not end the session.
func requireExistingUser(c *gin.Context, db *gorm.DB, userID uint) bool {
	var user models.User
	err := db.Select("id").First(&user, userID).Error
	if err == nil {
		return true
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		apperrors.AbortWithError(c, apperrors.ErrTokenInvalid())
	} else {
		logger.Logger.Error().Err(err).Uint("user_id", userID).Msg("Failed to load user for authentication")
		apperrors.AbortWithError(c, apperrors.ErrInternal("Could not verify user"))
	}
	return false
}

// requireLiveSession aborts the request unless the user exists and has not changed
// the password since this session signed in. A password is changed or reset to shut
// out whoever else holds it, or holds a cookie signed in with it: such a session
// ends now, not when its token runs out days later. A token without auth_time
// (issued before that claim existed) counts as older than any change.
func requireLiveSession(c *gin.Context, db *gorm.DB, userID uint, claims jwt.MapClaims) bool {
	var user models.User
	err := db.Select("id", "password_changed_at").First(&user, userID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		apperrors.AbortWithError(c, apperrors.ErrTokenInvalid())
		return false
	}
	if err != nil {
		logger.Logger.Error().Err(err).Uint("user_id", userID).Msg("Failed to load user for authentication")
		apperrors.AbortWithError(c, apperrors.ErrInternal("Could not verify user"))
		return false
	}
	authTime, _ := claims["auth_time"].(float64)
	if user.PasswordChangedAt != nil && user.PasswordChangedAt.Unix() > int64(authTime) {
		apperrors.AbortWithError(c, apperrors.ErrTokenInvalid())
		return false
	}
	return true
}

// SetAuthCookie sets the session cookie.
func SetAuthCookie(c *gin.Context, cfg *config.Config, token string, lifetime time.Duration) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie("auth_token", token, int(lifetime.Seconds()), "/", cfg.CookieDomain, cfg.CookieSecure, true)
}

// RenewSessionAfterPasswordChange gives the request's own browser session a new
// cookie, signed in as of now: the change that ends every other session of the
// user must not end the one that made it. A request that came without the cookie
// (an API token) has no session to renew.
func RenewSessionAfterPasswordChange(c *gin.Context, cfg *config.Config, user models.User) {
	if cookie, err := c.Cookie("auth_token"); err != nil || cookie == "" {
		return
	}
	now := RequestNow(c)
	// Not before the change: the session check compares whole seconds.
	if user.PasswordChangedAt != nil && user.PasswordChangedAt.After(now) {
		now = *user.PasswordChangedAt
	}
	token, exp, err := signToken(user, cfg, now, now)
	if err != nil {
		logger.Logger.Warn().Err(err).Uint("user_id", user.ID).Msg("Failed to renew session after password change")
		return
	}
	SetAuthCookie(c, cfg, token, exp.Sub(now))
}

// refreshCookie re-issues the auth cookie once less than half of its lifetime is left,
// so active users stay logged in (sliding session).
func refreshCookie(c *gin.Context, cfg *config.Config, claims jwt.MapClaims) {
	exp, ok := claims["exp"].(float64)
	authTime, hasAuthTime := claims["auth_time"].(float64)
	// Tokens without auth_time (issued before the cap existed) just run out.
	if !ok || !hasAuthTime {
		return
	}
	now := RequestNow(c)
	lifetime := time.Duration(cfg.JWTExpiryHours) * time.Hour
	if time.Unix(int64(exp), 0).Sub(now) > lifetime/2 {
		return
	}
	// At the session cap there is nothing left to extend, so spare the query and signing below.
	if time.Unix(int64(authTime), 0).Add(time.Duration(cfg.JWTMaxSessionHours)*time.Hour).Unix() <= int64(exp) {
		return
	}
	// Must run after the user_id claim has been validated and stored in the context.
	id, ok := c.MustGet("userID").(uint)
	if !ok {
		return
	}
	// Claims can't tell whether the session should still be alive: a password change
	// must end it at its current expiry instead of extending it.
	db := c.MustGet("db").(*gorm.DB)
	var user models.User
	if err := db.First(&user, id).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			logger.Logger.Warn().Err(err).Uint("user_id", id).Msg("Failed to load user for auth token refresh")
		}
		return
	}
	if user.PasswordChangedAt != nil && user.PasswordChangedAt.Unix() > int64(authTime) {
		return
	}
	tokenString, newExp, err := signToken(user, cfg, time.Unix(int64(authTime), 0), now)
	if err != nil {
		logger.Logger.Warn().Err(err).Uint("user_id", id).Msg("Failed to refresh auth token")
		return
	}
	SetAuthCookie(c, cfg, tokenString, newExp.Sub(now))
}

// GenerateToken signs a JWT for the user. Lives here (not in services) so the auth middleware can refresh tokens without an import cycle.
func GenerateToken(user models.User, cfg *config.Config, now time.Time) (string, error) {
	tokenString, _, err := signToken(user, cfg, now, now)
	return tokenString, err
}

// signToken signs a JWT whose expiry is capped at authTime (the original login) + JWT_MAX_SESSION_HOURS,
// so refreshes cannot extend a session forever. authTime is carried through refreshes as the auth_time claim.
func signToken(user models.User, cfg *config.Config, authTime, now time.Time) (string, time.Time, error) {
	if cfg.JWTSecretKey == "" {
		return "", time.Time{}, errors.New("JWT secret key is empty")
	}
	if cfg.JWTExpiryHours <= 0 {
		return "", time.Time{}, errors.New("JWT expiry hours is invalid")
	}

	exp := now.Add(time.Hour * time.Duration(cfg.JWTExpiryHours))
	if limit := authTime.Add(time.Hour * time.Duration(cfg.JWTMaxSessionHours)); limit.Before(exp) {
		exp = limit
	}

	// Note: is_admin is intentionally NOT included in the JWT (AdminMiddleware handles this)
	claims := jwt.MapClaims{
		"authorized": true,
		"username":   user.Username,
		"user_id":    user.ID,
		"auth_time":  authTime.Unix(),
		"exp":        exp.Unix(),
	}

	tokenString, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(cfg.JWTSecretKey))
	if err != nil {
		return "", time.Time{}, err
	}
	return tokenString, exp, nil
}
