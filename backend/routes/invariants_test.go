package routes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"meerkat/database"
	"meerkat/middleware"
	"meerkat/models"
	"meerkat/services"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// Invariant: no route lets one user change another user's data.
//
// routes_test.go already checks that every route but the public ones rejects an anonymous
// request. The walk below logs in as user A and sends every mutating route, with B's ids in the
// path and the body, then compares B's rows with a snapshot taken before. A new route is walked
// without touching this file; a new table with a user_id fails until B gets a row in it.

var mutating = map[string]bool{
	"POST": true, "PUT": true, "PATCH": true, "DELETE": true,
	"MKCOL": true, "COPY": true, "MOVE": true,
}

// reads are the methods the read walk sends. Every registered method must be in mutating or
// reads; TestInvariants_EveryRouteMethodIsWalked fails on any other.
var reads = map[string]bool{
	"GET": true, "HEAD": true, "OPTIONS": true, "PROPFIND": true, "REPORT": true, "CONNECT": true, "TRACE": true,
}

// unseeded lists the tables with a user_id that no route reads or writes per user, so the
// walk has nothing to protect in them. Every entry needs a reason.
var unseeded = map[string]string{
	"email_outbox": "a queue only the mail engine reads; no route returns or changes its rows",
	"carddav_sync": "only the admin user-delete flow touches it; no user-facing route reads or writes it",
}

// proof names a top-level Go test, in a file relative to backend/, that shows the isolation.
type proof struct{ file, test string }

// sessionKeyed are the mutating routes whose target is an in-memory import session rather
// than a database row, so the walk cannot hand them B's session. Each names the test that
// shows another user's session is refused.
var sessionKeyed = map[string]proof{
	"POST /api/v1/contacts/import/preview":          {"controllers/import_controller_test.go", "TestCSVImport_SessionOfAnotherUserIsOffLimits"},
	"POST /api/v1/contacts/import/confirm":          {"controllers/import_controller_test.go", "TestCSVImport_SessionOfAnotherUserIsOffLimits"},
	"POST /api/v1/contacts/import/vcf/confirm":      {"controllers/import_controller_test.go", "TestVCFImport_SessionOfAnotherUserCannotBeConfirmed"},
	"POST /api/v1/contacts/import/monica/fetch":     {"controllers/monica_import_controller_test.go", "TestMonicaSessionOwnershipEnforced"},
	"POST /api/v1/contacts/import/monica/confirm":   {"controllers/monica_import_controller_test.go", "TestMonicaSessionOwnershipEnforced"},
	"DELETE /api/v1/contacts/import/monica/session": {"controllers/monica_import_controller_test.go", "TestMonicaSessionOwnershipEnforced"},
}

const isolationPassword = "Correct-horse-1!"

type isolationEnv struct {
	db       *gorm.DB
	router   *gin.Engine
	a, b     models.User
	token    string
	ids      map[string]uint // B's rows, by the path segment that names them
	contact2 uint            // B's second contact, for fields that pair two contacts
}

func newIsolationEnv(t *testing.T) *isolationEnv {
	t.Helper()
	gin.SetMode(gin.ReleaseMode)
	db, err := database.InitDB(filepath.Join(t.TempDir(), "isolation.db"), time.Now())
	require.NoError(t, err)
	db = db.Session(&gorm.Session{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { sqlDB.Close() })

	cfg := testConfig()
	cfg.ProfilePhotoDir = t.TempDir()
	e := &isolationEnv{db: db, router: routerOn(db, cfg, nil)}

	hash, err := bcrypt.GenerateFromPassword([]byte(isolationPassword), bcrypt.MinCost)
	require.NoError(t, err)
	e.a = models.User{Username: "a", Email: "a@example.com", Password: string(hash)}
	e.b = models.User{Username: "b", Email: "bsecret-user@example.com", Password: string(hash)}
	require.NoError(t, db.Create(&e.a).Error)
	require.NoError(t, db.Create(&e.b).Error)
	e.token, err = middleware.GenerateToken(e.a, cfg, time.Now())
	require.NoError(t, err)
	e.seed(t)
	return e
}

// secret is in every text field of B's seeded rows; no response to A may contain it.
const secret = "BSecret"

// showsSecret reports whether s holds the marker, in any case: some fields (emails) come
// back lowercased.
func showsSecret(s string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(secret))
}

const bUserCode = "BCDFGHJK"

// seed gives B a row in every table with a user_id that the routes reach.
func (e *isolationEnv) seed(t *testing.T) {
	t.Helper()
	b := e.b.ID
	now := time.Now().UTC().Truncate(time.Second)
	create := func(row any) { require.NoError(t, e.db.Create(row).Error) }

	contact := models.Contact{UserID: b, Firstname: "BSecretContact", Nickname: "BSecretNick", Email: "bsecret@example.com", Note: "BSecretContactNote", VCardUID: "b-uid", Circles: []string{"BSecretCircle"}}
	create(&contact)
	other := models.Contact{UserID: b, Firstname: "BSecretContactToo"}
	create(&other)
	e.contact2 = other.ID

	activity := models.Activity{UserID: b, Title: "BSecretActivity", Date: now, Contacts: []models.Contact{contact}}
	create(&activity)
	gift := models.Gift{UserID: b, Title: "BSecretGift", Description: "BSecretGiftText", Status: models.GiftIdea, Contacts: []models.Contact{contact}}
	create(&gift)
	create(&models.Circle{UserID: b, Name: "BSecretEmptyCircle", Color: "#123456", Description: "BSecretCircleText"})
	create(&models.CardDAVGroup{UserID: b, Name: "b-list", Card: "BEGIN:VCARD\r\nVERSION:3.0\r\nFN:BSecretList\r\nX-ADDRESSBOOKSERVER-KIND:group\r\nEND:VCARD\r\n", ETag: "g-b"})
	create(&models.CardDAVSyncState{UserID: b, Token: "b-token", State: `{"b-list":"g-b"}`, UsedAt: now})
	note := models.Note{UserID: b, Content: "BSecretNote", Date: now, ContactID: &contact.ID}
	create(&note)
	image := models.Image{UserID: b, NoteID: &note.ID, File: "b-secret.jpg"}
	create(&image)
	relationship := models.Relationship{UserID: b, ContactID: contact.ID, Name: "BSecretRelation", Type: "Sibling", RelatedContactID: &other.ID}
	create(&relationship)
	job := models.EmploymentHistory{UserID: b, ContactID: contact.ID, Organization: "BSecretOrg"}
	create(&job)
	lifeEvent := models.LifeEvent{UserID: b, ContactID: contact.ID, Type: "BSecretEvent", Date: "2020-05-17"}
	create(&lifeEvent)
	reminder := models.Reminder{UserID: b, ContactID: &contact.ID, Message: "BSecretReminder", RemindAt: now, Recurrence: "once"}
	create(&reminder)
	completion := models.ReminderCompletion{UserID: b, ReminderID: &reminder.ID, ContactID: contact.ID, Message: "BSecretCompletion", CompletedAt: now}
	create(&completion)
	token := models.ApiToken{UserID: b, Name: "BSecretToken", TokenHash: "b-hash"}
	create(&token)
	webhook := models.Webhook{UserID: b, Name: "BSecretHook", URL: "https://example.com/hook", Secret: "s", Events: []string{"contact.created"}, IsActive: true}
	create(&webhook)
	create(&models.WebhookDelivery{WebhookID: webhook.ID, EventType: "contact.created", Payload: "{}"})
	calendar := models.CalendarSubscription{UserID: b, Name: "BSecretCalendar", URL: "https://example.com/cal.ics"}
	create(&calendar)
	create(&models.CalendarEventLink{SubscriptionID: calendar.ID, UserID: b, UID: "ev", ActivityID: activity.ID, ContentHash: "h"})
	connection := models.CardDAVConnection{UserID: b, BaseURL: "https://dav.example.com", AddressBookPath: "/ab/"}
	create(&connection)
	create(&models.CardDAVContactLink{ConnectionID: connection.ID, UserID: b, ContactID: contact.ID, RemoteUID: "r", RemotePath: "/ab/r.vcf"})
	create(&models.ContactDuplicateDismissal{UserID: b, ContactAID: contact.ID, ContactBID: other.ID})
	// A sign-in B approved and the app has not fetched yet; body() sends its user code.
	create(&models.DeviceAuthRequest{UserID: &b, DeviceCodeHash: "b-hash", UserCode: bUserCode, Name: "BSecretApp", Status: models.DeviceAuthApproved, CreatedAt: now, ExpiresAt: now.Add(time.Hour)})
	create(&models.IcsFeed{UserID: b, TokenHash: "b-feed-hash"})
	create(&models.ImmichConnection{UserID: b, BaseURL: "https://immich.example.com", APIKeyEncrypted: "enc"})

	e.ids = map[string]uint{
		"contacts": contact.ID, "activities": activity.ID, "gifts": gift.ID, "notes": note.ID, "images": image.ID,
		"relationships": relationship.ID, "employment-history": job.ID, "life-events": lifeEvent.ID,
		"reminders": reminder.ID, "reminder-completions": completion.ID,
		"api-tokens": token.ID, "webhooks": webhook.ID, "calendars": calendar.ID, "users": b,
		"carddav-connection": connection.ID, // only sent in the body
		"backups":            1,             // no row of B's: a backup is the server's, and A is no administrator
	}
}

// tables returns the tables that hold rows of their own. It leaves out the full-text indexes
// (FTS5 virtual tables and their shadow tables): triggers fill them from contacts, notes and
// activities, which the snapshot covers, and every search joins back to those tables. The read
// walk's search term is what checks that a search does not show B's rows.
func (e *isolationEnv) tables(t *testing.T) []string {
	t.Helper()
	var all []struct{ Name, SQL string }
	require.NoError(t, e.db.Raw("SELECT name, COALESCE(sql, '') AS sql FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name != 'schema_migrations' ORDER BY name").Scan(&all).Error)
	var virtual []string
	for _, tb := range all {
		if strings.HasPrefix(strings.ToUpper(tb.SQL), "CREATE VIRTUAL TABLE") {
			virtual = append(virtual, tb.Name)
		}
	}
	var out []string
	for _, tb := range all {
		derived := false
		for _, v := range virtual {
			if tb.Name == v || strings.HasPrefix(tb.Name, v+"_") {
				derived = true
			}
		}
		if !derived {
			out = append(out, tb.Name)
		}
	}
	return out
}

// instanceWide lists the tables whose rows belong to the instance and not to a user, and
// that no request reads or writes for one: there is nothing of B's in them to protect.
var instanceWide = map[string]bool{
	"trash_epoch": true, // one row: when this database got the trash (migration 60)
}

// pointer is a column that holds the id of a row in another table.
type pointer struct{ col, target string }

// columns returns every table with a user_id column, and per table the columns that point at
// a row of a table with a user_id: the declared foreign keys, plus the columns named
// *contact*_id, since some contact references (carddav_contact_links.contact_id, the
// duplicate-dismissal pair) declare no foreign key.
func (e *isolationEnv) columns(t *testing.T) (withUser []string, pointers map[string][]pointer) {
	t.Helper()
	tables := e.tables(t)
	owned := map[string]bool{}
	named := map[string][]string{}
	for _, table := range tables {
		var cols []struct{ Name string }
		require.NoError(t, e.db.Raw(fmt.Sprintf("PRAGMA table_info(%q)", table)).Scan(&cols).Error)
		for _, c := range cols {
			if name := c.Name; name == "user_id" {
				withUser = append(withUser, table)
				owned[table] = true
			} else if strings.Contains(name, "contact") && strings.HasSuffix(name, "_id") {
				named[table] = append(named[table], name)
			}
		}
	}
	pointers = map[string][]pointer{}
	for _, table := range tables {
		seen := map[string]bool{}
		var fks []struct {
			Table string
			From  string
		}
		require.NoError(t, e.db.Raw(fmt.Sprintf("PRAGMA foreign_key_list(%q)", table)).Scan(&fks).Error)
		for _, fk := range fks {
			if owned[fk.Table] && !seen[fk.From] {
				seen[fk.From] = true
				pointers[table] = append(pointers[table], pointer{fk.From, fk.Table})
			}
		}
		for _, col := range named[table] {
			if !seen[col] {
				pointers[table] = append(pointers[table], pointer{col, "contacts"})
			}
		}
	}
	return withUser, pointers
}

// snapshotConds returns, per table, the conditions that select the rows the snapshot holds.
func (e *isolationEnv) snapshotConds(t *testing.T) map[string][]string {
	t.Helper()
	withUser, pointers := e.columns(t)
	conds := map[string][]string{"users": {"id = @b"}}
	for _, table := range withUser {
		conds[table] = append(conds[table], "user_id = @b")
	}
	for table, ps := range pointers {
		for _, p := range ps {
			conds[table] = append(conds[table], fmt.Sprintf("%q IN (SELECT id FROM %q WHERE user_id = @b)", p.col, p.target))
		}
	}
	return conds
}

// snapshot renders B's user row, every row B owns, and every row, of anyone, that points at
// one of B's rows through a column columns() reports.
func (e *isolationEnv) snapshot(t *testing.T) string {
	t.Helper()
	conds := e.snapshotConds(t)
	tables := make([]string, 0, len(conds))
	for table := range conds {
		tables = append(tables, table)
	}
	sort.Strings(tables)

	var out strings.Builder
	for _, table := range tables {
		data, err := json.Marshal(e.snapshotRows(t, table, conds[table]))
		require.NoError(t, err)
		fmt.Fprintf(&out, "%s %s\n", table, data)
	}
	return out.String()
}

func (e *isolationEnv) snapshotRows(t *testing.T, table string, conds []string) []map[string]any {
	t.Helper()
	var rows []map[string]any
	query := fmt.Sprintf("SELECT * FROM %q WHERE %s ORDER BY rowid", table, strings.Join(conds, " OR "))
	require.NoError(t, e.db.Raw(query, map[string]any{"b": e.b.ID}).Scan(&rows).Error, table)
	return rows
}

// target is one request of the walk. aimed is set when a path parameter names one of B's rows.
type target struct {
	path  string
	aimed bool
}

// targets returns the requests that aim a route at B's rows. ok is false when a path
// parameter follows a segment the walk does not know. Every parameter is substituted with a
// numeric row id: NumericIDParamsMiddleware answers 400 to any other value under /api/v1, so
// a username or token parameter cannot exist there.
func (e *isolationEnv) targets(route string) (out []target, ok bool) {
	if strings.HasPrefix(route, "/carddav/") {
		// One wildcard route serves every CardDAV path, so the walk picks them: A's own address
		// book (where an unscoped listing would show B's contacts), B's contact reached through
		// it by UID and by id, B's group card reached through it by name, and B's address book itself, which the backend must refuse.
		id := strconv.Itoa(int(e.ids["contacts"]))
		return []target{
			{"/carddav/addressbooks/a/contacts/", false},
			{"/carddav/addressbooks/a/contacts/b-uid.vcf", false},
			{"/carddav/addressbooks/a/contacts/" + id + ".vcf", false},
			{"/carddav/addressbooks/a/contacts/b-list.vcf", false},
			{"/carddav/addressbooks/b/contacts/b-uid.vcf", true},
			{"/carddav/addressbooks/b/contacts/", true},
		}, true
	}
	if route == middleware.IcsFeedRoute {
		// The token in the path is the feed's only credential, and A does not have B's
		// (only its hash is stored): a token of the right shape must find nothing.
		return []target{{"/ics/" + strings.Repeat("A", 43) + ".ics", true}}, true
	}
	segments := strings.Split(route, "/")
	aimed := false
	for i, s := range segments {
		if !strings.HasPrefix(s, ":") {
			continue
		}
		id, known := e.ids[segments[i-1]]
		if !known {
			return nil, false
		}
		segments[i] = strconv.Itoa(int(id))
		aimed = true
	}
	return []target{{strings.Join(segments, "/"), aimed}}, true
}

// refuses checks the answer to a request aimed at B's data. The JSON API answers 403 or 404;
// go-webdav answers CardDAV with several codes, so there any non-2xx will do. That includes
// 500: the backend refuses an unknown or unsupported address book with a plain error, which
// go-webdav sends as 500, so a crash would pass here too. The snapshot still catches any write.
func refuses(path string, code int) bool {
	if strings.HasPrefix(path, "/carddav/") {
		return code < 200 || code >= 300
	}
	return code == http.StatusForbidden || code == http.StatusNotFound
}

// walk sends every route of the given methods as A, the public ones included, and calls check
// with each answer. It fails a request to a protected route that A's credentials did not get
// through, so a lockout cannot hollow out the walk.
func (e *isolationEnv) walk(t *testing.T, methods func(string) bool, check func(method string, tg target, w *httptest.ResponseRecorder)) int {
	t.Helper()
	walked := 0
	for _, route := range e.router.Routes() {
		key := routeKey(route)
		if !methods(route.Method) {
			continue
		}
		targets, ok := e.targets(route.Path)
		if !assert.True(t, ok, "%s: seed a row of B's for its path parameter and add it to isolationEnv.ids", key) {
			continue
		}
		for _, tg := range targets {
			walked++
			w := e.send(route.Method, tg.path)
			if !publicRoutes[key] {
				assert.NotContains(t, []int{http.StatusUnauthorized, http.StatusTooManyRequests}, w.Code,
					"%s %s: A's credentials did not get through, so the request proves nothing", route.Method, tg.path)
			}
			// OPTIONS only lists the allowed methods; it reads no data, whatever the path.
			if tg.aimed && route.Method != http.MethodOptions {
				assert.True(t, refuses(tg.path, w.Code), "%s %s aims at B's data and answered %d: %.300s", route.Method, tg.path, w.Code, w.Body.String())
			}
			check(route.Method, tg, w)
		}
	}
	return walked
}

// body carries every field the JSON routes require, with B's ids wherever a field names one
// of B's rows or B's user id, so a route that trusts the body over the owner shows up in the
// snapshot. Only the id field names in idFields are probed.
func (e *isolationEnv) body(path string) []byte {
	c1, c2 := e.ids["contacts"], e.contact2
	fields := map[string]any{
		"firstname": "Mine", "title": "Mine", "name": "Mine", "message": "Mine", "content": "Mine",
		"type": "Friend", "organization": "Mine", "date": time.Now().UTC().Format(time.RFC3339),
		"remind_at": time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339), "recurrence": "once",
		"contact_ids": []uint{c1, c2}, "activity_ids": []uint{e.ids["activities"]}, "image_ids": []uint{e.ids["images"]}, "image_id": e.ids["images"], "url": "https://127.0.0.1:1/x", "base_url": "https://127.0.0.1:1/",
		"address_book_path": "/ab/", "events": []string{"contact.created"}, "language": "de",
		"date_format": "iso", "mode": "all", "circles": []string{"x"}, "hide_empty_contact_fields": true,
		"names": []string{"x"}, "fields": []string{"email"}, "session_id": "b-session", "user_code": bUserCode, "api_token": "t", "mappings": []any{}, "actions": []any{},
		"person_id": "00000000-0000-4000-8000-000000000000", "status": "idea",
	} // No password fields, and the circle filter mode "all": either would hide CardDAV from A
	// for the rest of the walk.
	if strings.Contains(path, "/gifts") {
		fields["date"] = "2026" // a gift's date is a day, month or year, not a time
	}
	for name, id := range e.idFields() {
		fields[name] = id
	}
	data, _ := json.Marshal(fields)
	return data
}

// idFields are the request fields that name one of B's rows, or B. body() and the query string
// both carry them; a route that takes a row id under another name needs it added here.
func (e *isolationEnv) idFields() map[string]uint {
	c1, c2 := e.ids["contacts"], e.contact2
	return map[string]uint{
		"contact_id": c1, "related_contact_id": c2, "source_id": c2, "contact_a_id": c1, "contact_b_id": c2,
		"user_id": e.b.ID, "reminder_id": e.ids["reminders"], "webhook_id": e.ids["webhooks"],
		"subscription_id": e.ids["calendars"], "connection_id": e.ids["carddav-connection"], "activity_id": e.ids["activities"],
	}
}

// cardDAVBody returns a well-formed body for method, so a CardDAV request is refused for the
// data it aims at and not as malformed.
func cardDAVBody(method string) (body, contentType string) {
	const xml = `<?xml version="1.0" encoding="utf-8"?>`
	switch method {
	case "PROPFIND":
		return xml + `<D:propfind xmlns:D="DAV:"><D:allprop/></D:propfind>`, "application/xml"
	case "REPORT":
		return xml + `<C:addressbook-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:prop><D:getetag/><C:address-data/></D:prop></C:addressbook-query>`, "application/xml"
	case "MKCOL":
		return "", ""
	}
	return "BEGIN:VCARD\r\nVERSION:3.0\r\nUID:b-uid\r\nFN:Hacked\r\nN:Hacked;;;;\r\nEND:VCARD\r\n", "text/vcard"
}

func (e *isolationEnv) send(method, path string) *httptest.ResponseRecorder {
	// CardDAV signs in with a password: under /carddav/, and at "/", where a client
	// that knows only the host name looks for the account with PROPFIND.
	dav := strings.HasPrefix(path, "/carddav/") || method == "PROPFIND"
	if !dav {
		query := url.Values{"session_id": {"b-session"}, "search": {strings.ToLower(secret)}}
		for name, id := range e.idFields() {
			query.Set(name, strconv.Itoa(int(id)))
		}
		path += "?" + query.Encode()
	}
	return request(e.router, method, path, func(r *http.Request) {
		if dav {
			body, contentType := cardDAVBody(method)
			r.Body = io.NopCloser(strings.NewReader(body))
			r.Header.Set("Content-Type", contentType)
			r.Header.Set("Depth", "1")
			// COPY and MOVE cross books: from B's into A's, and from A's into B's.
			destination := "/carddav/addressbooks/b/contacts/moved.vcf"
			if strings.HasPrefix(path, "/carddav/addressbooks/b/") {
				destination = "/carddav/addressbooks/a/contacts/moved.vcf"
			}
			r.Header.Set("Destination", destination)
			r.SetBasicAuth("a", isolationPassword)
			return
		}
		body := e.body(path)
		if strings.Contains(path, "/life-events") {
			// A life event's date is a day, not the timestamp the other routes take.
			body = []byte(`{"type":"Wedding","date":"2020-05-17"}`)
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+e.token)
	})
}

func TestInvariants_NoMutatingRouteChangesAnotherUsersRows(t *testing.T) {
	e := newIsolationEnv(t)
	before := e.snapshot(t)

	walked := e.walk(t, func(m string) bool { return mutating[m] }, func(method string, tg target, w *httptest.ResponseRecorder) {
		assert.False(t, showsSecret(w.Body.String()), "%s %s shows B's data to A", method, tg.path)
		if _, listed := sessionKeyed[method+" "+tg.path]; !listed && strings.Contains(w.Body.String(), services.ImportSessionNotFound) {
			t.Errorf("%s %s looks up an import session: add it to sessionKeyed with the test that proves its isolation", method, tg.path)
		}
		// Stop at the first change: the rest of the walk would run against B's damaged rows.
		require.Equal(t, before, e.snapshot(t), "%s %s changed B's rows", method, tg.path)
		// The snapshot sees B's rows; a copy of B's data into anyone else's row shows up here.
		require.Empty(t, e.rowsOutsideBWithSecret(t), "%s %s copied B's data outside B's rows", method, tg.path)
	})
	assert.Greater(t, walked, 60, "the walk must see the real route table")
}

// The walk above aims path and body at B at once, so a route with an id in its path answers 404
// for the path and its body is never looked at. Here the path names A's own row and only the
// body or the query names B's.
func TestInvariants_OwnPathWithAnotherUsersIDIsRefused(t *testing.T) {
	e := newIsolationEnv(t)
	own := models.Contact{UserID: e.a.ID, Firstname: "Own"}
	require.NoError(t, e.db.Create(&own).Error)
	relationship := models.Relationship{UserID: e.a.ID, ContactID: own.ID, Name: "Own", Type: "Friend"}
	require.NoError(t, e.db.Create(&relationship).Error)
	before := e.snapshot(t)

	theirs := e.ids["contacts"]
	contact := fmt.Sprintf("/api/v1/contacts/%d", own.ID)
	related := map[string]any{"name": "x", "type": "Friend", "related_contact_id": theirs}
	date := time.Now().UTC().Format(time.RFC3339)
	for _, probe := range []struct {
		method, path string
		body         map[string]any
	}{
		{"GET", fmt.Sprintf("%s/merge-preview?source_id=%d", contact, theirs), nil},
		{"POST", contact + "/merge", map[string]any{"source_id": theirs}},
		{"POST", contact + "/relationships", related},
		{"PUT", fmt.Sprintf("%s/relationships/%d", contact, relationship.ID), related},
		{"POST", "/api/v1/contacts/duplicates/dismiss", map[string]any{"contact_a_id": own.ID, "contact_b_id": theirs}},
		{"POST", "/api/v1/activities", map[string]any{"title": "x", "date": date, "contact_ids": []uint{own.ID, theirs}}},
		{"POST", "/api/v1/notes", map[string]any{"content": "x", "date": date, "contact_id": theirs}},
	} {
		w := request(e.router, probe.method, probe.path, func(r *http.Request) {
			if probe.body != nil {
				data, err := json.Marshal(probe.body)
				require.NoError(t, err)
				r.Body = io.NopCloser(bytes.NewReader(data))
				r.Header.Set("Content-Type", "application/json")
			}
			r.Header.Set("Authorization", "Bearer "+e.token)
		})
		assert.Equal(t, http.StatusNotFound, w.Code, "%s %s: %s", probe.method, probe.path, w.Body.String())
		assert.False(t, showsSecret(w.Body.String()), "%s %s shows B's data to A", probe.method, probe.path)
		assert.Equal(t, before, e.snapshot(t), "%s %s changed B's rows or linked to them", probe.method, probe.path)
	}
}

// rowsOutsideBWithSecret returns "table: row" for every row, outside the ones the snapshot
// holds, that has the marker in any column.
func (e *isolationEnv) rowsOutsideBWithSecret(t *testing.T) []string {
	t.Helper()
	tables := e.tables(t)
	conds := e.snapshotConds(t)
	var found []string
	for _, table := range tables {
		query, args := fmt.Sprintf("SELECT * FROM %q", table), []any{}
		if c, ok := conds[table]; ok {
			// COALESCE: with a NULL pointer column the OR is NULL, and NOT NULL would drop the row.
			query += " WHERE NOT COALESCE(" + strings.Join(c, " OR ") + ", 0)"
			args = append(args, map[string]any{"b": e.b.ID})
		}
		var rows []map[string]any
		require.NoError(t, e.db.Raw(query, args...).Scan(&rows).Error, table)
		for _, row := range rows {
			data, err := json.Marshal(row)
			require.NoError(t, err)
			if showsSecret(string(data)) {
				found = append(found, table+": "+string(data))
			}
		}
	}
	return found
}

func TestInvariants_NoReadRouteShowsAnotherUsersRows(t *testing.T) {
	e := newIsolationEnv(t)

	walked := e.walk(t, func(m string) bool { return reads[m] }, func(method string, tg target, w *httptest.ResponseRecorder) {
		assert.False(t, showsSecret(w.Body.String()), "%s %s shows B's data to A", method, tg.path)
	})
	assert.Greater(t, walked, 30, "the walk must see the real route table")
}

func TestInvariants_EveryRouteMethodIsWalked(t *testing.T) {
	router, _ := newRouter(t, testConfig(), nil)
	registered := map[string]bool{}
	for _, route := range router.Routes() {
		registered[route.Method] = true
		assert.True(t, mutating[route.Method] || reads[route.Method],
			"%s is in neither walk: add %s to mutating or reads", routeKey(route), route.Method)
	}
	for _, set := range []map[string]bool{mutating, reads} {
		for method := range set {
			assert.True(t, registered[method], "no route uses %s: drop it from the walk's methods", method)
		}
	}
}

func TestInvariants_EveryUserTableIsSeededForTheWalk(t *testing.T) {
	e := newIsolationEnv(t)
	withUser, _ := e.columns(t)
	have := map[string]bool{}
	for _, table := range withUser {
		have[table] = true
		var n int64
		require.NoError(t, e.db.Table(table).Where("user_id = ?", e.b.ID).Count(&n).Error)
		_, exempt := unseeded[table]
		assert.False(t, n > 0 && exempt, "%s is seeded and in unseeded; drop it from unseeded", table)
		assert.True(t, n > 0 || exempt, "%s has a user_id but B has no row in it: seed one in isolationEnv.seed, or add it to unseeded with the reason", table)
	}
	for table := range unseeded {
		assert.True(t, have[table], "unseeded lists %s, which has no user_id column", table)
	}

	// After seeding, every row but A's user row is B's or hangs off B's, so the snapshot must
	// hold all of them. A table it misses (no user_id, no pointer columns() recognizes) is a
	// table the walk would not protect.
	conds := e.snapshotConds(t)
	for _, table := range e.tables(t) {
		if instanceWide[table] {
			continue
		}
		var total int64
		require.NoError(t, e.db.Table(table).Count(&total).Error)
		if table == "users" {
			total-- // A
		}
		var held int
		if c, ok := conds[table]; ok {
			held = len(e.snapshotRows(t, table, c))
		}
		assert.EqualValues(t, total, held, "the snapshot holds %d of the %d seeded rows in %s: give it a user_id, a foreign key, or a *contact*_id column", held, total, table)
	}
}

func TestInvariants_SessionKeyedRoutesNameTheirIsolationTest(t *testing.T) {
	router, _ := newRouter(t, testConfig(), nil)
	registered := map[string]bool{}
	for _, route := range router.Routes() {
		registered[routeKey(route)] = true
	}
	for key, p := range sessionKeyed {
		assert.True(t, registered[key], "sessionKeyed lists a route that does not exist: %s", key)
		parsed, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", p.file), nil, parser.SkipObjectResolution)
		if !assert.NoError(t, err, key) {
			continue
		}
		var fn *ast.FuncDecl
		for _, decl := range parsed.Decls {
			if f, ok := decl.(*ast.FuncDecl); ok && f.Recv == nil && f.Name.Name == p.test {
				fn = f
			}
		}
		if !assert.NotNil(t, fn, "%s: %s has no top-level test %s", key, p.file, p.test) {
			continue
		}
		assert.NotEmpty(t, fn.Body.List, "%s: %s is empty", key, p.test)
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && strings.HasPrefix(sel.Sel.Name, "Skip") {
				t.Errorf("%s: %s calls %s, so nothing proves the route's isolation", key, p.test, sel.Sel.Name)
			}
			return true
		})
	}
}
