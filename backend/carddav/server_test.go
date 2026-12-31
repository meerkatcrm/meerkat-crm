package carddav

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"meerkat/middleware"
	"meerkat/models"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type server struct {
	db     *gorm.DB
	router *gin.Engine
	alice  models.User
	photos string
}

const alicePassword = "Correct-horse-1!"

func newServer(t *testing.T) *server {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&models.User{}, &models.Contact{}, &models.CardDAVSyncState{}, &models.CardDAVGroup{}, &models.ApiToken{}, &models.EmploymentHistory{}, &models.LifeEvent{}, &models.Note{}, &models.Image{}, &models.Relationship{}, &models.Reminder{}, &models.Activity{}))
	hash, err := bcrypt.GenerateFromPassword([]byte(alicePassword), bcrypt.MinCost)
	require.NoError(t, err)
	alice := models.User{Username: "alice", Email: "alice@example.com", Password: string(hash)}
	bob := models.User{Username: "bob", Email: "bob@example.com", Password: string(hash)}
	require.NoError(t, db.Create(&alice).Error)
	require.NoError(t, db.Create(&bob).Error)
	require.NoError(t, db.Create(&models.Contact{UserID: bob.ID, Firstname: "Bobs", Lastname: "Friend", VCardUID: "bobs-friend"}).Error)

	t.Cleanup(func() {
		for _, id := range []string{"alice", "alice@example.com", "bob", "nobody"} {
			middleware.GetAccountRateLimiter().RecordSuccessfulLogin(id)
		}
	})

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/.well-known/carddav", WellKnownRedirect)
	g := r.Group("/carddav")
	g.Use(func(c *gin.Context) { c.Set("db", db); c.Next() })
	g.Use(BasicAuthMiddleware())
	photos := t.TempDir()
	handle := NewHandler(db, photos).GinHandler()
	g.Any("/*path", handle)
	for _, m := range []string{"PROPFIND", "REPORT", "MKCOL", "COPY", "MOVE"} {
		g.Handle(m, "/*path", handle)
	}
	return &server{db: db, router: r, alice: alice, photos: photos}
}

const allProps = `<?xml version="1.0"?><propfind xmlns="DAV:"><allprop/></propfind>`

func (s *server) do(method, path, user, password string, headers ...string) *httptest.ResponseRecorder {
	body := ""
	if method == "PROPFIND" {
		body = allProps
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if user != "" {
		req.SetBasicAuth(user, password)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	return w
}

func (s *server) propfind(path, user, depth string) *httptest.ResponseRecorder {
	return s.do("PROPFIND", path, user, alicePassword, "Depth", depth, "Content-Type", "application/xml")
}

func vcardBody(uid, given, family string, extra ...string) string {
	lines := []string{"BEGIN:VCARD", "VERSION:3.0", "UID:" + uid, "FN:" + given + " " + family, "N:" + family + ";" + given + ";;;"}
	lines = append(lines, extra...)
	return strings.Join(append(lines, "END:VCARD", ""), "\r\n")
}

func (s *server) put(uid, body string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("PUT", "/carddav/addressbooks/alice/contacts/"+uid+".vcf", strings.NewReader(body))
	req.SetBasicAuth("alice", alicePassword)
	req.Header.Set("Content-Type", "text/vcard")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	return w
}

// 201 would tell the client that it created a contact.
func assertUpdated(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	require.Equal(t, http.StatusNoContent, w.Code)
}

func (s *server) get(uid string) *httptest.ResponseRecorder {
	return s.do("GET", "/carddav/addressbooks/alice/contacts/"+uid+".vcf", "alice", alicePassword)
}

func (s *server) addressBook() string {
	return s.propfind("/carddav/addressbooks/alice/contacts/", "alice", "1").Body.String()
}

func TestAClientCreatesAndUpdatesAContactWithPut(t *testing.T) {
	s := newServer(t)

	created := s.put("new-uid", vcardBody("new-uid", "Carla", "Cole", "TEL:+4930123"))
	assert.Equal(t, http.StatusCreated, created.Code)
	etag := created.Header().Get("ETag")
	assert.NotEmpty(t, etag)

	got := s.get("new-uid")
	assert.Equal(t, http.StatusOK, got.Code)
	assert.Contains(t, got.Body.String(), "Carla")
	assert.Contains(t, got.Body.String(), "Cole")

	updated := s.put("new-uid", vcardBody("new-uid", "Carla", "Colt"), "If-Match", etag)
	assertUpdated(t, updated)
	assert.Contains(t, s.get("new-uid").Body.String(), "Colt")
	assert.NotEqual(t, etag, updated.Header().Get("ETag"), "a change gives a new ETag")
	assert.Equal(t, 1, strings.Count(s.addressBook(), "new-uid.vcf"), "the update did not create a second contact")
}

// macOS Contacts reads the privileges of the home set and saves every edit as a
// new card when write is missing there.
func TestTheHomeSetGrantsWriteToItsOwner(t *testing.T) {
	s := newServer(t)

	req := httptest.NewRequest("PROPFIND", "/carddav/addressbooks/alice/", strings.NewReader(
		`<propfind xmlns="DAV:"><prop><current-user-privilege-set/><resourcetype/></prop></propfind>`))
	req.SetBasicAuth("alice", alicePassword)
	req.Header.Set("Depth", "1")
	req.Header.Set("Content-Type", "application/xml")
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	home, _, _ := strings.Cut(w.Body.String(), "</response>")
	require.Contains(t, home, "<privilege><write/></privilege>")
	require.NotContains(t, home, "404 Not Found")
}

func TestAStalePutIsRefusedAndKeepsTheServerVersion(t *testing.T) {
	s := newServer(t)
	first := s.put("c-1", vcardBody("c-1", "Dana", "Dunn"))
	require.Equal(t, http.StatusCreated, first.Code)
	stale := first.Header().Get("ETag")
	assertUpdated(t, s.put("c-1", vcardBody("c-1", "Dana", "Dunne"), "If-Match", stale))

	conflict := s.put("c-1", vcardBody("c-1", "Dana", "Overwritten"), "If-Match", stale)
	assert.Equal(t, http.StatusPreconditionFailed, conflict.Code)
	body := s.get("c-1").Body.String()
	assert.Contains(t, body, "Dunne")
	assert.NotContains(t, body, "Overwritten")
}

func TestPutThatMustCreateRefusesAnExistingContact(t *testing.T) {
	s := newServer(t)
	require.Equal(t, http.StatusCreated, s.put("c-2", vcardBody("c-2", "Eli", "East")).Code)

	w := s.put("c-2", vcardBody("c-2", "Eli", "Overwritten"), "If-None-Match", "*")
	assert.Equal(t, http.StatusPreconditionFailed, w.Code)
	assert.NotContains(t, s.get("c-2").Body.String(), "Overwritten")

	fresh := s.put("c-3", vcardBody("c-3", "Fay", "Fox"), "If-None-Match", "*")
	assert.Equal(t, http.StatusCreated, fresh.Code)
}

func TestPutThatMustCreateRefusesAnExistingContactWithoutAStoredETag(t *testing.T) {
	s := newServer(t)
	require.Equal(t, http.StatusCreated, s.put("c-6", vcardBody("c-6", "Gil", "Gold")).Code)
	require.NoError(t, s.db.Model(&models.Contact{}).Where("vcard_uid = ?", "c-6").UpdateColumn("etag", "").Error)

	w := s.put("c-6", vcardBody("c-6", "Gil", "Overwritten"), "If-None-Match", "*")
	assert.Equal(t, http.StatusPreconditionFailed, w.Code)
	assert.NotContains(t, s.get("c-6").Body.String(), "Overwritten")
}

func TestPutWithIfMatchAnyUpdatesAnExistingContactWithoutAStoredETag(t *testing.T) {
	s := newServer(t)
	require.Equal(t, http.StatusCreated, s.put("c-7", vcardBody("c-7", "Hal", "Hart")).Code)
	require.NoError(t, s.db.Model(&models.Contact{}).Where("vcard_uid = ?", "c-7").UpdateColumn("etag", "").Error)

	assertUpdated(t, s.put("c-7", vcardBody("c-7", "Hal", "Updated"), "If-Match", "*"))
	assert.Contains(t, s.get("c-7").Body.String(), "Updated")
}

func TestPutThatMustUpdateRefusesAMissingContact(t *testing.T) {
	s := newServer(t)
	w := s.put("ghost", vcardBody("ghost", "Gus", "Gray"), "If-Match", `"anything"`)
	assert.Equal(t, http.StatusPreconditionFailed, w.Code)
	assert.Equal(t, http.StatusNotFound, s.get("ghost").Code)
}

func TestADeletedContactLeavesTheAddressBookAndGoesToTheTrash(t *testing.T) {
	s := newServer(t)
	require.Equal(t, http.StatusCreated, s.put("c-4", vcardBody("c-4", "Hana", "Hill")).Code)
	require.Contains(t, s.addressBook(), "c-4")

	w := s.do("DELETE", "/carddav/addressbooks/alice/contacts/c-4.vcf", "alice", alicePassword)
	assert.Equal(t, http.StatusNoContent, w.Code)

	assert.NotContains(t, s.addressBook(), "c-4")
	assert.Equal(t, http.StatusNotFound, s.get("c-4").Code)
	var trashed models.Contact
	require.NoError(t, s.db.Unscoped().Where("user_id = ? AND vcard_uid = ?", s.alice.ID, "c-4").First(&trashed).Error)
	assert.True(t, trashed.DeletedAt.Valid, "the contact is in the trash, not gone")
}

func TestMissingContactsAnswerNotFound(t *testing.T) {
	s := newServer(t)
	assert.Equal(t, http.StatusNotFound, s.get("nobody-here").Code)
	assert.Equal(t, http.StatusNotFound, s.do("DELETE", "/carddav/addressbooks/alice/contacts/nobody-here.vcf", "alice", alicePassword).Code)
}

func TestAVCardWithAPhotoGivesTheContactAPhoto(t *testing.T) {
	s := newServer(t)
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 60, 60))))
	photo := "PHOTO;ENCODING=b;TYPE=PNG:" + base64.StdEncoding.EncodeToString(buf.Bytes())

	assert.Equal(t, http.StatusCreated, s.put("c-5", vcardBody("c-5", "Ivo", "Ives", photo)).Code)

	assert.Contains(t, s.get("c-5").Body.String(), "PHOTO", "the client gets the profile picture back")
}

func TestAnotherUsersAddressBookPathAnswersNotFound(t *testing.T) {
	s := newServer(t)
	// alice holds a contact under the same UID as bob's, so a request that
	// ignored the username in the path would find, change or delete hers.
	require.Equal(t, http.StatusCreated, s.put("bobs-friend", vcardBody("bobs-friend", "Alices", "Friend")).Code)
	var before models.Contact
	require.NoError(t, s.db.Where("vcard_uid = ? AND user_id <> ?", "bobs-friend", s.alice.ID).First(&before).Error)

	for _, uid := range []string{"bobs-friend", "brand-new"} {
		target := "/carddav/addressbooks/bob/contacts/" + uid + ".vcf"
		t.Run(uid, func(t *testing.T) {
			req := httptest.NewRequest("PUT", target, strings.NewReader(vcardBody(uid, "Mallory", "Moved")))
			req.SetBasicAuth("alice", alicePassword)
			req.Header.Set("Content-Type", "text/vcard")
			put := httptest.NewRecorder()
			s.router.ServeHTTP(put, req)
			assert.Equal(t, http.StatusNotFound, put.Code, "PUT")

			get := s.do("GET", target, "alice", alicePassword)
			assert.Equal(t, http.StatusNotFound, get.Code, "GET")
			assert.NotContains(t, get.Body.String(), "BEGIN:VCARD")

			assert.Equal(t, http.StatusNotFound, s.do("DELETE", target, "alice", alicePassword).Code, "DELETE")
		})
	}

	// A path that climbs out of alice's address book is judged after cleaning.
	assert.Equal(t, http.StatusNotFound, s.do("GET", "/carddav/addressbooks/alice/contacts/../../bob/contacts/bobs-friend.vcf", "alice", alicePassword).Code)

	var after models.Contact
	require.NoError(t, s.db.Where("id = ?", before.ID).First(&after).Error)
	assert.Equal(t, before.Firstname, after.Firstname, "bob's contact is unchanged")
	assert.Equal(t, before.ETag, after.ETag)
	assert.Equal(t, before.UpdatedAt, after.UpdatedAt)

	mine := s.get("bobs-friend")
	assert.Equal(t, http.StatusOK, mine.Code, "alice's own contact survives")
	assert.Contains(t, mine.Body.String(), "Alices")
	assert.NotContains(t, mine.Body.String(), "Mallory")
	assert.NotContains(t, s.addressBook(), "brand-new", "nothing was created in alice's address book")
}

func (s *server) request(method, path, depth, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.SetBasicAuth("alice", alicePassword)
	req.Header.Set("Depth", depth)
	req.Header.Set("Content-Type", "application/xml")
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	return w
}

const ctagRequest = `<propfind xmlns="DAV:" xmlns:CS="http://calendarserver.org/ns/"><prop><CS:getctag/><resourcetype/></prop></propfind>`

var ctagValue = regexp.MustCompile(`<getctag xmlns="http://calendarserver.org/ns/">([^<]+)</getctag>`)

func (s *server) ctag(t *testing.T, path, depth string) string {
	t.Helper()
	w := s.request("PROPFIND", path, depth, ctagRequest)
	require.Equal(t, http.StatusMultiStatus, w.Code)
	found := ctagValue.FindStringSubmatch(w.Body.String())
	require.NotNil(t, found, "no ctag in:\n%s", w.Body.String())
	return found[1]
}

// With a ctag a client asks one question to learn that nothing changed. Without
// one it lists every card on each sync.
func TestTheAddressBookHasACTagThatChangesWithItsContacts(t *testing.T) {
	s := newServer(t)
	const book = "/carddav/addressbooks/alice/contacts/"

	empty := s.ctag(t, book, "0")
	assert.Equal(t, empty, s.ctag(t, book, "0"), "nothing changed")
	assert.NotContains(t, s.request("PROPFIND", book, "0", ctagRequest).Body.String(), "404 Not Found")
	assert.Equal(t, empty, s.ctag(t, "/carddav/addressbooks/alice/", "1"), "the home set lists the address book with the same ctag")

	require.Equal(t, http.StatusCreated, s.put("c-1", vcardBody("c-1", "Carla", "Cole")).Code)
	added := s.ctag(t, book, "0")
	assert.NotEqual(t, empty, added, "a contact was added")

	assertUpdated(t, s.put("c-1", vcardBody("c-1", "Carla", "Colt")))
	changed := s.ctag(t, book, "0")
	assert.NotEqual(t, added, changed, "a contact was changed")

	require.Less(t, s.do("DELETE", book+"c-1.vcf", "alice", alicePassword).Code, 300)
	assert.NotEqual(t, changed, s.ctag(t, book, "0"), "a contact was deleted")
}

// Some clients ask for every card with a query that has no filter.
func TestAQueryWithoutAFilterReturnsEveryContact(t *testing.T) {
	s := newServer(t)
	require.Equal(t, http.StatusCreated, s.put("c-1", vcardBody("c-1", "Carla", "Cole")).Code)
	require.Equal(t, http.StatusCreated, s.put("c-2", vcardBody("c-2", "Dan", "Dole")).Code)

	for name, filter := range map[string]string{"no filter": "", "empty filter": "<C:filter/>"} {
		t.Run(name, func(t *testing.T) {
			w := s.request("REPORT", "/carddav/addressbooks/alice/contacts/", "1",
				`<C:addressbook-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:prop><D:getetag/><C:address-data/></D:prop>`+filter+`</C:addressbook-query>`)
			require.Equal(t, http.StatusMultiStatus, w.Code)
			assert.Contains(t, w.Body.String(), "c-1.vcf")
			assert.Contains(t, w.Body.String(), "c-2.vcf")
		})
	}

	// A filter still filters.
	w := s.request("REPORT", "/carddav/addressbooks/alice/contacts/", "1",
		`<C:addressbook-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:prop><D:getetag/></D:prop>`+
			`<C:filter><C:prop-filter name="FN"><C:text-match match-type="contains">Carla</C:text-match></C:prop-filter></C:filter></C:addressbook-query>`)
	assert.Contains(t, w.Body.String(), "c-1.vcf")
	assert.NotContains(t, w.Body.String(), "c-2.vcf")
}
