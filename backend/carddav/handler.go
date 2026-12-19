package carddav

import (
	"bytes"
	"context"
	"meerkat/logger"
	"net/http"
	"strings"
	"sync"

	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/carddav"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Handler wraps the go-webdav CardDAV handler for use with Gin
type Handler struct {
	backend  *Backend
	handler  *carddav.Handler
	db       *gorm.DB
	photoDir string
}

// NewHandler creates a new CardDAV handler
func NewHandler(db *gorm.DB, photoDir string) *Handler {
	backend := NewBackend(db, photoDir)
	handler := &carddav.Handler{
		Backend: backend,
		Prefix:  "/carddav",
	}

	return &Handler{
		backend:  backend,
		handler:  handler,
		db:       db,
		photoDir: photoDir,
	}
}

// lazyCircleFilter caches the user's circle filter for one request. It loads on
// first use, so discovery requests that never touch contacts skip the query.
type lazyCircleFilter struct {
	once   sync.Once
	filter *circleFilter
	err    error
}

// GinHandler returns a Gin handler function that wraps the CardDAV handler
func (h *Handler) GinHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		// Get user info from Gin context (set by BasicAuthMiddleware)
		userID, _ := c.Get("userID")
		username, _ := c.Get("username")

		// Set in request context for the backend
		ctx := ContextWithUser(c.Request.Context(), userID.(uint), username.(string), h.db, h.photoDir)
		ctx = context.WithValue(ctx, circleFilterKey, &lazyCircleFilter{})
		c.Request = c.Request.WithContext(ctx)

		// Handle principals endpoint specially for proper discovery
		if strings.HasPrefix(c.Request.URL.Path, "/carddav/principals/") {
			h.servePrincipal(c.Writer, c.Request, username.(string))
			return
		}

		// Handle root CardDAV path for discovery
		if c.Request.URL.Path == "/carddav/" || c.Request.URL.Path == "/carddav" {
			h.servePrincipal(c.Writer, c.Request, username.(string))
			return
		}

		if c.Request.Method == http.MethodPut {
			w := &putWriter{ResponseWriter: c.Writer}
			c.Request = c.Request.WithContext(context.WithValue(ctx, putReplacedKey, &w.replaced))
			h.handler.ServeHTTP(w, c.Request)
			return
		}

		if c.Request.Method == "PROPFIND" && c.Request.URL.Path == "/carddav/addressbooks/"+username.(string)+"/" {
			w := &homeSetWriter{ResponseWriter: c.Writer}
			h.handler.ServeHTTP(w, c.Request)
			w.flush()
			return
		}

		h.handler.ServeHTTP(c.Writer, c.Request)
	}
}

// homeSetWriter grants read and write in the PROPFIND answer for the address
// book home set, where go-webdav reports current-user-privilege-set as not
// found. macOS Contacts reads the privileges there: without write it treats
// every card as read-only and saves an edit as a new card.
type homeSetWriter struct {
	http.ResponseWriter
	body bytes.Buffer
}

func (w *homeSetWriter) Write(p []byte) (int, error) { return w.body.Write(p) }

func (w *homeSetWriter) flush() {
	const notFound = `<current-user-privilege-set xmlns="DAV:"></current-user-privilege-set>`
	const nothingElse = `<propstat xmlns="DAV:"><prop xmlns="DAV:"></prop><status>HTTP/1.1 404 Not Found</status></propstat>`
	const granted = `<propstat xmlns="DAV:"><prop><current-user-privilege-set>` +
		`<privilege><read/></privilege><privilege><write/></privilege>` +
		`</current-user-privilege-set></prop><status>HTTP/1.1 200 OK</status></propstat>`

	body := w.body.String()
	// The home set is the first response, its address books follow.
	if home, books, ok := strings.Cut(body, "</response>"); ok && strings.Contains(home, notFound) {
		home = strings.Replace(home, notFound, "", 1)
		home = strings.Replace(home, nothingElse, "", 1)
		body = home + granted + "</response>" + books
	} else if strings.Contains(home, "current-user-privilege-set") {
		// Asked for, but not in the form above: go-webdav writes it differently now.
		logger.Warn().Msg("CardDAV: could not grant privileges on the address book home set; macOS Contacts will treat contacts as read-only")
	}
	_, _ = w.ResponseWriter.Write([]byte(body))
}

// putWriter answers 204 No Content when a PUT replaced an existing contact.
// go-webdav always answers 201 Created, which tells the client that it made a
// new resource (RFC 9110, section 9.3.4).
type putWriter struct {
	gin.ResponseWriter
	replaced bool // set by PutAddressObject
}

func (w *putWriter) WriteHeader(code int) {
	if code == http.StatusCreated && w.replaced {
		code = http.StatusNoContent
	}
	w.ResponseWriter.WriteHeader(code)
}

// servePrincipal handles PROPFIND requests for principal discovery
func (h *Handler) servePrincipal(w http.ResponseWriter, r *http.Request, username string) {
	principalPath := "/carddav/principals/" + username + "/"
	homeSetPath := "/carddav/addressbooks/" + username + "/"

	webdav.ServePrincipal(w, r, &webdav.ServePrincipalOptions{
		CurrentUserPrincipalPath: principalPath,
		HomeSets: []webdav.BackendSuppliedHomeSet{
			carddav.NewAddressBookHomeSet(homeSetPath),
		},
		Capabilities: []webdav.Capability{
			carddav.CapabilityAddressBook,
		},
	})
}

// WellKnownRedirect handles the /.well-known/carddav discovery redirect
func WellKnownRedirect(c *gin.Context) {
	// Redirect to the CardDAV root
	c.Redirect(http.StatusMovedPermanently, "/carddav/")
}
