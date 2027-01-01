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

// lazyTypedPhones caches SyncsTypedPhones for one request, as lazyCircleFilter does.
type lazyTypedPhones struct {
	once  sync.Once
	typed bool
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
		ctx = context.WithValue(ctx, typedPhonesKey, &lazyTypedPhones{})
		c.Request = c.Request.WithContext(ctx)

		// Handle principals endpoint specially for proper discovery
		if strings.HasPrefix(c.Request.URL.Path, "/carddav/principals/") {
			h.servePrincipal(c.Writer, c.Request, username.(string))
			return
		}

		// Handle the root paths for discovery. "/" is where a client given only
		// the host name looks when it does not follow /.well-known/carddav.
		if c.Request.URL.Path == "/carddav/" || c.Request.URL.Path == "/carddav" || c.Request.URL.Path == "/" {
			h.servePrincipal(c.Writer, c.Request, username.(string))
			return
		}

		if c.Request.Method == http.MethodPut {
			w := &putWriter{ResponseWriter: c.Writer}
			c.Request = c.Request.WithContext(context.WithValue(ctx, putReplacedKey, &w.replaced))
			h.handler.ServeHTTP(w, c.Request)
			return
		}
		if c.Request.Method == http.MethodDelete {
			ifMatch := webdav.ConditionalMatch(c.Request.Header.Get("If-Match"))
			c.Request = c.Request.WithContext(context.WithValue(ctx, deleteIfMatchKey, ifMatch))
			h.handler.ServeHTTP(c.Writer, c.Request)
			return
		}

		// Every other answer may carry cards, which go-webdav encodes itself.
		out := &cardWriter{ResponseWriter: c.Writer}
		out.fixed.w = c.Writer
		defer out.flush()

		homeSet := "/carddav/addressbooks/" + username.(string) + "/"
		if path := c.Request.URL.Path; c.Request.Method == "PROPFIND" && (path == homeSet || strings.TrimSuffix(path, "/") == h.backend.ownAddressBook(ctx)) {
			w := &collectionWriter{ResponseWriter: out, homeSet: path == homeSet,
				cTag:      func() (string, error) { return h.backend.cTag(ctx) },
				syncToken: func() (string, error) { return h.backend.syncToken(ctx) },
			}
			h.handler.ServeHTTP(w, c.Request)
			w.flush()
			return
		}

		if c.Request.Method == "REPORT" && strings.TrimSuffix(c.Request.URL.Path, "/") == h.backend.ownAddressBook(ctx) &&
			h.serveSyncCollection(c.Writer, c.Request, username.(string)) {
			return
		}

		h.handler.ServeHTTP(out, c.Request)
	}
}

// cardWriter corrects the cards in an answer as they are written: see EncodeCard.
type cardWriter struct {
	gin.ResponseWriter
	fixed semicolonWriter
}

func (w *cardWriter) Write(p []byte) (int, error)       { return w.fixed.Write(p) }
func (w *cardWriter) WriteString(s string) (int, error) { return w.fixed.Write([]byte(s)) }

func (w *cardWriter) flush() {
	if err := w.fixed.Flush(); err != nil {
		logger.Warn().Err(err).Msg("CardDAV: could not finish the answer")
	}
}

// collectionWriter fills in two properties that go-webdav reports as not found
// in the PROPFIND answer for the address book home set or the address book.
//
// On the home set it grants read and write. macOS Contacts reads the privileges
// there: without write it treats every card as read-only and saves an edit as a
// new card.
//
// On the address book it gives the ctag, without which a client lists every
// card on each sync to learn whether anything changed, and the sync token and
// the sync report of RFC 6578 (see sync.go).
type collectionWriter struct {
	http.ResponseWriter
	body      bytes.Buffer
	homeSet   bool // the request is for the home set, not for the address book
	cTag      func() (string, error)
	syncToken func() (string, error)
}

func (w *collectionWriter) Write(p []byte) (int, error) { return w.body.Write(p) }

func (w *collectionWriter) flush() {
	const privilegesNotFound = `<current-user-privilege-set xmlns="DAV:"></current-user-privilege-set>`
	const privileges = `<current-user-privilege-set xmlns="DAV:"><privilege><read/></privilege><privilege><write/></privilege></current-user-privilege-set>`
	const cTagNotFound = `<getctag xmlns="http://calendarserver.org/ns/"></getctag>`
	const syncTokenNotFound = `<sync-token xmlns="DAV:"></sync-token>`
	const reportsNotFound = `<supported-report-set xmlns="DAV:"></supported-report-set>`
	const reports = `<supported-report-set xmlns="DAV:">` +
		`<supported-report><report><addressbook-query xmlns="urn:ietf:params:xml:ns:carddav"/></report></supported-report>` +
		`<supported-report><report><addressbook-multiget xmlns="urn:ietf:params:xml:ns:carddav"/></report></supported-report>` +
		`<supported-report><report><sync-collection/></report></supported-report>` +
		`</supported-report-set>`

	withCTag := func(book string) string {
		if !strings.Contains(book, cTagNotFound) {
			return book
		}
		cTag, err := w.cTag()
		if err != nil {
			logger.Warn().Err(err).Msg("CardDAV: could not work out the address book's ctag")
			return book
		}
		book, _ = foundProp(book, cTagNotFound, `<getctag xmlns="http://calendarserver.org/ns/">`+cTag+`</getctag>`)
		return book
	}
	withSync := func(book string) string {
		book, _ = foundProp(book, reportsNotFound, reports)
		if !strings.Contains(book, syncTokenNotFound) {
			return book
		}
		token, err := w.syncToken()
		if err != nil {
			logger.Warn().Err(err).Msg("CardDAV: could not give out a sync token")
			return book
		}
		book, _ = foundProp(book, syncTokenNotFound, `<sync-token xmlns="DAV:">`+token+`</sync-token>`)
		return book
	}
	withBookProps := func(book string) string { return withSync(withCTag(book)) }

	// One response per resource: the one asked for, then what it holds. So the
	// address book is second in the home set's answer and first in its own.
	// The cards that follow it are passed on as they are.
	const end = "</response>"
	body := w.body.String()
	if first, rest, ok := strings.Cut(body, end); ok && !w.homeSet {
		body = withBookProps(first) + end + rest
	} else if ok {
		if home, granted := foundProp(first, privilegesNotFound, privileges); granted {
			first = home
		} else if strings.Contains(first, "current-user-privilege-set") {
			// Asked for, but not in the form above: go-webdav writes it differently now.
			logger.Warn().Msg("CardDAV: could not grant privileges on the address book home set; macOS Contacts will treat contacts as read-only")
		}
		if book, after, listed := strings.Cut(rest, end); listed {
			rest = withBookProps(book) + end + after
		}
		body = first + end + rest
	}
	_, _ = w.ResponseWriter.Write([]byte(body))
}

// foundProp gives a property that one response reports as not found its value.
func foundProp(response, notFound, value string) (string, bool) {
	const nothingElse = `<propstat xmlns="DAV:"><prop xmlns="DAV:"></prop><status>HTTP/1.1 404 Not Found</status></propstat>`
	if !strings.Contains(response, notFound) {
		return response, false
	}
	response = strings.Replace(response, notFound, "", 1)
	response = strings.Replace(response, nothingElse, "", 1)
	return response + `<propstat xmlns="DAV:"><prop xmlns="DAV:">` + value + `</prop><status>HTTP/1.1 200 OK</status></propstat>`, true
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
// (RFC 6764, section 5), whichever method the client asks with.
func WellKnownRedirect(c *gin.Context) {
	c.Redirect(http.StatusMovedPermanently, "/carddav/")
}
