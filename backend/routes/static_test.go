package routes

import (
	"meerkat/config"
	"meerkat/middleware"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const indexBody = "<!doctype html><title>Meerkat CRM</title>"

func staticRouter(t *testing.T) *gin.Engine {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{
		"index.html":           indexBody,
		"favicon.ico":          "icon",
		"static/js/main.a1.js": "console.log('app')",
	} {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644))
	}
	// A file next to the bundle that no request may reach
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(dir), "secret.txt"), []byte("secret"), 0o644))

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.SecurityHeadersMiddleware(false))
	r.GET("/api/v1/contacts", func(c *gin.Context) { c.String(http.StatusOK, "contacts") })
	// As with CardDAV on: a client that knows only the host name asks at the root.
	r.Handle("PROPFIND", "/", func(c *gin.Context) { c.String(http.StatusMultiStatus, "principal") })
	require.NoError(t, RegisterStaticRoutes(r, &config.Config{FrontendDir: dir}))
	return r
}

func TestStaticRoutes(t *testing.T) {
	const immutable = "public, max-age=31536000, immutable"
	r := staticRouter(t)

	tests := []struct {
		name, method, path string
		status             int
		body, cache        string
	}{
		{"root is the app", "GET", "/", 200, indexBody, "no-cache"},
		{"an app route falls back to the app", "GET", "/contacts/17", 200, indexBody, "no-cache"},
		{"a file at the root", "GET", "/favicon.ico", 200, "icon", "no-cache"},
		{"a hashed file is cached for good", "GET", "/static/js/main.a1.js", 200, "console.log('app')", immutable},
		{"a missing hashed file is not the app", "GET", "/static/js/gone.js", 404, "404 page not found", "no-store"},
		{"an API route still answers", "GET", "/api/v1/contacts", 200, "contacts", ""},
		{"a mistyped API path is not the app", "GET", "/api/v1/typo", 404, "404 page not found", "no-store"},
		{"a write is not the app", "POST", "/contacts/17", 404, "404 page not found", "no-store"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(tt.method, tt.path, nil))

			assert.Equal(t, tt.status, w.Code)
			assert.Equal(t, tt.body, w.Body.String())
			assert.Equal(t, tt.cache, w.Header().Get("Cache-Control"))
			// The app gets its own policy; API responses and 404s keep the strict one.
			appPolicy := w.Header().Get("Content-Security-Policy") != "default-src 'none'; frame-ancestors 'none'"
			assert.Equal(t, tt.status == 200 && tt.cache != "", appPolicy)
		})
	}

	t.Run("a path cannot leave the bundle", func(t *testing.T) {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/", nil)
		req.URL.Path = "/../secret.txt" // set directly, so ".." reaches the handler as sent
		r.ServeHTTP(w, req)
		assert.NotContains(t, w.Body.String(), "secret")
	})
}

func TestStaticRoutesNeedABundle(t *testing.T) {
	r := gin.New()
	assert.NoError(t, RegisterStaticRoutes(r, &config.Config{}), "no FRONTEND_DIR: API only")
	assert.Error(t, RegisterStaticRoutes(r, &config.Config{FrontendDir: t.TempDir()}), "no index.html")
}
