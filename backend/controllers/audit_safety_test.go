package controllers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"meerkat/api"
	"meerkat/config"
	"meerkat/middleware"
	"meerkat/models"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A leaked API token must not be able to outlive its revocation by making more
// tokens, directly or by approving a device sign-in.
func TestAPITokenCannotMintTokens(t *testing.T) {
	db := newTestDB(t)
	user := newTestUser(t, db, "owner", false)
	router := routerAs(db, user.ID, config.Config{})
	router.Use(func(c *gin.Context) { c.Set("isAPIToken", true); c.Next() })
	spec := api.NewSpec()
	RegisterApiTokenOperations(api.Mount(router, &router.RouterGroup, spec))
	RegisterDeviceAuthOperations(api.Mount(router, &router.RouterGroup, spec), api.Mount(router, &router.RouterGroup, spec))

	w := doJSON(t, router, http.MethodPost, "/api-tokens", map[string]any{"name": "more"})
	assert.Equal(t, http.StatusForbidden, w.Code, w.Body.String())

	w = doJSON(t, router, http.MethodPost, "/device-auth", map[string]any{"name": "Phone"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var started DeviceAuthStarted
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &started))
	w = doJSON(t, router, http.MethodPost, "/device-auth/approve", map[string]any{"user_code": started.UserCode})
	assert.Equal(t, http.StatusForbidden, w.Code, w.Body.String())

	var tokens int64
	require.NoError(t, db.Model(&models.ApiToken{}).Count(&tokens).Error)
	assert.Zero(t, tokens)
}

// Failing on purpose from one address locks that address out of the account, not
// the account's owner signing in from another.
func TestLoginLockoutIsPerAddress(t *testing.T) {
	cfg := config.Config{JWTSecretKey: "mysecretkey", JWTExpiryHours: 24}
	_, router := setupRouter()
	router.POST("/login", func(c *gin.Context) { LoginUser(c, &cfg) })
	login := func(addr string) int {
		body, _ := json.Marshal(map[string]string{"identifier": "lockout-per-address", "password": "wrong"})
		req := httptest.NewRequest(http.MethodPost, "/login", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = addr
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w.Code
	}

	for range middleware.MaxLoginAttempts {
		login("198.51.100.7:4000")
	}
	assert.Equal(t, http.StatusTooManyRequests, login("198.51.100.7:4001"))
	assert.Equal(t, http.StatusUnauthorized, login("203.0.113.9:4000"))
}

// On a new instance exactly one registration becomes the admin, however many race.
func TestRegisterUser_OnlyTheFirstIsAdmin(t *testing.T) {
	db := newTestDB(t)
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("db", db); c.Next() })
	router.POST("/register", middleware.ValidateJSONMiddleware(&models.UserRegistrationInput{}), RegisterUser(&config.Config{}))

	done := make(chan int, 6)
	for i := range 6 {
		go func() {
			name := string(rune('a'+i)) + "racer"
			done <- doJSON(t, router, http.MethodPost, "/register", models.UserRegistrationInput{
				Username: name, Email: name + "@example.com", Password: strongPassword,
			}).Code
		}()
	}
	for range 6 {
		assert.Equal(t, http.StatusCreated, <-done)
	}

	var admins []models.User
	require.NoError(t, db.Where("is_admin = ?", true).Find(&admins).Error)
	require.Len(t, admins, 1)
	var first models.User
	require.NoError(t, db.Order("id").First(&first).Error)
	assert.Equal(t, first.ID, admins[0].ID)
}
