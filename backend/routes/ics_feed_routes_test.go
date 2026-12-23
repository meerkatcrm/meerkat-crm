package routes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"meerkat/i18n"
	"meerkat/middleware"
	"meerkat/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The calendar feed through the real route table: its URL is the only credential,
// shows only its owner's data, and dies when it is replaced or revoked.
func TestIcsFeed(t *testing.T) {
	require.NoError(t, i18n.Init())
	cfg := testConfig()
	router, db := newRouter(t, cfg, nil)
	require.NoError(t, db.AutoMigrate(&models.IcsFeed{}, &models.Reminder{}, &models.EmploymentHistory{}, &models.LifeEvent{}))

	as := map[string]func(*http.Request){}
	for _, name := range []string{"a", "b"} {
		user := models.User{Username: name, Email: name + "@example.com", Password: "x"}
		require.NoError(t, db.Create(&user).Error)
		require.NoError(t, db.Create(&models.Contact{UserID: user.ID, Firstname: "Friend-of-" + name, Birthday: "1990-05-06"}).Error)
		token, err := middleware.GenerateToken(user, cfg, time.Now())
		require.NoError(t, err)
		as[name] = func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
	}
	type feed struct {
		Enabled       bool       `json:"enabled"`
		LastFetchedAt *time.Time `json:"last_fetched_at"`
	}
	status := func(user string) (f feed) {
		w := request(router, http.MethodGet, "/api/v1/ics-feed", as[user])
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &f))
		return f
	}
	create := func(user string) string {
		w := request(router, http.MethodPost, "/api/v1/ics-feed", as[user])
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		var created struct {
			Feed feed   `json:"feed"`
			Path string `json:"path"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
		assert.True(t, created.Feed.Enabled)
		return created.Path
	}
	fetch := func(path string, prepare func(*http.Request)) *httptest.ResponseRecorder {
		return request(router, http.MethodGet, path, prepare)
	}

	assert.False(t, status("a").Enabled)
	assert.Equal(t, http.StatusUnauthorized, request(router, http.MethodPost, "/api/v1/ics-feed", nil).Code)

	path := create("a")
	require.Regexp(t, `^/ics/[A-Za-z0-9_-]{43}\.ics$`, path)
	var stored models.IcsFeed
	require.NoError(t, db.First(&stored).Error)
	assert.NotContains(t, path, stored.TokenHash)
	assert.Len(t, stored.TokenHash, 64, "only the hash of the token is stored")
	assert.Nil(t, status("a").LastFetchedAt)

	// Anonymous, and signed in as someone else: always the owner's calendar.
	for _, prepare := range []func(*http.Request){nil, as["b"]} {
		w := fetch(path, prepare)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Equal(t, "text/calendar; charset=utf-8", w.Header().Get("Content-Type"))
		assert.Contains(t, w.Body.String(), "SUMMARY:Friend-of-a's birthday")
		assert.NotContains(t, w.Body.String(), "Friend-of-b")
	}

	// An unchanged calendar is not sent again.
	etag := fetch(path, nil).Header().Get("ETag")
	require.NotEmpty(t, etag)
	assert.Equal(t, http.StatusNotModified, fetch(path, func(r *http.Request) { r.Header.Set("If-None-Match", etag) }).Code)

	// The fetch is recorded, at most once a minute, and only for its own feed.
	first := status("a").LastFetchedAt
	require.NotNil(t, first)
	fetch(path, nil)
	assert.Equal(t, first, status("a").LastFetchedAt)
	require.NoError(t, db.Model(&models.IcsFeed{}).Where("1 = 1").Update("last_fetched_at", first.Add(-2*time.Minute)).Error)
	fetch(path, nil)
	assert.True(t, status("a").LastFetchedAt.After(first.Add(-time.Minute)))
	create("b")
	assert.Nil(t, status("b").LastFetchedAt)

	// Every wrong URL gets the same answer.
	token := strings.TrimSuffix(strings.TrimPrefix(path, "/ics/"), ".ics")
	other := "B"
	if token[0] == 'B' {
		other = "C"
	}
	for _, bad := range []string{"/ics/" + token, "/ics/" + other + token[1:] + ".ics", "/ics/short.ics", "/ics/" + stored.TokenHash + ".ics"} {
		w := fetch(bad, nil)
		assert.Equal(t, http.StatusNotFound, w.Code, bad)
		assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	}

	// A new URL replaces the old one and starts its record afresh.
	replaced := create("a")
	assert.NotEqual(t, path, replaced)
	assert.Equal(t, http.StatusNotFound, fetch(path, nil).Code)
	assert.Nil(t, status("a").LastFetchedAt)
	assert.Equal(t, http.StatusOK, fetch(replaced, nil).Code)
	var feeds int64
	require.NoError(t, db.Model(&models.IcsFeed{}).Count(&feeds).Error)
	assert.EqualValues(t, 2, feeds, "one feed per user")

	// Revoking ends it, for that user only.
	require.Equal(t, http.StatusOK, request(router, http.MethodDelete, "/api/v1/ics-feed", as["a"]).Code)
	assert.Equal(t, http.StatusNotFound, fetch(replaced, nil).Code)
	assert.False(t, status("a").Enabled)
	assert.True(t, status("b").Enabled)
}
