package services

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"meerkat/immich"
	"meerkat/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	immichAda   = "00000000-0000-4000-8000-00000000000a"
	immichBob   = "00000000-0000-4000-8000-00000000000b"
	immichTwin1 = "00000000-0000-4000-8000-00000000000c"
	immichTwin2 = "00000000-0000-4000-8000-00000000000d"
)

// fakeImmich serves four people: Ada has a birthday, Bob has none, and two share a name.
// It records the birthdays written to it.
func fakeImmich(t *testing.T) (*immich.Client, map[string]string) {
	t.Helper()
	var picture bytes.Buffer
	require.NoError(t, png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 8, 8))))
	written := map[string]string{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/people", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "key", r.Header.Get("x-api-key"))
		w.Write([]byte(`{"hasNextPage":false,"people":[
			{"id":"` + immichAda + `","name":"ada  LOVELACE","birthDate":"1815-12-10"},
			{"id":"` + immichBob + `","name":"Bob Builder","birthDate":null},
			{"id":"` + immichTwin1 + `","name":"Tim Twin","birthDate":null},
			{"id":"` + immichTwin2 + `","name":"Tim Twin","birthDate":null}]}`))
	})
	mux.HandleFunc("GET /api/people/{id}/thumbnail", func(w http.ResponseWriter, _ *http.Request) {
		w.Write(picture.Bytes())
	})
	mux.HandleFunc("PATCH /api/people/{id}", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ BirthDate string }
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		written[r.PathValue("id")] = body.BirthDate
		w.Write([]byte(`{}`))
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	client, err := immich.NewClient(server.URL+"/api/", "key", false)
	require.NoError(t, err)
	return client, written
}

func TestImmichSyncSkipsAPictureItCannotRead(t *testing.T) {
	db := setupTestDB(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, immichBob+"/thumbnail"):
			w.Write([]byte("not a picture"))
		case strings.HasSuffix(r.URL.Path, "/thumbnail"): // empty
		default:
			w.Write([]byte(`{"people":[{"id":"` + immichBob + `","name":"Bob Builder"},{"id":"` + immichAda + `","name":"Ada Lovelace","birthDate":"1815-12-10"}]}`))
		}
	}))
	t.Cleanup(server.Close)
	client, err := immich.NewClient(server.URL, "key", false)
	require.NoError(t, err)
	require.NoError(t, db.Create(&models.Contact{UserID: 1, Firstname: "Bob", Lastname: "Builder"}).Error)
	require.NoError(t, db.Create(&models.Contact{UserID: 1, Firstname: "Ada", Lastname: "Lovelace"}).Error)

	sync := &ImmichSync{DB: db, Client: client, PhotoDir: t.TempDir()}
	require.NoError(t, sync.Run(context.Background(), 1))
	assert.Equal(t, ImmichSyncStats{Linked: 2, BirthdaysImported: 1}, sync.Stats)
}

func TestImmichSyncGoesOnWhenTheKeyMayNotWrite(t *testing.T) {
	db := setupTestDB(t)
	photo := []byte{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method != http.MethodGet:
			w.WriteHeader(http.StatusForbidden)
		case strings.HasSuffix(r.URL.Path, "/thumbnail"):
			w.Write(photo)
		default:
			w.Write([]byte(`{"people":[{"id":"` + immichBob + `","name":"Bob Builder"},{"id":"` + immichAda + `","name":"Ada Lovelace"}]}`))
		}
	}))
	t.Cleanup(server.Close)
	var picture bytes.Buffer
	require.NoError(t, png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 8, 8))))
	photo = picture.Bytes()
	client, err := immich.NewClient(server.URL, "key", false)
	require.NoError(t, err)
	require.NoError(t, db.Create(&models.Contact{UserID: 1, Firstname: "Bob", Lastname: "Builder", Birthday: "1990-05-06"}).Error)
	require.NoError(t, db.Create(&models.Contact{UserID: 1, Firstname: "Ada", Lastname: "Lovelace", Birthday: "1815-12-10"}).Error)

	sync := &ImmichSync{DB: db, Client: client, PhotoDir: t.TempDir(), PushBirthdays: true}
	assert.ErrorIs(t, sync.Run(context.Background(), 1), ErrImmichWriteRefused)
	assert.Equal(t, ImmichSyncStats{Linked: 2, Photos: 2}, sync.Stats, "the person after the refused write is still done")
}

func TestImmichSyncLinksByUniqueNameAndFillsWhatIsMissing(t *testing.T) {
	db := setupTestDB(t)
	client, written := fakeImmich(t)
	ada := models.Contact{UserID: 1, Firstname: "Ada", Lastname: "Lovelace"}
	bob := models.Contact{UserID: 1, Firstname: "Bob", Lastname: "Builder", Birthday: "1990-05-06", Photo: "kept.jpg"}
	tim := models.Contact{UserID: 1, Firstname: "Tim", Lastname: "Twin"}
	stranger := models.Contact{UserID: 2, Firstname: "Ada", Lastname: "Lovelace"}
	for _, c := range []*models.Contact{&ada, &bob, &tim, &stranger} {
		require.NoError(t, db.Create(c).Error)
	}

	sync := &ImmichSync{DB: db, Client: client, PhotoDir: t.TempDir(), PushBirthdays: true}
	require.NoError(t, sync.Run(context.Background(), 1))

	assert.Equal(t, ImmichSyncStats{Linked: 2, Photos: 1, BirthdaysImported: 1, BirthdaysExported: 1}, sync.Stats)
	reload := func(c *models.Contact) { require.NoError(t, db.First(c, c.ID).Error) }
	for _, c := range []*models.Contact{&ada, &bob, &tim, &stranger} {
		reload(c)
	}
	assert.Equal(t, immichAda, ada.ImmichPersonID)
	assert.Equal(t, "1815-12-10", ada.Birthday)
	assert.True(t, strings.HasSuffix(ada.Photo, "_photo.jpg"), "Ada had no photo and gets the person's")
	assert.Equal(t, immichBob, bob.ImmichPersonID)
	assert.Equal(t, "kept.jpg", bob.Photo, "a contact's own photo stays")
	assert.Equal(t, map[string]string{immichBob: "1990-05-06"}, written)
	assert.Empty(t, tim.ImmichPersonID, "two people of the same name: no guess")
	assert.Empty(t, stranger.ImmichPersonID, "another user's contact is not touched")
	assert.Empty(t, stranger.Birthday)
}

// A contact read before a sync linked it and saved after must not write the old,
// empty link back: every save of a whole contact goes through OmitImmichLink.
func TestSavingAWholeContactKeepsItsImmichLink(t *testing.T) {
	db := setupTestDB(t)
	contact := models.Contact{UserID: 1, Firstname: "Ada"}
	require.NoError(t, db.Create(&contact).Error)
	stale := contact
	require.NoError(t, db.Model(&contact).UpdateColumn("immich_person_id", "person").Error)

	stale.Nickname = "Countess"
	require.NoError(t, db.Scopes(models.OmitImmichLink).Save(&stale).Error)

	var stored models.Contact
	require.NoError(t, db.First(&stored, contact.ID).Error)
	assert.Equal(t, "person", stored.ImmichPersonID)
	assert.Equal(t, "Countess", stored.Nickname)
}

// A link the user removed by hand is not made again by name.
func TestImmichSyncLeavesALinkRemovedByHandAlone(t *testing.T) {
	db := setupTestDB(t)
	client, _ := fakeImmich(t)
	require.NoError(t, db.Create(&models.Contact{UserID: 1, Firstname: "Ada", Lastname: "Lovelace", ImmichUnlinked: true}).Error)
	require.NoError(t, db.Create(&models.Contact{UserID: 1, Firstname: "Bob", Lastname: "Builder"}).Error)

	sync := &ImmichSync{DB: db, Client: client, PhotoDir: t.TempDir()}
	require.NoError(t, sync.Run(context.Background(), 1))
	assert.Equal(t, 1, sync.Stats.Linked)
	var ada models.Contact
	require.NoError(t, db.First(&ada, "firstname = ?", "Ada").Error)
	assert.Empty(t, ada.ImmichPersonID)
}
