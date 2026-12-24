package routes

import (
	"crypto/sha256"
	"fmt"
	"io"
	"meerkat/middleware"
	"meerkat/models"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The MCP endpoint answers API tokens only and its switch the session only. Both rest
// on what AuthMiddleware says about the caller, so this goes through the real route
// table with a real token and a real session.
func TestMCP_TokenReachesTheToolsAndOnlyTheSessionTheSwitch(t *testing.T) {
	cfg := testConfig()
	router, db := newRouter(t, cfg, nil)
	user := models.User{Username: "u", Email: "u@example.com", Password: "x"}
	require.NoError(t, db.Create(&user).Error)
	session, err := middleware.GenerateToken(user, cfg, time.Now())
	require.NoError(t, err)
	apiToken := "meerkat_mcptoken1234567890"
	require.NoError(t, db.Create(&models.ApiToken{
		UserID: user.ID, Name: "t", TokenHash: fmt.Sprintf("%x", sha256.Sum256([]byte(apiToken))),
	}).Error)

	send := func(method, path, auth, body string) int {
		return request(router, method, "/api/v1"+path, func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+auth)
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Accept", "application/json, text/event-stream")
			r.Body = io.NopCloser(strings.NewReader(body))
		}).Code
	}
	const listTools = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	const turnOn = `{"mcp_enabled":true}`

	assert.Equal(t, http.StatusForbidden, send("POST", "/mcp", apiToken, listTools), "off by default")
	assert.Equal(t, http.StatusForbidden, send("PATCH", "/users/mcp", apiToken, turnOn), "a token cannot let itself in")
	assert.Equal(t, http.StatusForbidden, send("POST", "/mcp", apiToken, listTools))

	assert.Equal(t, http.StatusOK, send("PATCH", "/users/mcp", session, turnOn))
	assert.Equal(t, http.StatusOK, send("POST", "/mcp", apiToken, listTools))
	assert.Equal(t, http.StatusOK, send("POST", "/mcp/full", apiToken, listTools))
	assert.Equal(t, http.StatusForbidden, send("POST", "/mcp/full", session, listTools))
	assert.Equal(t, http.StatusForbidden, send("POST", "/mcp", session, listTools), "the session is refused even when on")
}
