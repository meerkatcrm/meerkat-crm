package carddav

import (
	"bytes"
	"context"
	"encoding/base64"
	"gorm.io/gorm"
	"image"
	"image/png"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"meerkat/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var longAgo = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func (s *server) contact(t *testing.T, uid string) models.Contact {
	t.Helper()
	var contact models.Contact
	require.NoError(t, s.db.Where("vcard_uid = ?", uid).First(&contact).Error)
	return contact
}

// servedCard backdates the contact and returns it with the card and ETag GET gives.
func (s *server) servedCard(t *testing.T, uid string) (models.Contact, string, string) {
	t.Helper()
	require.NoError(t, s.db.Model(&models.Contact{}).Where("vcard_uid = ?", uid).UpdateColumn("updated_at", longAgo).Error)
	got := s.get(uid)
	require.Equal(t, http.StatusOK, got.Code)
	return s.contact(t, uid), got.Body.String(), got.Header().Get("ETag")
}

func photoLine(t *testing.T, size int) string {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, size, size))))
	return "PHOTO;ENCODING=b;TYPE=PNG:" + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func richCard(t *testing.T) string {
	return vcardBody("c-1", "Dana", "Dunn",
		"TEL;TYPE=CELL:030 1234567", "EMAIL;TYPE=WORK,PREF:dana@example.com",
		"ADR;TYPE=HOME:;;Main St 1;Berlin;;10115;Germany", "NOTE:hello", "CATEGORIES:friends",
		"ORG:Acme;R&D", "TITLE:Boss", "BDAY:1990-05-01", "X-FOO:bar",
		"item1.TEL:+4930999", "item1.X-ABLabel:Boat", photoLine(t, 60))
}

func TestPutOfAnUnchangedCardLeavesTheContactUntouched(t *testing.T) {
	for name, create := range map[string]func(t *testing.T, s *server){
		"from a device": func(t *testing.T, s *server) {
			require.Equal(t, http.StatusCreated, s.put("c-1", richCard(t)).Code)
		},
		"made in Meerkat": func(t *testing.T, s *server) {
			require.NoError(t, s.db.Create(&models.Contact{UserID: s.alice.ID, VCardUID: "c-1", Firstname: "Dana",
				Emails: []models.ContactEmail{}, Phones: []models.ContactPhone{{Value: "+4930123"}}}).Error)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t)
			create(t, s)
			before, card, etag := s.servedCard(t, "c-1")

			w := s.put("c-1", card, "If-Match", etag)
			assertUpdated(t, w)

			assert.Equal(t, etag, w.Header().Get("ETag"))
			after := s.contact(t, "c-1")
			assert.True(t, after.UpdatedAt.Equal(longAgo), "updated_at moved to %s", after.UpdatedAt)
			assert.Equal(t, before, after)
		})
	}
}

func TestPutOfAChangedCardIsSaved(t *testing.T) {
	for name, edit := range map[string][2]string{
		"name":             {"N:Dunn;Dana", "N:Dunn;Dina"},
		"phone":            {"+4930999", "+4930998"},
		"phone label":      {"X-ABLabel:Boat", "X-ABLabel:Ship"},
		"email":            {"dana@example.com", "dina@example.com"},
		"email preference": {";TYPE=PREF", ""},
		"address":          {"Main St 1", "Main St 2"},
		"note":             {"NOTE:hello", "NOTE:bye"},
		"circles":          {"CATEGORIES:friends", "CATEGORIES:family"},
		"organization":     {"ORG:Acme", "ORG:Apex"},
		"birthday":         {"1990-05-01", "1990-05-02"},
		"unknown property": {"X-FOO:bar", "X-FOO:baz"},
		"new property":     {"END:VCARD", "X-NEW:1\r\nEND:VCARD"},
		"removed property": {"X-FOO:bar\r\n", ""},
		"photo":            {"PHOTO", ""},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t)
			require.Equal(t, http.StatusCreated, s.put("c-1", richCard(t)).Code)
			before, card, etag := s.servedCard(t, "c-1")
			card = strings.ReplaceAll(card, "\r\n ", "") // unfold
			if name == "photo" {
				start := strings.Index(card, "PHOTO")
				end := start + strings.Index(card[start:], "\r\n")
				card = card[:start] + photoLine(t, 40) + card[end:]
			} else {
				require.Contains(t, card, edit[0])
				card = strings.Replace(card, edit[0], edit[1], 1)
			}

			w := s.put("c-1", card, "If-Match", etag)
			assertUpdated(t, w)

			assert.NotEqual(t, etag, w.Header().Get("ETag"))
			after := s.contact(t, "c-1")
			assert.False(t, after.UpdatedAt.Equal(longAgo), "the change was not saved")
			if name == "photo" {
				assert.NotEqual(t, before.Photo, after.Photo)
			} else {
				assert.Equal(t, before.Photo, after.Photo, "the picture sent back as it was is not written again")
			}
		})
	}
}

// A save that cannot go through must not leave the new picture's files behind.
func TestPutWithANewPhotoThatFailsLeavesNoFile(t *testing.T) {
	s := newServer(t)
	require.Equal(t, http.StatusCreated, s.put("c-1", richCard(t)).Code)
	_, card, etag := s.servedCard(t, "c-1")
	card = strings.ReplaceAll(card, "\r\n ", "") // unfold
	start := strings.Index(card, "PHOTO")
	end := start + strings.Index(card[start:], "\r\n")
	card = card[:start] + photoLine(t, 40) + card[end:]
	stored, err := os.ReadDir(s.photos)
	require.NoError(t, err)

	require.NoError(t, s.db.Callback().Update().Before("gorm:update").Register("test:fail", func(db *gorm.DB) {
		_ = db.AddError(gorm.ErrInvalidDB)
	}))
	w := s.put("c-1", card, "If-Match", etag)

	require.GreaterOrEqual(t, w.Code, 400)
	after, err := os.ReadDir(s.photos)
	require.NoError(t, err)
	assert.Len(t, after, len(stored))
}

// A card that links its picture is fetched again on every write; the same picture
// must not count as a change.
func TestPutOfTheSameLinkedPhotoLeavesTheContactUntouched(t *testing.T) {
	picture := func(size int) []byte {
		var buf bytes.Buffer
		require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, size, size))))
		return buf.Bytes()
	}
	served := picture(60)
	t.Cleanup(func(original func(context.Context, string) ([]byte, string, error)) func() {
		return func() { fetchPhoto = original }
	}(fetchPhoto))
	fetchPhoto = func(context.Context, string) ([]byte, string, error) { return served, "image/png", nil }

	s := newServer(t)
	card := vcardBody("c-1", "Dana", "Dunn", "PHOTO;VALUE=URI:https://example.com/dana.png")
	require.Equal(t, http.StatusCreated, s.put("c-1", card).Code)
	before, _, etag := s.servedCard(t, "c-1")
	require.NotEmpty(t, before.Photo)
	stored, err := os.ReadDir(s.photos)
	require.NoError(t, err)

	w := s.put("c-1", card, "If-Match", etag)

	require.Less(t, w.Code, 300)
	assert.Equal(t, before, s.contact(t, "c-1"))
	after, err := os.ReadDir(s.photos)
	require.NoError(t, err)
	assert.Len(t, after, len(stored))

	served = picture(40)
	require.Less(t, s.put("c-1", card, "If-Match", etag).Code, 300)
	assert.NotEqual(t, before.Photo, s.contact(t, "c-1").Photo)
}
