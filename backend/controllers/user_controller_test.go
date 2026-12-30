package controllers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"meerkat/clock"
	"meerkat/config"
	"meerkat/middleware"
	"meerkat/models"
	"meerkat/services"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

const (
	strongPassword        = "CorrectHorseBattery42!"
	strongPasswordAlt     = "TrulySecurePassphrase99#"
	strongPasswordAnother = "UltraSafePassphrase88$"
)

func TestRegisterUser(t *testing.T) {
	_, router := setupRouter()
	cfg := &config.Config{}
	router.POST("/register", middleware.ValidateJSONMiddleware(&models.UserRegistrationInput{}), RegisterUser(cfg))

	// Create a new user using the registration DTO
	newUser := models.UserRegistrationInput{
		Username: "testuser",
		Email:    "testuser@example.com",
		Password: strongPassword,
	}

	jsonValue, _ := json.Marshal(newUser)
	req, _ := http.NewRequest("POST", "/register", bytes.NewBuffer(jsonValue))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusCreated, w.Code)

	var responseBody map[string]string
	json.Unmarshal(w.Body.Bytes(), &responseBody)
	assert.Equal(t, "User registered successfully", responseBody["message"])
}

func TestRegisterUser_InvalidInput(t *testing.T) {
	_, router := setupRouter()
	cfg := &config.Config{}
	router.POST("/register", middleware.ValidateJSONMiddleware(&models.UserRegistrationInput{}), RegisterUser(cfg))

	// Invalid input (no email)
	invalidUser := models.UserRegistrationInput{
		Username: "invaliduser",
		Password: strongPassword,
	}

	jsonValue, _ := json.Marshal(invalidUser)
	req, _ := http.NewRequest("POST", "/register", bytes.NewBuffer(jsonValue))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)

	var response map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &response)
	errorDetail := response["error"].(map[string]interface{})
	assert.Equal(t, "VALIDATION_ERROR", errorDetail["code"])
}

func TestLoginUser(t *testing.T) {
	config := config.Config{
		JWTSecretKey:   "mysecretkey",
		JWTExpiryHours: 24,
	}

	db, router := setupRouter()
	router.POST("/login", func(c *gin.Context) {
		LoginUser(c, &config)
	})

	// First, register a user to test login
	newUser := models.User{
		Username: "testuser",
		Email:    "testuser@example.com",
		Password: strongPassword,
	}
	hashedPassword, _ := services.HashPassword(newUser.Password)
	newUser.Password = hashedPassword
	db.Create(&newUser)

	// Now try to login with email
	loginData := map[string]string{
		"identifier": "testuser@example.com",
		"password":   strongPassword,
	}

	jsonValue, _ := json.Marshal(loginData)
	req, _ := http.NewRequest("POST", "/login", bytes.NewBuffer(jsonValue))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	var responseBody map[string]string
	json.Unmarshal(w.Body.Bytes(), &responseBody)
	assert.Contains(t, responseBody, "language")
	assert.Contains(t, responseBody, "date_format")
	assert.NotEmpty(t, w.Result().Cookies())
	var authCookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "auth_token" {
			authCookie = c
			break
		}
	}
	assert.NotNil(t, authCookie, "auth_token cookie should be set")
	assert.NotEmpty(t, authCookie.Value)
}

func TestLoginUser_WithUsername(t *testing.T) {
	config := config.Config{
		JWTSecretKey:   "mysecretkey",
		JWTExpiryHours: 24,
	}

	db, router := setupRouter()
	router.POST("/login", func(c *gin.Context) {
		LoginUser(c, &config)
	})

	// First, register a user to test login
	newUser := models.User{
		Username: "testuser",
		Email:    "testuser@example.com",
		Password: strongPassword,
	}
	hashedPassword, _ := services.HashPassword(newUser.Password)
	newUser.Password = hashedPassword
	db.Create(&newUser)

	// Now try to login with username
	loginData := map[string]string{
		"identifier": "testuser",
		"password":   strongPassword,
	}

	jsonValue, _ := json.Marshal(loginData)
	req, _ := http.NewRequest("POST", "/login", bytes.NewBuffer(jsonValue))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	var responseBody map[string]string
	json.Unmarshal(w.Body.Bytes(), &responseBody)
	assert.Contains(t, responseBody, "language")
	assert.Contains(t, responseBody, "date_format")
	var authCookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "auth_token" {
			authCookie = c
			break
		}
	}
	assert.NotNil(t, authCookie, "auth_token cookie should be set")
	assert.NotEmpty(t, authCookie.Value)
}

func TestLoginUser_LegacyEmailField(t *testing.T) {
	config := config.Config{
		JWTSecretKey:   "mysecretkey",
		JWTExpiryHours: 24,
	}

	db, router := setupRouter()
	router.POST("/login", func(c *gin.Context) {
		LoginUser(c, &config)
	})

	// First, register a user to test login
	newUser := models.User{
		Username: "testuser",
		Email:    "testuser@example.com",
		Password: strongPassword,
	}
	hashedPassword, _ := services.HashPassword(newUser.Password)
	newUser.Password = hashedPassword
	db.Create(&newUser)

	// Now try to login with legacy email field (backward compatibility)
	loginData := map[string]string{
		"email":    "testuser@example.com",
		"password": strongPassword,
	}

	jsonValue, _ := json.Marshal(loginData)
	req, _ := http.NewRequest("POST", "/login", bytes.NewBuffer(jsonValue))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	var responseBody map[string]string
	json.Unmarshal(w.Body.Bytes(), &responseBody)
	assert.Contains(t, responseBody, "language")
	assert.Contains(t, responseBody, "date_format")
	var authCookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "auth_token" {
			authCookie = c
			break
		}
	}
	assert.NotNil(t, authCookie, "auth_token cookie should be set")
	assert.NotEmpty(t, authCookie.Value)
}

func TestLoginUser_InvalidCredentials(t *testing.T) {
	config := config.Config{
		JWTSecretKey:   "mysecretkey",
		JWTExpiryHours: 24,
	}
	_, router := setupRouter()
	router.POST("/login", func(c *gin.Context) {
		LoginUser(c, &config)
	})
	// Try to login with unregistered user
	loginData := map[string]string{
		"identifier": "wronguser@example.com",
		"password":   "wrongpassword",
	}

	jsonValue, _ := json.Marshal(loginData)
	req, _ := http.NewRequest("POST", "/login", bytes.NewBuffer(jsonValue))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)

	var response map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &response)
	errorDetail := response["error"].(map[string]interface{})
	assert.Equal(t, "INVALID_CREDENTIALS", errorDetail["code"])
}

func TestLoginUser_InvalidInput(t *testing.T) {
	config := config.Config{
		JWTSecretKey: "mysecretkey",
	}
	_, router := setupRouter()
	router.POST("/login", func(c *gin.Context) {
		LoginUser(c, &config)
	})

	// Trying to login with invalid input (missing identifier)
	invalidData := map[string]string{
		"password": strongPassword,
	}

	jsonValue, _ := json.Marshal(invalidData)
	req, _ := http.NewRequest("POST", "/login", bytes.NewBuffer(jsonValue))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)

	var response map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &response)
	errorDetail := response["error"].(map[string]interface{})
	assert.Equal(t, "MISSING_FIELD", errorDetail["code"])
}

func TestRequestPasswordReset_QueuesEmail(t *testing.T) {
	defer services.StubEmailDelivery(func(func()) {})() // no real background send
	cfg := config.Config{FrontendURL: "http://localhost:3000", UseSMTP: true, SMTPHost: "127.0.0.1", SMTPPort: 1, SMTPFromEmail: "from@example.com"}
	db, router := setupRouter()
	hashed, _ := services.HashPassword(strongPassword)
	user := models.User{Username: "resetq", Email: "resetq@example.com", Password: hashed}
	db.Create(&user)
	router.POST("/password-reset/request", func(c *gin.Context) {
		c.Set("validated", &models.PasswordResetRequestInput{Email: "resetq@example.com"})
		RequestPasswordReset(c, &cfg)
	})
	req, _ := http.NewRequest("POST", "/password-reset/request", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code, "a down mail server must not fail the request: the outbox retries")
	// The request is answered first and processed in the background.
	var row models.EmailOutbox
	if assert.Eventually(t, func() bool {
		return db.Where("to_addr = ?", "resetq@example.com").First(&row).Error == nil
	}, 5*time.Second, 10*time.Millisecond) {
		assert.Equal(t, &user.ID, row.UserID)
		assert.NotEmpty(t, row.HTML)
		assert.NotNil(t, row.ExpiresAt, "a reset link is not sent after it expired")
	}
}

func TestRequestPasswordReset_Succeeds(t *testing.T) {
	cfg := config.Config{
		FrontendURL: "http://localhost:3000",
		UseResend:   false,
	}

	db, router := setupRouter()

	hashed, _ := services.HashPassword(strongPassword)
	user := models.User{
		Username: "resetuser",
		Email:    "reset@example.com",
		Password: hashed,
	}
	db.Create(&user)

	router.POST("/password-reset/request", func(c *gin.Context) {
		c.Set("validated", &models.PasswordResetRequestInput{Email: "reset@example.com"})
		RequestPasswordReset(c, &cfg)
	})

	req, _ := http.NewRequest("POST", "/password-reset/request", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	// The token is stored in the background, after the response
	var updated models.User
	assert.Eventually(t, func() bool {
		updated = models.User{}
		db.Where("email = ?", "reset@example.com").First(&updated)
		return updated.PasswordResetTokenHash != nil
	}, 2*time.Second, 10*time.Millisecond)
	if assert.NotNil(t, updated.PasswordResetTokenHash) {
		assert.NotEmpty(t, *updated.PasswordResetTokenHash)
	}
	if assert.NotNil(t, updated.PasswordResetExpiresAt) {
		assert.True(t, updated.PasswordResetExpiresAt.After(time.Now().Add(-time.Minute)))
	}
	if assert.NotNil(t, updated.PasswordResetRequestedAt) {
		assert.True(t, updated.PasswordResetRequestedAt.After(time.Now().Add(-time.Minute)))
	}
}

func TestConfirmPasswordReset_Succeeds(t *testing.T) {
	db, router := setupRouter()

	initialPassword, _ := services.HashPassword(strongPassword)
	token, tokenHash, _ := services.GeneratePasswordResetToken()
	expires := services.PasswordResetExpiry(time.Now())
	requested := time.Now()

	user := models.User{
		Username:                 "confirmuser",
		Email:                    "confirm@example.com",
		Password:                 initialPassword,
		PasswordResetTokenHash:   &tokenHash,
		PasswordResetExpiresAt:   &expires,
		PasswordResetRequestedAt: &requested,
	}
	db.Create(&user)

	router.POST("/password-reset/confirm", func(c *gin.Context) {
		c.Set("validated", &models.PasswordResetConfirmInput{Token: token, Password: strongPasswordAlt})
		ConfirmPasswordReset(c)
	})

	req, _ := http.NewRequest("POST", "/password-reset/confirm", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var updated models.User
	db.Where("email = ?", "confirm@example.com").First(&updated)
	assert.Nil(t, updated.PasswordResetTokenHash)
	assert.Nil(t, updated.PasswordResetExpiresAt)
	assert.Nil(t, updated.PasswordResetRequestedAt)
	assert.NoError(t, bcrypt.CompareHashAndPassword([]byte(updated.Password), []byte(strongPasswordAlt)))
	assert.NotNil(t, updated.PasswordChangedAt)
}

func TestChangePassword_Succeeds(t *testing.T) {
	db, _ := setupRouter()

	initialPassword, _ := services.HashPassword(strongPassword)
	user := models.User{
		Username: "changeme",
		Email:    "change@example.com",
		Password: initialPassword,
	}
	db.Create(&user)

	router := routerAs(db, user.ID, config.Config{})
	mountContacts(router)

	w := doJSON(t, router, http.MethodPost, "/users/change-password", ChangePasswordBody{CurrentPassword: strongPassword, NewPassword: strongPasswordAnother})
	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var updated models.User
	db.Where("username = ?", "changeme").First(&updated)
	assert.NoError(t, bcrypt.CompareHashAndPassword([]byte(updated.Password), []byte(strongPasswordAnother)))
	assert.NotNil(t, updated.PasswordChangedAt)
	assert.Nil(t, updated.PasswordResetTokenHash)
	assert.Nil(t, updated.PasswordResetExpiresAt)
	assert.Nil(t, updated.PasswordResetRequestedAt)
}

func TestUpdateLanguage_Chinese(t *testing.T) {
	db, _ := setupRouter()

	user := models.User{Username: "polyglot", Email: "polyglot@example.com", Password: "x"}
	db.Create(&user)

	router := routerAs(db, user.ID, config.Config{})
	mountContacts(router)

	body, _ := json.Marshal(map[string]string{"language": "zh"})
	req, _ := http.NewRequest("PATCH", "/users/language", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var updated models.User
	db.Where("username = ?", "polyglot").First(&updated)
	assert.Equal(t, "zh", updated.Language)
}

func TestCardDAVCircleFilter(t *testing.T) {
	_, router := setupRouter()
	mountContacts(router)

	get := func() string {
		req, _ := http.NewRequest("GET", "/users/carddav-circle-filter", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
		return w.Body.String()
	}
	patch := func(jsonBody string) int {
		req, _ := http.NewRequest("PATCH", "/users/carddav-circle-filter", bytes.NewBufferString(jsonBody))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w.Code
	}

	// Never configured -> everything syncs.
	assert.JSONEq(t, `{"mode":"all","circles":[]}`, get())

	// Circles are trimmed and deduplicated case-insensitively.
	assert.Equal(t, http.StatusOK, patch(`{"mode":"include","circles":["Family"," family ","Friends",""]}`))
	assert.JSONEq(t, `{"mode":"include","circles":["Family","Friends"]}`, get())

	// Saving the same filter again still succeeds.
	assert.Equal(t, http.StatusOK, patch(`{"mode":"include","circles":["Family","Friends"]}`))

	// A filter mode without circles and an unknown mode are rejected, leaving the setting alone.
	assert.Equal(t, http.StatusBadRequest, patch(`{"mode":"exclude","circles":[]}`))
	assert.Equal(t, http.StatusBadRequest, patch(`{"mode":"only","circles":["Family"]}`))
	// The circle list is capped at 200 entries; distinct names so only the cap can reject it.
	manyCircles := make([]string, 201)
	for i := range manyCircles {
		manyCircles[i] = fmt.Sprintf("Circle %d", i)
	}
	tooMany, _ := json.Marshal(CircleFilterBody{Mode: "include", Circles: manyCircles})
	assert.Equal(t, http.StatusBadRequest, patch(string(tooMany)))
	justEnough, _ := json.Marshal(CircleFilterBody{Mode: "include", Circles: manyCircles[:200]})
	assert.Equal(t, http.StatusOK, patch(string(justEnough)))
	assert.Equal(t, http.StatusOK, patch(`{"mode":"include","circles":["Family","Friends"]}`))
	assert.JSONEq(t, `{"mode":"include","circles":["Family","Friends"]}`, get())

	// The birthday filter is stored apart from the CardDAV one: saving it leaves this one alone.
	req, _ := http.NewRequest("PATCH", "/users/birthday-circle-filter", bytes.NewBufferString(`{"mode":"exclude","circles":["Kids"]}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
	req, _ = http.NewRequest("GET", "/users/birthday-circle-filter", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.JSONEq(t, `{"mode":"exclude","circles":["Kids"]}`, w.Body.String())
	assert.JSONEq(t, `{"mode":"include","circles":["Family","Friends"]}`, get())

	// "all" ignores circles, so any sent along are dropped.
	assert.Equal(t, http.StatusOK, patch(`{"mode":"all","circles":["Family"]}`))
	assert.JSONEq(t, `{"mode":"all","circles":[]}`, get())
}

// TestEnabledContactFieldsNullVsEmpty verifies the GET/PATCH endpoints preserve the
// distinction between "never configured" (null -> client applies defaults) and
// "configured empty" ([] -> no extended fields), and that the scoped column write
// round-trips concrete values.
func TestEnabledContactFieldsNullVsEmpty(t *testing.T) {
	db, router := setupRouter()
	var user models.User
	db.First(&user)

	mountContacts(router)

	rawField := func() string {
		req, _ := http.NewRequest("GET", "/users/enabled-contact-fields", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
		var body map[string]json.RawMessage
		json.Unmarshal(w.Body.Bytes(), &body)
		return string(body["enabled_contact_fields"])
	}

	patch := func(jsonBody string) {
		req, _ := http.NewRequest("PATCH", "/users/enabled-contact-fields", bytes.NewBufferString(jsonBody))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
	}

	// Never configured -> null (client applies its defaults).
	assert.Equal(t, "null", rawField())

	// Concrete values round-trip.
	patch(`{"fields":["emails","phones"]}`)
	assert.JSONEq(t, `["emails","phones"]`, rawField())

	// Explicitly empty stays distinct from null.
	patch(`{"fields":[]}`)
	assert.Equal(t, "[]", rawField())
}

// TestHiddenContactTabsRoundTrip verifies that no tab is hidden by default, that the
// setting is exposed on /users/me, can be set and cleared again, and that an unknown
// tab is refused.
func TestHiddenContactTabsRoundTrip(t *testing.T) {
	_, router := setupRouter()

	mountContacts(router)

	patch := func(jsonBody string) int {
		req, _ := http.NewRequest("PATCH", "/users/hidden-contact-tabs", bytes.NewBufferString(jsonBody))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w.Code
	}
	fromMe := func() string {
		req, _ := http.NewRequest("GET", "/users/me", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
		var body map[string]json.RawMessage
		json.Unmarshal(w.Body.Bytes(), &body)
		return string(body["hidden_contact_tabs"])
	}

	assert.Equal(t, "[]", fromMe())

	assert.Equal(t, http.StatusOK, patch(`{"tabs":["employment_history"]}`))
	assert.JSONEq(t, `["employment_history"]`, fromMe())

	assert.Equal(t, http.StatusOK, patch(`{"tabs":[]}`))
	assert.Equal(t, "[]", fromMe())

	assert.Equal(t, http.StatusBadRequest, patch(`{"tabs":["no_such_tab"]}`))
	assert.Equal(t, "[]", fromMe())
}

// TestContactFieldDisplayRoundTrip verifies the hide-empty preference defaults to
// false, is exposed on /users/me, can be turned on and back off (false is GORM's
// zero value), and that a body without the key is rejected.
func TestContactFieldDisplayRoundTrip(t *testing.T) {
	_, router := setupRouter()

	mountContacts(router)

	patch := func(jsonBody string) int {
		req, _ := http.NewRequest("PATCH", "/users/contact-field-display", bytes.NewBufferString(jsonBody))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w.Code
	}
	// Read back through /users/me, which is how the frontend gets the setting.
	fromMe := func() bool {
		req, _ := http.NewRequest("GET", "/users/me", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
		var body map[string]any
		json.Unmarshal(w.Body.Bytes(), &body)
		v, ok := body["hide_empty_contact_fields"].(bool)
		assert.True(t, ok, "hide_empty_contact_fields missing from /users/me")
		return v
	}

	assert.False(t, fromMe())

	assert.Equal(t, http.StatusOK, patch(`{"hide_empty_contact_fields":true}`))
	assert.True(t, fromMe())

	// A missing or misspelled key is rejected rather than silently turning it off.
	assert.Equal(t, http.StatusBadRequest, patch(`{}`))
	assert.Equal(t, http.StatusBadRequest, patch(`{"hide_empty":false}`))
	assert.True(t, fromMe())

	assert.Equal(t, http.StatusOK, patch(`{"hide_empty_contact_fields":false}`))
	assert.False(t, fromMe())
}

func TestRequestPasswordReset_UnknownEmailGetsSameResponse(t *testing.T) {
	cfg := config.Config{}
	_, router := setupRouter()
	router.POST("/password-reset/request", func(c *gin.Context) {
		c.Set("validated", &models.PasswordResetRequestInput{Email: "nobody@example.com"})
		RequestPasswordReset(c, &cfg)
	})

	req, _ := http.NewRequest("POST", "/password-reset/request", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "If an account exists")
}

func TestProcessPasswordResetRequest_Cooldown(t *testing.T) {
	cfg := config.Config{}
	db, _ := setupRouter()
	log := zerolog.Nop()

	hashed, _ := services.HashPassword(strongPassword)
	user := models.User{Username: "cooldownuser", Email: "cooldown@example.com", Password: hashed}
	db.Create(&user)

	processPasswordResetRequest(db, &cfg, &log, user.Email, clock.Real())
	var first models.User
	db.First(&first, user.ID)
	if !assert.NotNil(t, first.PasswordResetTokenHash) {
		return
	}

	// A second request inside the cooldown leaves the token alone
	processPasswordResetRequest(db, &cfg, &log, user.Email, clock.Real())
	var second models.User
	db.First(&second, user.ID)
	assert.Equal(t, *first.PasswordResetTokenHash, *second.PasswordResetTokenHash)

	// Once it has passed, a new token is issued
	past := time.Now().Add(-2 * passwordResetCooldown)
	db.Model(&models.User{}).Where("id = ?", user.ID).Update("password_reset_requested_at", past)
	processPasswordResetRequest(db, &cfg, &log, user.Email, clock.Real())
	var third models.User
	db.First(&third, user.ID)
	assert.NotEqual(t, *first.PasswordResetTokenHash, *third.PasswordResetTokenHash)
}

func TestLoginUser_PasswordlessAccountIsRejected(t *testing.T) {
	cfg := &config.Config{JWTSecretKey: "test-secret-key-32-chars-minimum!", JWTExpiryHours: 1}
	db, router := setupRouter()
	db.Create(&models.User{Username: "oidconly", Email: "oidc@example.com", Password: ""})
	router.POST("/login", func(c *gin.Context) { LoginUser(c, cfg) })

	for _, password := range []string{"anything", "meerkat-timing-equalizer"} {
		body, _ := json.Marshal(LoginInput{Identifier: "oidconly", Password: password})
		req, _ := http.NewRequest("POST", "/login", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	}
}

func TestDeleteUser_RemovesAPITokens(t *testing.T) {
	db, _ := setupRouter()
	db.AutoMigrate(&models.ApiToken{}, &models.Webhook{}, &models.WebhookDelivery{}, &models.CalendarEventLink{},
		&models.CalendarSubscription{}, &models.CardDAVContactLink{}, &models.CardDAVConnection{}, &models.CardDAVSync{},
		&models.ContactDuplicateDismissal{}, &models.ReminderCompletion{}, &models.DeviceAuthRequest{}, &models.IcsFeed{}, &models.ImmichConnection{})
	admin := models.User{Username: "tokenadmin", Email: "tokenadmin@example.com", Password: "x", IsAdmin: true}
	target := models.User{Username: "tokentarget", Email: "tokentarget@example.com", Password: "x"}
	db.Create(&admin)
	db.Create(&target)
	db.Create(&models.ApiToken{UserID: target.ID, Name: "cli", TokenHash: "deleted-user-token"})
	db.Create(&models.CalendarSubscription{UserID: target.ID, Name: "cal", URL: "https://example.com/cal"})

	router := routerForUser(db, admin.ID)
	mountContacts(router)

	req, _ := http.NewRequest("DELETE", "/admin/users/"+strconv.Itoa(int(target.ID)), nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Code)

	var remaining int64
	db.Model(&models.ApiToken{}).Where("user_id = ?", target.ID).Count(&remaining)
	assert.Zero(t, remaining)

	// Stored credentials must not survive even as soft-deleted rows
	db.Unscoped().Model(&models.CalendarSubscription{}).Where("user_id = ?", target.ID).Count(&remaining)
	assert.Zero(t, remaining)
}

func TestUpdateLanguageAndDateFormat_RejectUnsupportedValues(t *testing.T) {
	db, _ := setupRouter()
	user := models.User{Username: "picky", Email: "picky@example.com", Password: "x", Language: "en", DateFormat: "eu"}
	require.NoError(t, db.Create(&user).Error)
	router := routerAs(db, user.ID, config.Config{})
	mountContacts(router)

	for path, body := range map[string]string{
		"/users/language":    `{"language":"xx"}`,
		"/users/date-format": `{"date_format":"yy"}`,
	} {
		req, _ := http.NewRequest("PATCH", path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code, path)
	}

	req, _ := http.NewRequest("PATCH", "/users/date-format", bytes.NewBufferString(`{"date_format":"iso"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Code)

	// Saving the value that is already stored is a success, not "user not found".
	req, _ = http.NewRequest("PATCH", "/users/date-format", bytes.NewBufferString(`{"date_format":"iso"}`))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Code)

	var updated models.User
	require.NoError(t, db.First(&updated, user.ID).Error)
	assert.Equal(t, "en", updated.Language)
	assert.Equal(t, "iso", updated.DateFormat)
}

// The config reaches these handlers through the request context (set for every
// route in main.go); demo mode must be honoured from there.
func TestChangePassword_RefusedInDemoMode(t *testing.T) {
	db, _ := setupRouter()
	hash, _ := services.HashPassword(strongPassword)
	user := models.User{Username: "demo", Email: "demo@example.com", Password: hash}
	require.NoError(t, db.Create(&user).Error)

	router := routerAs(db, user.ID, config.Config{DemoMode: true})
	mountContacts(router)

	w := doJSON(t, router, http.MethodPost, "/users/change-password", ChangePasswordBody{CurrentPassword: strongPassword, NewPassword: strongPasswordAnother})
	assert.Equal(t, http.StatusForbidden, w.Code)

	var stored models.User
	require.NoError(t, db.First(&stored, user.ID).Error)
	assert.Equal(t, hash, stored.Password)
}

func TestCardDAVDeceasedSetting(t *testing.T) {
	db, router := setupRouter()
	mountContacts(router)
	stored := func() bool {
		var user models.User
		require.NoError(t, db.First(&user).Error)
		return user.CardDAVHideDeceased
	}

	assert.False(t, stored(), "deceased contacts sync unless the user turns it off")
	w := doJSON(t, router, http.MethodPatch, "/users/carddav-deceased", map[string]any{"hide_deceased": true})
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"hide_deceased":true}`, w.Body.String())
	assert.True(t, stored())

	// A body without the value is refused; it must not read as "off".
	assert.Equal(t, http.StatusBadRequest, doJSON(t, router, http.MethodPatch, "/users/carddav-deceased", map[string]any{}).Code)
	assert.True(t, stored())

	assert.Equal(t, http.StatusOK, doJSON(t, router, http.MethodPatch, "/users/carddav-deceased", map[string]any{"hide_deceased": false}).Code)
	assert.False(t, stored())
}

// The attempt that locks an identifier answers the same whether or not an account
// stands behind it. A different answer would tell which email addresses have one.
func TestLoginUser_TheLockingAttemptAnswersTheSameForAnUnknownAccount(t *testing.T) {
	cfg := config.Config{JWTSecretKey: "mysecretkey", JWTExpiryHours: 24}
	db, router := setupRouter()
	router.POST("/login", func(c *gin.Context) { LoginUser(c, &cfg) })
	hash, err := bcrypt.GenerateFromPassword([]byte(strongPassword), bcrypt.MinCost)
	require.NoError(t, err)
	require.NoError(t, db.Create(&models.User{Username: "lockme", Email: "lockme@example.com", Password: string(hash)}).Error)

	attempt := func(identifier string) int {
		body, _ := json.Marshal(map[string]string{"identifier": identifier, "password": "wrong"})
		req, _ := http.NewRequest("POST", "/login", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w.Code
	}

	for _, identifier := range []string{"lockme@example.com", "nobody-here@example.com"} {
		t.Cleanup(func() { middleware.GetAccountRateLimiter().RecordSuccessfulLogin(identifier) })
		for i := 1; i < middleware.MaxLoginAttempts; i++ {
			require.Equal(t, http.StatusUnauthorized, attempt(identifier), identifier)
		}
		assert.Equal(t, http.StatusTooManyRequests, attempt(identifier), "%s: the attempt that locks it", identifier)
	}
}

func TestUpdateDefaultCountry(t *testing.T) {
	db, _ := setupRouter()
	user := models.User{Username: "c", Email: "c@example.com", Password: "x"}
	require.NoError(t, db.Create(&user).Error)
	contact := models.Contact{UserID: user.ID, Firstname: "A", Phones: []models.ContactPhone{{Value: "06 12 34 56 78"}}}
	require.NoError(t, db.Create(&contact).Error)
	router := routerAs(db, user.ID, config.Config{})
	mountContacts(router)

	w := doRequest(router, "GET", "/users/default-country", nil, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"default_country":null`)
	assert.Contains(t, w.Body.String(), `"FR"`)

	w = doRequest(router, "PATCH", "/users/default-country", strings.NewReader(`{"default_country":"XX"}`), "application/json")
	assert.Equal(t, http.StatusBadRequest, w.Code)
	w = doRequest(router, "PATCH", "/users/default-country", strings.NewReader(`{"default_country":"FR"}`), "application/json")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var got models.Contact
	require.NoError(t, db.First(&got, contact.ID).Error)
	assert.Equal(t, "06 12 34 56 78", got.Phones[0].Value, "national numbers wait for review")
	assert.Empty(t, got.Phones[0].Issue)

	w = doRequest(router, "GET", "/users/me", nil, "")
	assert.Contains(t, w.Body.String(), `"default_country":"FR"`)
}
