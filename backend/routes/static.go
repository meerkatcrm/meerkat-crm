package routes

import (
	"fmt"
	"meerkat/config"
	"meerkat/middleware"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/gin-contrib/gzip"
	"github.com/gin-gonic/gin"
)

// RegisterStaticRoutes serves the built web app from cfg.FrontendDir for every request
// no other route matched. A path without a file behind it gets index.html, so the app's
// own router can handle /contacts/17. Two kinds of path get a plain 404 instead:
//
//   - anything under a top-level segment that another route uses (/api, /carddav, ...),
//     so a mistyped API call is not answered with a page and a 200
//   - a missing file under /static, so a missing script is not answered with HTML
//
// An empty FRONTEND_DIR registers nothing: the API runs alone, as in local development.
func RegisterStaticRoutes(router *gin.Engine, cfg *config.Config) error {
	if cfg.FrontendDir == "" {
		return nil
	}
	index := filepath.Join(cfg.FrontendDir, "index.html")
	if _, err := os.Stat(index); err != nil {
		return fmt.Errorf("FRONTEND_DIR %q has no index.html: %w", cfg.FrontendDir, err)
	}

	// Read on the first request, when every route is registered.
	apiSegments := sync.OnceValue(func() map[string]bool {
		segments := map[string]bool{}
		for _, route := range router.Routes() {
			// CardDAV answers PROPFIND at the root, which is no segment: the
			// app's start page lives there too.
			if route.Path != "/" {
				segments[firstSegment(route.Path)] = true
			}
		}
		return segments
	})

	router.NoRoute(gzip.Gzip(gzip.DefaultCompression), func(c *gin.Context) {
		path := c.Request.URL.Path
		isRead := c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead
		// Clean on a rooted path drops any ".." that would leave the bundle.
		file := filepath.Join(cfg.FrontendDir, filepath.Clean("/"+path))
		info, err := os.Stat(file)
		exists := err == nil && !info.IsDir()
		hashed := strings.HasPrefix(path, "/static/")

		if !isRead || apiSegments()[firstSegment(path)] || (hashed && !exists) {
			// no-store, or a cache may keep the 404 after a release adds the file
			c.Header("Cache-Control", "no-store")
			c.String(http.StatusNotFound, "404 page not found")
			return
		}

		middleware.SPAHeaders(c)
		switch {
		case hashed:
			// The file name carries a content hash, so the URL changes with the content.
			c.Header("Cache-Control", "public, max-age=31536000, immutable")
		case !exists:
			file = index
			fallthrough
		default:
			// index.html names the hashed files, so a stale copy would load an old release.
			c.Header("Cache-Control", "no-cache")
		}
		http.ServeFile(c.Writer, c.Request, file)
	})
	return nil
}

// firstSegment returns "/api" for "/api/v1/contacts".
func firstSegment(path string) string {
	if i := strings.IndexByte(strings.TrimPrefix(path, "/"), '/'); i >= 0 {
		return path[:i+1]
	}
	return path
}
