package carddav

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"meerkat/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *server) report(body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("REPORT", "/carddav/addressbooks/alice/contacts/", strings.NewReader(body))
	req.SetBasicAuth("alice", alicePassword)
	req.Header.Set("Content-Type", "text/xml")
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	return w
}

// syncReport asks what changed since token, as Apple Contacts asks.
func (s *server) syncReport(t *testing.T, token string) (body, newToken string) {
	t.Helper()
	w := s.report(`<?xml version="1.0" encoding="UTF-8"?><A:sync-collection xmlns:A="DAV:"><A:sync-token>` + token +
		`</A:sync-token><A:sync-level>1</A:sync-level><A:prop><A:getetag/></A:prop></A:sync-collection>`)
	require.Equal(t, http.StatusMultiStatus, w.Code, w.Body.String())
	found := regexp.MustCompile(`<sync-token>([^<]+)</sync-token>`).FindStringSubmatch(w.Body.String())
	require.NotNil(t, found, w.Body.String())
	return w.Body.String(), found[1]
}

// Apple Contacts removes a contact of its own only when a sync report names it
// as gone: a listing without it is not enough.
func TestASyncReportNamesWhatChangedAndWhatIsGone(t *testing.T) {
	s := newServer(t)
	require.Equal(t, http.StatusCreated, s.put("stays", vcardBody("stays", "Sam", "Stays")).Code)
	require.Equal(t, http.StatusCreated, s.put("goes", vcardBody("goes", "Gil", "Goes")).Code)
	etag := s.put("changes", vcardBody("changes", "Cho", "Changes")).Header().Get("ETag")

	// The address book says that it has the report, and gives out a token.
	asked := httptest.NewRequest("PROPFIND", "/carddav/addressbooks/alice/contacts/", strings.NewReader(
		`<A:propfind xmlns:A="DAV:"><A:prop><C:getctag xmlns:C="http://calendarserver.org/ns/"/><A:sync-token/><A:supported-report-set/></A:prop></A:propfind>`))
	asked.SetBasicAuth("alice", alicePassword)
	asked.Header.Set("Depth", "0")
	asked.Header.Set("Content-Type", "text/xml")
	answer := httptest.NewRecorder()
	s.router.ServeHTTP(answer, asked)
	book := answer.Body.String()
	assert.NotContains(t, book, "404 Not Found")
	assert.Contains(t, book, `<sync-collection/>`)
	offered := regexp.MustCompile(`<sync-token xmlns="DAV:">([^<]+)</sync-token>`).FindStringSubmatch(book)
	require.NotNil(t, offered, book)

	// An empty token asks for everything.
	all, token := s.syncReport(t, "")
	for _, name := range []string{"stays", "goes", "changes"} {
		assert.Contains(t, all, "/carddav/addressbooks/alice/contacts/"+name+".vcf</href><propstat>")
	}
	assert.Contains(t, all, `<getetag>`+strings.ReplaceAll(etag, `"`, `&#34;`)+`</getetag>`)
	assert.Equal(t, offered[1], token, "the same state has the same token")

	// Nothing happened: nothing is reported.
	none, same := s.syncReport(t, token)
	assert.NotContains(t, none, "<response>")
	assert.Equal(t, token, same)

	assertUpdated(t, s.put("changes", vcardBody("changes", "Cho", "Changed")))
	require.Equal(t, http.StatusCreated, s.put("new", vcardBody("new", "Ned", "New")).Code)
	require.Equal(t, http.StatusNoContent, s.do("DELETE", "/carddav/addressbooks/alice/contacts/goes.vcf", "alice", alicePassword).Code)

	changes, next := s.syncReport(t, token)
	assert.NotEqual(t, token, next)
	assert.Contains(t, changes, "contacts/changes.vcf</href><propstat>")
	assert.Contains(t, changes, "contacts/new.vcf</href><propstat>")
	assert.Contains(t, changes, "contacts/goes.vcf</href><status>HTTP/1.1 404 Not Found</status>")
	assert.NotContains(t, changes, "stays.vcf")
	assert.NotContains(t, changes, "bobs-friend", "another user's contact is not in the report")

	// A client that was away since the first token still learns of all of it.
	late, _ := s.syncReport(t, offered[1])
	assert.Contains(t, late, "contacts/goes.vcf</href><status>HTTP/1.1 404 Not Found</status>")
}

// A contact that leaves the sync filter is gone for the client, though nothing
// about the contact changed.
func TestASyncReportFollowsTheSyncFilter(t *testing.T) {
	s := newServer(t)
	require.NoError(t, s.db.Create(&models.Contact{UserID: s.alice.ID, Firstname: "Fam", VCardUID: "fam", Circles: []string{"Family"}}).Error)
	require.NoError(t, s.db.Create(&models.Contact{UserID: s.alice.ID, Firstname: "Col", VCardUID: "work", Circles: []string{"Work"}}).Error)
	_, token := s.syncReport(t, "")

	require.NoError(t, s.db.Model(&models.User{}).Where("id = ?", s.alice.ID).
		Updates(models.User{CardDAVCircleMode: "include", CardDAVCircles: []string{"Family"}}).Error)
	changes, _ := s.syncReport(t, token)
	assert.Contains(t, changes, "contacts/work.vcf</href><status>HTTP/1.1 404 Not Found</status>")
	assert.NotContains(t, changes, "fam.vcf")
}

// RFC 6578, section 3.2: a token the server does not know is refused with the
// precondition that tells the client to start over.
func TestAnUnknownSyncTokenIsRefused(t *testing.T) {
	s := newServer(t)
	for _, token := range []string{"urn:meerkat:carddav:sync:0000", "http://example.com/sync/1"} {
		w := s.report(`<sync-collection xmlns="DAV:"><sync-token>` + token + `</sync-token><sync-level>1</sync-level><prop><getetag/></prop></sync-collection>`)
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.Contains(t, w.Body.String(), "<valid-sync-token/>")
	}
}

func TestOldSyncStatesArePruned(t *testing.T) {
	s := newServer(t)
	for i := 0; i < keptSyncStates+5; i++ {
		require.NoError(t, s.db.Create(&models.Contact{UserID: s.alice.ID, Firstname: "N", VCardUID: "n" + string(rune('a'+i%26)) + string(rune('a'+i/26))}).Error)
		s.syncReport(t, "")
	}
	var kept int64
	require.NoError(t, s.db.Model(&models.CardDAVSyncState{}).Where("user_id = ?", s.alice.ID).Count(&kept).Error)
	assert.EqualValues(t, keptSyncStates, kept)
}

// The other reports still reach go-webdav with their body.
func TestOtherReportsAreNotTakenForASyncReport(t *testing.T) {
	s := newServer(t)
	require.Equal(t, http.StatusCreated, s.put("one", vcardBody("one", "Ona", "One")).Code)
	w := s.report(`<C:addressbook-multiget xmlns="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><prop><getetag/><C:address-data/></prop>` +
		`<href>/carddav/addressbooks/alice/contacts/one.vcf</href></C:addressbook-multiget>`)
	require.Equal(t, http.StatusMultiStatus, w.Code)
	assert.Contains(t, w.Body.String(), "FN:Ona One")
}

// RFC 6578, section 3.5: a property the report does not give is answered as not
// found, so that the client fetches the cards itself.
func TestASyncReportSaysWhatItDoesNotGive(t *testing.T) {
	s := newServer(t)
	require.Equal(t, http.StatusCreated, s.put("one", vcardBody("one", "Ona", "One")).Code)
	w := s.report(`<sync-collection xmlns="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><sync-token/><sync-level>1</sync-level>` +
		`<prop><getetag/><C:address-data/></prop></sync-collection>`)
	require.Equal(t, http.StatusMultiStatus, w.Code)
	assert.Contains(t, w.Body.String(), `</getetag></prop><status>HTTP/1.1 200 OK</status></propstat>`+
		`<propstat><prop><address-data xmlns="urn:ietf:params:xml:ns:carddav"/></prop><status>HTTP/1.1 404 Not Found</status></propstat>`)
}
