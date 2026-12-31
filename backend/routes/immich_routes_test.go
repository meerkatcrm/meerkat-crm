package routes

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"meerkat/middleware"
	"meerkat/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	immichAda   = "00000000-0000-4000-8000-00000000000a"
	immichBob   = "00000000-0000-4000-8000-00000000000b"
	immichPhoto = "00000000-0000-4000-8000-0000000000f2"
)

// Immich through the real route table, against a server that knows two people and
// the key "good": the connection, a sync, and a contact's link to a person.
func TestImmich(t *testing.T) {
	var picture bytes.Buffer
	require.NoError(t, png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 8, 8))))
	immich := http.NewServeMux()
	var photosRefused atomic.Bool // the key lacks the permissions for photos
	immich.HandleFunc("GET /api/people", func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"people":[{"id":"` + immichAda + `","name":"Ada Lovelace","birthDate":"1815-12-10"},
			{"id":"` + immichBob + `","name":"Bob Builder","birthDate":null},
			{"id":"00000000-0000-4000-8000-00000000000c","name":"","birthDate":null}]}`))
	})
	immich.HandleFunc("GET /api/people/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != immichBob {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Write([]byte(`{"id":"` + immichBob + `","name":"Bob Builder","birthDate":"1990-05-06"}`))
	})
	immich.HandleFunc("GET /api/people/{id}/thumbnail", func(w http.ResponseWriter, _ *http.Request) { w.Write(picture.Bytes()) })
	// Three photos around the night of 2 May: by the camera's clock one each on the
	// 1st, the 2nd and the 3rd. Ada is in the second only.
	immich.HandleFunc("POST /api/search/metadata", func(w http.ResponseWriter, r *http.Request) {
		var query struct {
			PersonIDs []string `json:"personIds"`
			Page      int      `json:"page"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&query))
		switch {
		case len(query.PersonIDs) > 0:
			assert.Equal(t, []string{immichAda}, query.PersonIDs)
			w.Write([]byte(`{"assets":{"nextPage":null,"items":[{"id":"` + immichPhoto + `","originalFileName":"b.jpg","localDateTime":"2024-05-02T12:00:00.000Z"},
				{"id":"00000000-0000-4000-8000-0000000000f4","originalFileName":"undated.jpg"}]}}`))
		case query.Page == 1:
			// Only a photo of the day before: the next page is read for the answer.
			w.Write([]byte(`{"assets":{"nextPage":"2","items":[{"id":"00000000-0000-4000-8000-0000000000f1","originalFileName":"a.jpg","localDateTime":"2024-05-01T23:50:00.000Z","fileCreatedAt":"2024-05-02T06:50:00.000Z"}]}}`))
		default:
			w.Write([]byte(`{"assets":{"nextPage":null,"items":[
				{"id":"` + immichPhoto + `","originalFileName":"b.jpg","localDateTime":"2024-05-02T12:00:00.000Z"},
				{"id":"00000000-0000-4000-8000-0000000000f3","originalFileName":"c.jpg","localDateTime":"2024-05-03T00:10:00.000Z","fileCreatedAt":"2024-05-02T22:10:00.000Z"}]}}`))
		}
	})
	immich.HandleFunc("GET /api/assets/{id}/thumbnail", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != immichPhoto {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Write(picture.Bytes())
	})
	immich.HandleFunc("GET /api/server/config", func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"externalDomain":"https://photos.example.com/"}`))
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "good" && r.URL.Path != "/api/server/config" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if photosRefused.Load() && !strings.HasPrefix(r.URL.Path, "/api/people") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		immich.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)

	cfg := testConfig()
	cfg.ProfilePhotoDir = t.TempDir()
	router, db := newRouter(t, cfg, nil)
	require.NoError(t, db.AutoMigrate(&models.ImmichConnection{}, &models.EmploymentHistory{}, &models.LifeEvent{}, &models.Relationship{}, &models.Note{}, &models.Image{}, &models.Activity{}, &models.Reminder{}))
	as := map[string]string{}
	for _, name := range []string{"a", "b"} {
		user := models.User{Username: name, Email: name + "@example.com", Password: "x"}
		require.NoError(t, db.Create(&user).Error)
		require.NoError(t, db.Create(&models.Contact{UserID: user.ID, Firstname: "Ada", Lastname: "Lovelace"}).Error)
		token, err := middleware.GenerateToken(user, cfg, time.Now())
		require.NoError(t, err)
		as[name] = token
	}
	require.NoError(t, db.Create(&models.Contact{UserID: 1, Firstname: "Robert", Lastname: "Builder", Photo: "own.jpg"}).Error)

	// call sends a request as the user and decodes the answer into out, when given.
	call := func(user, method, path string, body, out any) int {
		t.Helper()
		w := request(router, method, "/api/v1"+path, func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+as[user])
			if body != nil {
				encoded, _ := json.Marshal(body)
				r.Body = io.NopCloser(bytes.NewReader(encoded))
				r.Header.Set("Content-Type", "application/json")
			}
		})
		if out != nil {
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), out), w.Body.String())
		}
		if w.Code >= 500 && w.Code != http.StatusServiceUnavailable {
			t.Log(w.Body.String())
		}
		return w.Code
	}
	type connection struct {
		Connected     bool   `json:"connected"`
		BaseURL       string `json:"base_url"`
		WebURL        string `json:"web_url"`
		PushBirthdays bool   `json:"push_birthdays"`
		SyncRunning   bool   `json:"sync_running"`
		LastSyncError string `json:"last_sync_error"`
		LastSyncStats *struct {
			Linked int `json:"linked"`
			Photos int `json:"photos"`
		} `json:"last_sync_stats"`
	}
	type contact struct {
		ImmichPersonID string `json:"immich_person_id"`
		Birthday       string `json:"birthday"`
		Photo          string `json:"photo"`
	}
	connect := map[string]any{"base_url": server.URL + "/api", "api_key": "good"}

	// Nothing works before a connection exists, and a wrong key makes none.
	var conn connection
	require.Equal(t, http.StatusOK, call("a", http.MethodGet, "/immich/connection", nil, &conn))
	assert.False(t, conn.Connected)
	assert.Equal(t, http.StatusNotFound, call("a", http.MethodPost, "/immich/sync", nil, nil))
	assert.Equal(t, http.StatusNotFound, call("a", http.MethodGet, "/immich/people", nil, nil))
	assert.Equal(t, http.StatusServiceUnavailable, call("a", http.MethodPut, "/immich/connection", map[string]any{"base_url": server.URL, "api_key": "bad"}, nil))
	assert.Equal(t, http.StatusBadRequest, call("a", http.MethodPut, "/immich/connection", map[string]any{"base_url": server.URL}, nil))
	assert.Equal(t, http.StatusBadRequest, call("a", http.MethodPut, "/immich/connection", map[string]any{"base_url": "ftp://x", "api_key": "good"}, nil))

	require.Equal(t, http.StatusOK, call("a", http.MethodPut, "/immich/connection", connect, &conn))
	assert.True(t, conn.Connected)
	assert.Equal(t, server.URL, conn.BaseURL, "stored without the /api suffix")
	assert.Equal(t, "https://photos.example.com", conn.WebURL, "the external domain Immich reports")
	var stored models.ImmichConnection
	require.NoError(t, db.First(&stored).Error)
	assert.NotContains(t, stored.APIKeyEncrypted, "good")

	// An empty key keeps the stored one, but never for another server.
	require.Equal(t, http.StatusOK, call("a", http.MethodPut, "/immich/connection", map[string]any{"base_url": server.URL, "push_birthdays": true}, &conn))
	assert.True(t, conn.PushBirthdays)
	assert.Equal(t, "https://photos.example.com", conn.WebURL)
	other := strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	assert.Equal(t, http.StatusBadRequest, call("a", http.MethodPut, "/immich/connection", map[string]any{"base_url": other}, nil))

	// A sync links by name and fills in what the contact lacks. B has no connection:
	// B's contact of the same name stays as it is.
	require.Equal(t, http.StatusAccepted, call("a", http.MethodPost, "/immich/sync", nil, nil))
	require.Eventually(t, func() bool {
		call("a", http.MethodGet, "/immich/connection", nil, &conn)
		return !conn.SyncRunning && conn.LastSyncStats != nil
	}, 5*time.Second, 10*time.Millisecond)
	assert.Empty(t, conn.LastSyncError)
	assert.Equal(t, 1, conn.LastSyncStats.Linked)
	assert.Equal(t, 1, conn.LastSyncStats.Photos)
	var ada, bobs, theirs contact
	require.Equal(t, http.StatusOK, call("a", http.MethodGet, "/contacts/1", nil, &ada))
	assert.Equal(t, contact{immichAda, "1815-12-10", ada.Photo}, ada)
	assert.NotEmpty(t, ada.Photo)
	require.Equal(t, http.StatusOK, call("b", http.MethodGet, "/contacts/2", nil, &theirs))
	assert.Equal(t, contact{}, theirs)
	assert.Equal(t, http.StatusNotFound, call("b", http.MethodGet, "/immich/people", nil, nil))
	assert.Equal(t, http.StatusNotFound, call("b", http.MethodGet, "/immich/thumbnail?person_id="+immichAda, nil, nil))

	// The people, without the unnamed one, and with the contact each is linked to.
	var people struct {
		People []struct {
			Name      string `json:"name"`
			ContactID uint   `json:"contact_id"`
		} `json:"people"`
	}
	require.Equal(t, http.StatusOK, call("a", http.MethodGet, "/immich/people", nil, &people))
	require.Len(t, people.People, 2)
	assert.Equal(t, uint(1), people.People[0].ContactID)
	assert.Zero(t, people.People[1].ContactID)
	thumbnail := request(router, http.MethodGet, "/api/v1/immich/thumbnail?person_id="+immichAda, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+as["a"])
	})
	require.Equal(t, http.StatusOK, thumbnail.Code)
	assert.Equal(t, "image/jpeg", thumbnail.Header().Get("Content-Type"), "re-encoded, not passed on")
	assert.Equal(t, http.StatusBadRequest, call("a", http.MethodGet, "/immich/thumbnail?person_id=1%2F..%2Fx", nil, nil))

	// The photos of a day, of the person a contact is linked to, and one of them.
	var photos struct {
		Photos []struct {
			ID      string `json:"id"`
			TakenOn string `json:"taken_on"`
		} `json:"photos"`
		NextPage int  `json:"next_page"`
		Unlinked bool `json:"unlinked"`
	}
	require.Equal(t, http.StatusOK, call("a", http.MethodGet, "/immich/photos?from=2024-05-02", nil, &photos))
	require.Len(t, photos.Photos, 1, "not the photos of the days next to it")
	assert.Equal(t, immichPhoto, photos.Photos[0].ID)
	assert.Equal(t, "2024-05-02", photos.Photos[0].TakenOn)
	assert.Zero(t, photos.NextPage)
	require.Equal(t, http.StatusOK, call("a", http.MethodGet, "/immich/photos?from=2024-05-01&to=2024-05-03", nil, &photos))
	assert.Len(t, photos.Photos, 1, "a page with photos is answered as it is")
	assert.Equal(t, 2, photos.NextPage)
	require.Equal(t, http.StatusOK, call("a", http.MethodGet, "/immich/photos?contact_id=1", nil, &photos))
	require.Len(t, photos.Photos, 2)
	assert.Empty(t, photos.Photos[1].TakenOn, "a photo without a time is listed without a day")
	require.Equal(t, http.StatusOK, call("a", http.MethodGet, "/immich/photos?contact_id=1&from=2024-05-02", nil, &photos))
	assert.Len(t, photos.Photos, 1, "and is in no day")
	require.Equal(t, http.StatusOK, call("a", http.MethodGet, "/immich/photos?contact_id=3", nil, &photos))
	assert.True(t, photos.Unlinked)
	assert.Empty(t, photos.Photos)
	assert.Equal(t, http.StatusNotFound, call("a", http.MethodGet, "/immich/photos?contact_id=2", nil, nil), "another user's contact")
	assert.Equal(t, http.StatusBadRequest, call("a", http.MethodGet, "/immich/photos?from=2024-05-02&to=2024-05-01", nil, nil))
	assert.Equal(t, http.StatusBadRequest, call("a", http.MethodGet, "/immich/photos?to=2024-05-02", nil, nil), "a last day without a first")
	// A value that is not a date is refused with the parameter it is in.
	for _, field := range []string{"from", "to"} {
		other := map[string]string{"from": "to", "to": "from"}[field]
		w := request(router, http.MethodGet, "/api/v1/immich/photos?"+field+"=2024-13-40&"+other+"=2024-05-02", func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+as["a"])
		})
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Contains(t, w.Body.String(), `"`+field+`":"expected string to be RFC 3339 date"`)
	}
	assert.Equal(t, http.StatusNotFound, call("b", http.MethodGet, "/immich/photos", nil, nil))
	photo := request(router, http.MethodGet, "/api/v1/immich/photo?size=preview&asset_id="+immichPhoto, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+as["a"])
	})
	require.Equal(t, http.StatusOK, photo.Code)
	assert.Equal(t, "image/jpeg", photo.Header().Get("Content-Type"), "re-encoded, not passed on")
	assert.Equal(t, http.StatusNotFound, call("a", http.MethodGet, "/immich/photo?asset_id="+immichAda, nil, nil))
	assert.Equal(t, http.StatusNotFound, call("b", http.MethodGet, "/immich/photo?asset_id="+immichPhoto, nil, nil))
	// A key made for the people alone is told which permissions it lacks.
	photosRefused.Store(true)
	var refused struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	assert.Equal(t, http.StatusServiceUnavailable, call("a", http.MethodGet, "/immich/photos", nil, &refused))
	assert.Contains(t, refused.Error.Message, "asset.read")
	photosRefused.Store(false)

	// Linking by hand: the contact's own photo stays unless the person's is asked for.
	link := map[string]any{"person_id": immichBob}
	require.Equal(t, http.StatusOK, call("a", http.MethodPut, "/contacts/3/immich-person", link, &bobs))
	assert.Equal(t, contact{immichBob, "1990-05-06", "own.jpg"}, bobs)
	link["use_photo"] = true
	require.Equal(t, http.StatusOK, call("a", http.MethodPut, "/contacts/3/immich-person", link, &bobs))
	assert.NotEqual(t, "own.jpg", bobs.Photo)
	assert.Equal(t, http.StatusNotFound, call("a", http.MethodPut, "/contacts/3/immich-person", map[string]any{"person_id": immichAda}, nil), "a person Immich does not know")
	assert.Equal(t, http.StatusConflict, call("a", http.MethodPut, "/contacts/1/immich-person", link, nil), "a person another contact is linked to")
	assert.Equal(t, http.StatusNotFound, call("a", http.MethodPut, "/contacts/2/immich-person", link, nil), "another user's contact")
	require.Equal(t, http.StatusOK, call("a", http.MethodDelete, "/contacts/3/immich-person", nil, &bobs))
	assert.Empty(t, bobs.ImmichPersonID)
	assert.NotEmpty(t, bobs.Photo, "the photo outlives the link")

	// A new key for the same server keeps the links; a wrong one is refused and
	// leaves the stored one.
	assert.Equal(t, http.StatusServiceUnavailable, call("a", http.MethodPut, "/immich/connection", map[string]any{"base_url": server.URL, "api_key": "bad"}, nil))
	require.Equal(t, http.StatusOK, call("a", http.MethodPut, "/immich/connection", connect, &conn))
	require.Equal(t, http.StatusOK, call("a", http.MethodGet, "/contacts/1", nil, &ada))
	assert.Equal(t, immichAda, ada.ImmichPersonID)
	require.Equal(t, http.StatusOK, call("a", http.MethodGet, "/immich/people", nil, nil), "the stored key still works")

	// Removing the connection removes the links and keeps what they brought.
	require.Equal(t, http.StatusOK, call("a", http.MethodDelete, "/immich/connection", nil, nil))
	require.Equal(t, http.StatusOK, call("a", http.MethodGet, "/contacts/1", nil, &ada))
	assert.Empty(t, ada.ImmichPersonID)
	assert.Equal(t, "1815-12-10", ada.Birthday)
	require.Equal(t, http.StatusOK, call("a", http.MethodGet, "/immich/connection", nil, &conn))
	assert.False(t, conn.Connected)
}

// An Immich server that does not answer is given up on before the server's own write
// timeout, and nothing is stored: the handler must not go on after its client left.
func TestImmichThatDoesNotAnswerInTime(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	t.Cleanup(slow.Close)
	cfg := testConfig()
	cfg.WriteTimeout = 5 // seconds: Immich gets two of them
	router, db := newRouter(t, cfg, nil)
	require.NoError(t, db.AutoMigrate(&models.ImmichConnection{}))
	user := models.User{Username: "a", Email: "a@example.com", Password: "x"}
	require.NoError(t, db.Create(&user).Error)
	token, err := middleware.GenerateToken(user, cfg, time.Now())
	require.NoError(t, err)

	started := time.Now()
	w := request(router, http.MethodPut, "/api/v1/immich/connection", func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		r.Body = io.NopCloser(strings.NewReader(`{"base_url":"` + slow.URL + `","api_key":"key"}`))
	})
	assert.Equal(t, http.StatusServiceUnavailable, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "did not answer in time")
	assert.Less(t, time.Since(started), 4*time.Second)
	var stored int64
	require.NoError(t, db.Model(&models.ImmichConnection{}).Count(&stored).Error)
	assert.Zero(t, stored)
}
