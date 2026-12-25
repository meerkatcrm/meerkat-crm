package controllers

import (
	"errors"
	"meerkat/clock"
	"net/http"
	"strings"
	"time"

	"meerkat/config"
	apperrors "meerkat/errors"
	"meerkat/logger"
	"meerkat/middleware"
	"meerkat/models"
	"meerkat/services"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

// passwordResetCooldown limits how often one account can be sent a reset email.
const passwordResetCooldown = time.Minute

// passwordResetSlots limits concurrent background reset work, each of which may wait on the mail provider.
var passwordResetSlots = make(chan struct{}, 10)

func RegisterUser(cfg *config.Config) gin.HandlerFunc {
	return func(context *gin.Context) {
		if !cfg.RegistrationEnabled() {
			context.JSON(http.StatusForbidden, gin.H{"error": gin.H{
				"code":    "registration_disabled",
				"message": "Registration is disabled.",
			}})
			return
		}

		// Get validated registration input from middleware
		// Uses UserRegistrationInput DTO which intentionally excludes IsAdmin to prevent mass assignment
		input, err := middleware.GetValidated[models.UserRegistrationInput](context)
		if err != nil {
			apperrors.AbortWithError(context, err)
			return
		}

		hashedPassword, hashErr := services.HashPassword(input.Password)
		if hashErr != nil {
			if errors.Is(hashErr, services.ErrPasswordTooLong) {
				apperrors.AbortWithError(context, apperrors.ErrValidation(hashErr.Error()))
			} else {
				apperrors.AbortWithError(context, apperrors.ErrInternal("Could not hash password").WithError(hashErr))
			}
			return
		}

		db := context.MustGet("db").(*gorm.DB)

		user := models.User{
			Username: strings.ToLower(input.Username),
			Email:    strings.ToLower(input.Email),
			Password: hashedPassword,
			Language: input.Language,
		}

		var createErr error
		txErr := db.Transaction(func(tx *gorm.DB) error {
			if createErr = tx.Create(&user).Error; createErr != nil {
				return createErr
			}
			// The first user is the admin. Decided after the insert and by id, in
			// one statement: counting the users first let two registrations that
			// raced on a new instance both find none and both become admin, and a
			// count that failed read as none.
			return tx.Exec(`UPDATE users SET is_admin = 1 WHERE id = ? AND NOT EXISTS
				(SELECT 1 FROM users other WHERE other.id < ? AND other.deleted_at IS NULL)`, user.ID, user.ID).Error
		})
		if createErr != nil {
			apperrors.AbortWithError(context, apperrors.ErrAlreadyExists("User").WithDetails("email", user.Email))
			return
		}
		if txErr != nil {
			apperrors.AbortWithError(context, apperrors.ErrDatabase("create user").WithError(txErr))
			return
		}

		context.JSON(http.StatusCreated, gin.H{"message": "User registered successfully"})
	}
}

// accountLockedError is the 429 for a login that is locked out after repeated failures. The
// rate limiter counts the lockout on the wall clock, so its end is on the wall clock too.
func accountLockedError(retryAfterSecs int) *apperrors.AppError {
	return apperrors.NewError(apperrors.ErrCodeRateLimitExceeded, "Too many failed login attempts. Please try again later.", http.StatusTooManyRequests).
		WithDetails("retry_after", retryAfterSecs).
		WithDetails("retry_after_at", clock.Real().Now().Add(time.Duration(retryAfterSecs)*time.Second).Format(time.RFC3339))
}

// LoginInput represents the DTO for login requests
type LoginInput struct {
	Identifier string `json:"identifier"` // Can be username or email
	Email      string `json:"email"`      // Legacy field for backward compatibility
	Password   string `json:"password"`
}

// errPasswordLoginDisabled answers password sign-in and reset on an SSO-only instance.
func errPasswordLoginDisabled() *apperrors.AppError {
	return apperrors.NewError("password_login_disabled", "Password sign-in is disabled. Sign in with SSO.", http.StatusForbidden)
}

func LoginUser(context *gin.Context, cfg *config.Config) {
	if !cfg.PasswordLoginEnabled() {
		apperrors.AbortWithError(context, errPasswordLoginDisabled())
		return
	}

	var input LoginInput
	var foundUser models.User

	err := context.ShouldBindJSON(&input)
	if err != nil {
		apperrors.AbortWithError(context, apperrors.ErrInvalidInput("", err.Error()))
		return
	}

	// Support both "identifier" and legacy "email" field
	identifier := input.Identifier
	if identifier == "" {
		identifier = input.Email
	}

	if identifier == "" {
		apperrors.AbortWithError(context, apperrors.ErrMissingField("identifier"))
		return
	}

	// Normalize to lowercase for case-insensitive matching
	identifier = strings.ToLower(identifier)

	if input.Password == "" {
		apperrors.AbortWithError(context, apperrors.ErrMissingField("password"))
		return
	}

	// Check per-account rate limiting before attempting authentication
	accountLimiter := middleware.GetAccountRateLimiter()
	lockoutKey := middleware.AccountKey(identifier, context.ClientIP())
	if isLocked, remainingSecs := accountLimiter.IsLocked(lockoutKey); isLocked {
		apperrors.AbortWithError(context, accountLockedError(remainingSecs))
		return
	}

	db := context.MustGet("db").(*gorm.DB)

	// Check if identifier contains @ to determine if it's an email or username
	var query *gorm.DB
	if strings.Contains(identifier, "@") {
		query = db.Where("email = ?", identifier)
	} else {
		query = db.Where("username = ?", identifier)
	}

	if err := query.First(&foundUser).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// Burn the same bcrypt cost as a real comparison to not reveal if an account exists
			models.BurnPasswordCheck(input.Password)
			// Count and lock as for a real account: an answer that differs would
			// tell which identifiers have one.
			if isLocked, lockoutSecs := accountLimiter.RecordFailedAttempt(lockoutKey); isLocked {
				apperrors.AbortWithError(context, accountLockedError(lockoutSecs))
				return
			}
			apperrors.AbortWithError(context, apperrors.ErrInvalidCredentials())
		} else {
			apperrors.AbortWithError(context, apperrors.ErrDatabase("Failed to query user").WithError(err))
		}
		return
	}

	// Compare the hashed password
	if err := foundUser.CheckPassword(input.Password); err != nil {
		// Record failed attempt for password mismatch
		isLocked, lockoutSecs := accountLimiter.RecordFailedAttempt(lockoutKey)
		if isLocked {
			apperrors.AbortWithError(context, accountLockedError(lockoutSecs))
			return
		}
		apperrors.AbortWithError(context, apperrors.ErrInvalidCredentials())
		return
	}

	// Successful login - clear any failed attempt tracking
	accountLimiter.RecordSuccessfulLogin(lockoutKey)

	// Create JWT token
	tokenString, err := services.GenerateToken(foundUser, cfg, middleware.RequestNow(context))
	if err != nil {
		apperrors.AbortWithError(context, apperrors.ErrInternal("Could not generate token").WithError(err))
		return
	}

	middleware.SetAuthCookie(context, cfg, tokenString, time.Duration(cfg.JWTExpiryHours)*time.Hour)

	// Return user preferences (token is now in httpOnly cookie)
	context.JSON(http.StatusOK, gin.H{
		"language":    foundUser.Language,
		"date_format": foundUser.DateFormat,
	})
}

// LogoutUser clears the auth cookie to log out the user
func LogoutUser(context *gin.Context, cfg *config.Config) {
	context.SetSameSite(http.SameSiteLaxMode)
	context.SetCookie(
		"auth_token",     // name
		"",               // value (empty)
		-1,               // maxAge -1 = delete cookie
		"/",              // path
		cfg.CookieDomain, // domain
		cfg.CookieSecure, // secure
		true,             // httpOnly
	)
	context.JSON(http.StatusOK, gin.H{"message": "Logged out successfully"})
}

// CheckPasswordStrength evaluates password strength without registration
func CheckPasswordStrength(context *gin.Context) {
	var request struct {
		Password string `json:"password" binding:"required"`
	}

	if err := context.ShouldBindJSON(&request); err != nil {
		apperrors.AbortWithError(context, apperrors.ErrMissingField("password"))
		return
	}

	strength := middleware.EvaluatePasswordStrength(request.Password)
	context.JSON(http.StatusOK, strength)
}

// RequestPasswordReset generates a reset token and sends instructions to the user.
func RequestPasswordReset(context *gin.Context, cfg *config.Config) {
	// Check if demo mode is enabled - password changes are disabled in demo
	if cfg.DemoMode {
		apperrors.AbortWithError(context, apperrors.ErrForbidden("Password changes are disabled in demo mode"))
		return
	}
	if !cfg.PasswordLoginEnabled() {
		apperrors.AbortWithError(context, errPasswordLoginDisabled())
		return
	}

	log := logger.FromContext(context)

	input, appErr := middleware.GetValidated[models.PasswordResetRequestInput](context)
	if appErr != nil {
		apperrors.AbortWithError(context, appErr)
		return
	}

	// Normalize email to lowercase for case-insensitive matching
	email := strings.ToLower(input.Email)

	db := context.MustGet("db").(*gorm.DB)

	// Everything after this point runs in the background: known and unknown addresses must get
	// the same response in the same time, including when the lookup or the mail provider fails.
	select {
	case passwordResetSlots <- struct{}{}:
		clk := middleware.RequestClock(context)
		go func() {
			defer func() { <-passwordResetSlots }()
			processPasswordResetRequest(db, cfg, log, email, clk)
		}()
	default:
		log.Warn().Msg("Password reset request dropped: too many in progress")
	}

	context.JSON(http.StatusOK, gin.H{"message": "If an account exists, password reset instructions were sent"})
}

// processPasswordResetRequest stores a new reset token and emails it. Failures are only logged,
// since the caller has already been answered.
func processPasswordResetRequest(db *gorm.DB, cfg *config.Config, log *zerolog.Logger, email string, clk clock.Clock) {
	// This runs outside Gin's recovery middleware, so a panic would take the server down.
	defer func() {
		if r := recover(); r != nil {
			log.Error().Interface("panic", r).Msg("Panic while processing password reset request")
		}
	}()

	var user models.User
	if err := db.Where("email = ?", email).First(&user).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			log.Error().Err(err).Msg("Failed to lookup user for password reset")
		}
		return
	}

	now := clk.Now()
	if user.PasswordResetRequestedAt != nil && now.Sub(*user.PasswordResetRequestedAt) < passwordResetCooldown {
		log.Info().Uint("user_id", user.ID).Msg("Password reset request ignored during cooldown")
		return
	}

	token, hash, err := services.GeneratePasswordResetToken()
	if err != nil {
		log.Error().Err(err).Msg("Failed to generate password reset token")
		return
	}

	if err := db.Model(&models.User{}).Where("id = ?", user.ID).Updates(map[string]any{
		"password_reset_token_hash":   hash,
		"password_reset_expires_at":   services.PasswordResetExpiry(now),
		"password_reset_requested_at": now,
	}).Error; err != nil {
		log.Error().Err(err).Uint("user_id", user.ID).Msg("Failed to persist password reset token")
		return
	}

	if err := services.SendPasswordResetEmail(db, user.ID, user.Email, token, user.Language, cfg); err != nil {
		log.Error().Err(err).Uint("user_id", user.ID).Msg("Failed to queue password reset email")
		// Nothing was delivered, so a retry should not have to wait out the cooldown
		if err := db.Model(&models.User{}).Where("id = ?", user.ID).Update("password_reset_requested_at", nil).Error; err != nil {
			log.Error().Err(err).Uint("user_id", user.ID).Msg("Failed to clear password reset cooldown")
		}
	}
}

// ConfirmPasswordReset validates the token and updates the password.
func ConfirmPasswordReset(context *gin.Context) {
	// Check if demo mode is enabled - password changes are disabled in demo
	cfg := currentConfig(context)
	if cfg.DemoMode {
		apperrors.AbortWithError(context, apperrors.ErrForbidden("Password changes are disabled in demo mode"))
		return
	}
	if !cfg.PasswordLoginEnabled() {
		apperrors.AbortWithError(context, errPasswordLoginDisabled())
		return
	}

	log := logger.FromContext(context)

	input, appErr := middleware.GetValidated[models.PasswordResetConfirmInput](context)
	if appErr != nil {
		apperrors.AbortWithError(context, appErr)
		return
	}

	db := context.MustGet("db").(*gorm.DB)

	tokenHash := services.HashPasswordResetToken(input.Token)

	var user models.User
	if err := db.Where("password_reset_token_hash = ?", tokenHash).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			apperrors.AbortWithError(context, apperrors.ErrInvalidInput("token", "Password reset token is invalid or expired"))
			return
		}

		log.Error().Err(err).Msg("Failed to lookup password reset token")
		apperrors.AbortWithError(context, apperrors.ErrDatabase("query user").WithError(err))
		return
	}

	if user.PasswordResetExpiresAt == nil || middleware.RequestNow(context).After(*user.PasswordResetExpiresAt) {
		user.PasswordResetTokenHash = nil
		user.PasswordResetExpiresAt = nil
		user.PasswordResetRequestedAt = nil
		if err := db.Save(&user).Error; err != nil {
			log.Error().Err(err).Uint("user_id", user.ID).Msg("Failed to clear expired reset token")
		}
		apperrors.AbortWithError(context, apperrors.ErrInvalidInput("token", "Password reset token is invalid or expired"))
		return
	}

	hashedPassword, err := services.HashPassword(input.Password)
	if err != nil {
		if errors.Is(err, services.ErrPasswordTooLong) {
			apperrors.AbortWithError(context, apperrors.ErrValidation(err.Error()))
		} else {
			log.Error().Err(err).Msg("Failed to hash password during reset")
			apperrors.AbortWithError(context, apperrors.ErrInternal("Could not hash password").WithError(err))
		}
		return
	}

	user.Password = hashedPassword
	passwordChangedAt := middleware.RequestNow(context)
	user.PasswordChangedAt = &passwordChangedAt
	user.PasswordResetTokenHash = nil
	user.PasswordResetExpiresAt = nil
	user.PasswordResetRequestedAt = nil

	if err := db.Save(&user).Error; err != nil {
		log.Error().Err(err).Uint("user_id", user.ID).Msg("Failed to persist password reset")
		apperrors.AbortWithError(context, apperrors.ErrDatabase("update user").WithError(err))
		return
	}

	context.JSON(http.StatusOK, gin.H{"message": "Password reset successful"})
}
