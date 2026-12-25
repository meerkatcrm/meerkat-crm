package carddav

import (
	"meerkat/logger"
	"meerkat/middleware"
	"meerkat/models"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// BasicAuthMiddleware provides HTTP Basic Authentication for CardDAV
// It supports both username and email as the login identifier, and the account password or
// one of the account's API tokens as the password
// Includes account-based rate limiting to prevent brute force attacks
func BasicAuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		username, password, ok := c.Request.BasicAuth()
		if !ok {
			c.Header("WWW-Authenticate", `Basic realm="CardDAV"`)
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}

		// Normalize identifier for consistent rate limiting
		identifier := strings.ToLower(username)
		lockoutKey := middleware.AccountKey(identifier, c.ClientIP())

		// Check per-account rate limiting before attempting authentication
		accountLimiter := middleware.GetAccountRateLimiter()
		if isLocked, remainingSecs := accountLimiter.IsLocked(lockoutKey); isLocked {
			logger.Warn().
				Str("identifier", identifier).
				Str("ip", c.ClientIP()).
				Int("retry_after", remainingSecs).
				Msg("CardDAV auth blocked: account temporarily locked")
			c.Header("WWW-Authenticate", `Basic realm="CardDAV"`)
			c.Header("Retry-After", strconv.Itoa(remainingSecs))
			c.AbortWithStatus(http.StatusTooManyRequests)
			return
		}

		db := c.MustGet("db").(*gorm.DB)
		var user models.User

		// Try to find user by username or email
		found := db.Where("username = ? OR email = ?", identifier, identifier).First(&user).Error == nil

		// An API token of the account is accepted in place of the password, which accounts
		// created through SSO do not have. The token is looked up whether or not the account
		// exists, and every failure below still costs one bcrypt comparison, so the response
		// time does not reveal if an account exists.
		var apiToken models.ApiToken
		viaToken := false
		if strings.HasPrefix(password, middleware.APITokenPrefix) {
			var err error
			apiToken, err = middleware.FindAPIToken(db, password)
			viaToken = err == nil && found && apiToken.UserID == user.ID
		}

		authenticated := viaToken
		if !authenticated {
			if found {
				authenticated = user.CheckPassword(password) == nil
			} else {
				models.BurnPasswordCheck(password)
			}
		}

		if !authenticated {
			// Counted for unknown accounts too, to prevent enumeration
			isLocked, remainingSecs := accountLimiter.RecordFailedAttempt(lockoutKey)
			logger.Warn().
				Str("identifier", identifier).
				Str("ip", c.ClientIP()).
				Bool("user_found", found).
				Bool("now_locked", isLocked).
				Msg("CardDAV auth failed: invalid credentials")
			c.Header("WWW-Authenticate", `Basic realm="CardDAV"`)
			if isLocked {
				c.Header("Retry-After", strconv.Itoa(remainingSecs))
				c.AbortWithStatus(http.StatusTooManyRequests)
			} else {
				c.AbortWithStatus(http.StatusUnauthorized)
			}
			return
		}

		if viaToken {
			middleware.TouchAPIToken(db, apiToken, middleware.RequestNow(c))
		}

		// Successful login - clear any failed attempt tracking
		accountLimiter.RecordSuccessfulLogin(lockoutKey)

		// Set user info in context for downstream handlers
		c.Set("userID", user.ID)
		c.Set("username", user.Username)
		c.Set("user", &user)

		c.Next()
	}
}
