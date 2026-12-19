package controllers

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"meerkat/api"
	"meerkat/config"
	"meerkat/models"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The whole flow as an app and a user see it: pending, approved once, denied, expired,
// a reused code and a wrong code.
func TestDeviceAuthFlow(t *testing.T) {
	db := newTestDB(t)
	user := newTestUser(t, db, "owner", false)
	router := routerAs(db, user.ID, config.Config{FrontendURL: "https://crm.example.com/"})
	spec := api.NewSpec()
	RegisterDeviceAuthOperations(api.Mount(router, &router.RouterGroup, spec), api.Mount(router, &router.RouterGroup, spec))

	start := func() DeviceAuthStarted {
		w := doJSON(t, router, http.MethodPost, "/device-auth", map[string]any{"name": "Meerkat for iPhone"})
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var started DeviceAuthStarted
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &started))
		return started
	}
	// poll returns the token, or the error code. Unless fast, it first forgets the last
	// poll, so the test need not wait out the interval.
	poll := func(deviceCode string, fast bool) (token, errCode string) {
		if !fast {
			require.NoError(t, db.Model(&models.DeviceAuthRequest{}).Where("1 = 1").Update("last_polled_at", nil).Error)
		}
		w := doJSON(t, router, http.MethodPost, "/device-auth/token", map[string]any{"device_code": deviceCode})
		var body struct {
			Token string
			Error struct{ Code string }
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		if w.Code != http.StatusOK {
			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		}
		return body.Token, body.Error.Code
	}
	decide := func(action, userCode string) int {
		return doJSON(t, router, http.MethodPost, "/device-auth/"+action, map[string]any{"user_code": userCode}).Code
	}
	tokens := func() (rows []models.ApiToken) {
		require.NoError(t, db.Find(&rows).Error)
		return rows
	}

	t.Run("approved: the token is handed out once", func(t *testing.T) {
		started := start()
		assert.Equal(t, "https://crm.example.com/device", started.VerificationURI)
		assert.Equal(t, started.VerificationURI+"?user_code="+started.UserCode, started.VerificationURIComplete)
		assert.Regexp(t, `^[B-DF-HJ-NP-TV-XZ]{4}-[B-DF-HJ-NP-TV-XZ]{4}$`, started.UserCode)

		_, code := poll(started.DeviceCode, false)
		assert.Equal(t, "authorization_pending", code)
		_, code = poll(started.DeviceCode, true)
		assert.Equal(t, "slow_down", code)

		// The user may type the code in lower case and without the dash.
		typed := strings.ToLower(strings.ReplaceAll(started.UserCode, "-", ""))
		w := doJSON(t, router, http.MethodGet, "/device-auth/request?user_code="+typed, nil)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Contains(t, w.Body.String(), "Meerkat for iPhone")
		require.Empty(t, tokens(), "nothing is created before approval")
		require.Equal(t, http.StatusOK, decide("approve", typed))
		assert.Equal(t, http.StatusNotFound, decide("deny", started.UserCode), "a decision is final")

		token, _ := poll(started.DeviceCode, false)
		require.True(t, strings.HasPrefix(token, "meerkat_"), token)
		created := tokens()
		require.Len(t, created, 1)
		assert.Equal(t, user.ID, created[0].UserID)
		assert.Equal(t, "Meerkat for iPhone", created[0].Name)
		assert.Equal(t, fmt.Sprintf("%x", sha256.Sum256([]byte(token))), created[0].TokenHash)

		_, code = poll(started.DeviceCode, false)
		assert.Equal(t, "expired_token", code, "a second poll gets no token")
		assert.Len(t, tokens(), 1)
	})

	t.Run("denied", func(t *testing.T) {
		started := start()
		require.Equal(t, http.StatusOK, decide("deny", started.UserCode))
		_, code := poll(started.DeviceCode, false)
		assert.Equal(t, "access_denied", code)
		assert.Len(t, tokens(), 1)
	})

	t.Run("expired", func(t *testing.T) {
		started := start()
		require.NoError(t, db.Model(&models.DeviceAuthRequest{}).Where("1 = 1").Update("expires_at", time.Now().UTC().Add(-time.Second)).Error)
		assert.Equal(t, http.StatusNotFound, decide("approve", started.UserCode))
		_, code := poll(started.DeviceCode, false)
		assert.Equal(t, "expired_token", code)

		start() // the next request sweeps the expired ones
		var left int64
		require.NoError(t, db.Model(&models.DeviceAuthRequest{}).Count(&left).Error)
		assert.EqualValues(t, 1, left)
	})

	t.Run("wrong codes", func(t *testing.T) {
		start()
		_, code := poll("not-a-device-code", false)
		assert.Equal(t, "expired_token", code)
		assert.Equal(t, http.StatusNotFound, decide("approve", "BBBB-BBBB"))
		assert.Len(t, tokens(), 1)
	})
}
