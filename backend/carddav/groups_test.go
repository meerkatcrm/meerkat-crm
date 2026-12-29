package carddav

import (
	"net/http"
	"strings"
	"testing"

	"meerkat/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The card Apple Contacts writes for a list.
func appleList(uid, name string, members ...string) string {
	lines := []string{"BEGIN:VCARD", "VERSION:3.0", "PRODID:-//Apple Inc.//macOS 26.6//EN", "N:" + name, "FN:" + name,
		"X-ADDRESSBOOKSERVER-KIND:group"}
	for _, member := range members {
		lines = append(lines, "X-ADDRESSBOOKSERVER-MEMBER:urn:uuid:"+member)
	}
	return strings.Join(append(lines, "REV:2026-12-29T21:22:17Z", "UID:"+uid, "END:VCARD", ""), "\r\n")
}

// A list made in Apple Contacts is a card in the address book, and no contact.
func TestAGroupCardIsKeptForTheClientAndIsNoContact(t *testing.T) {
	s := newServer(t)
	require.Equal(t, http.StatusCreated, s.put("sam", vcardBody("sam", "Sam", "Member")).Code)

	created := s.put("LIST-1", appleList("LIST-1", "untitled list", "sam"))
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	etag := created.Header().Get("ETag")
	require.NotEmpty(t, etag)

	var contacts []models.Contact
	require.NoError(t, s.db.Unscoped().Where("user_id = ?", s.alice.ID).Find(&contacts).Error)
	require.Len(t, contacts, 1, "the list is not a contact, not even in the trash")
	assert.Equal(t, "Sam", contacts[0].Firstname)

	// The client finds its list again, as it wrote it.
	got := s.get("LIST-1")
	require.Equal(t, http.StatusOK, got.Code)
	assert.Equal(t, etag, got.Header().Get("ETag"))
	for _, line := range []string{"FN:untitled list", "X-ADDRESSBOOKSERVER-KIND:group", "X-ADDRESSBOOKSERVER-MEMBER:urn:uuid:sam", "UID:LIST-1"} {
		assert.Contains(t, got.Body.String(), line+"\r\n")
	}
	assert.Contains(t, s.addressBook(), "/contacts/LIST-1.vcf")
	all, token := s.syncReport(t, "")
	assert.Contains(t, all, "contacts/LIST-1.vcf</href><propstat>")

	// Renamed, with one more member: an update of the same card.
	assert.Equal(t, http.StatusPreconditionFailed, s.put("LIST-1", appleList("LIST-1", "Friends", "sam", "ada"), "If-Match", `"stale"`).Code)
	assertUpdated(t, s.put("LIST-1", appleList("LIST-1", "Friends", "sam", "ada"), "If-Match", etag))
	renamed := s.get("LIST-1")
	assert.Contains(t, renamed.Body.String(), "FN:Friends\r\n")
	assert.Contains(t, renamed.Body.String(), "urn:uuid:ada")
	assert.NotEqual(t, etag, renamed.Header().Get("ETag"))
	changed, token := s.syncReport(t, token)
	assert.Contains(t, changed, "contacts/LIST-1.vcf</href><propstat>")

	// Deleted in the client: gone, and the contacts stay.
	assert.Equal(t, http.StatusPreconditionFailed, s.do("DELETE", book+"LIST-1.vcf", "alice", alicePassword, "If-Match", etag).Code)
	assert.Equal(t, http.StatusNoContent, s.do("DELETE", book+"LIST-1.vcf", "alice", alicePassword).Code)
	assert.Equal(t, http.StatusNotFound, s.get("LIST-1").Code)
	gone, _ := s.syncReport(t, token)
	assert.Contains(t, gone, "contacts/LIST-1.vcf</href><status>HTTP/1.1 404 Not Found</status>")
	assert.Equal(t, http.StatusOK, s.get("sam").Code)
}

func TestAGroupAndAContactDoNotShareAName(t *testing.T) {
	s := newServer(t)
	require.Equal(t, http.StatusCreated, s.put("sam", vcardBody("sam", "Sam", "Member")).Code)
	require.Equal(t, http.StatusCreated, s.put("LIST-1", appleList("LIST-1", "Friends")).Code)

	assert.Equal(t, http.StatusConflict, s.put("sam", appleList("sam", "Friends")).Code)
	assert.Equal(t, http.StatusConflict, s.put("LIST-1", vcardBody("LIST-1", "Lis", "Tone")).Code)
	assert.Contains(t, s.get("sam").Body.String(), "FN:Sam Member")
	assert.Contains(t, s.get("LIST-1").Body.String(), "FN:Friends")
}

// A vCard 4.0 client's group, and another user's.
func TestGroupsBelongToTheirUser(t *testing.T) {
	s := newServer(t)
	body := "BEGIN:VCARD\r\nVERSION:4.0\r\nUID:g4\r\nKIND:group\r\nFN:Team\r\nMEMBER:urn:uuid:sam\r\nEND:VCARD\r\n"
	require.Equal(t, http.StatusCreated, s.put("g4", body).Code)
	assert.Contains(t, s.get("g4").Body.String(), "MEMBER:urn:uuid:sam")
	assert.NotContains(t, s.propfind("/carddav/addressbooks/bob/contacts/", "bob", "1").Body.String(), "g4.vcf")
	assert.Equal(t, http.StatusNotFound, s.do("GET", "/carddav/addressbooks/bob/contacts/g4.vcf", "bob", alicePassword).Code)
}
