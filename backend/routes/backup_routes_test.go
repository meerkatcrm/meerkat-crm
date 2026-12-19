package routes

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"meerkat/middleware"
	"meerkat/models"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// backupRouter serves the real route table with one administrator and returns a
// function that sends a request with the given Authorization header.
func backupRouter(t *testing.T) (send func(method, path, auth string) (int, string, http.Header), dir string, bearer, apiToken string) {
	t.Helper()
	cfg := testConfig()
	cfg.BackupDir = filepath.Join(t.TempDir(), "backups")
	cfg.BackupRetentionCount = 2
	cfg.BackupEnabled, cfg.BackupTime, cfg.ReminderTimezone = true, "03:15", "Europe/Berlin"
	cfg.ProfilePhotoDir = t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(cfg.ProfilePhotoDir, "a.jpg"), []byte("photo"), 0o600))
	router, db := newRouter(t, cfg, nil)

	admin := models.User{Username: "root", Email: "root@example.com", Password: "x", IsAdmin: true}
	require.NoError(t, db.Create(&admin).Error)
	jwt, err := middleware.GenerateToken(admin, cfg, time.Now())
	require.NoError(t, err)
	apiToken = "meerkat_admintoken123456789"
	require.NoError(t, db.Create(&models.ApiToken{
		UserID: admin.ID, Name: "t", TokenHash: fmt.Sprintf("%x", sha256.Sum256([]byte(apiToken))),
	}).Error)

	send = func(method, path, auth string) (int, string, http.Header) {
		w := request(router, method, "/api/v1/admin/backups"+path, func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+auth)
		})
		return w.Code, w.Body.String(), w.Header()
	}
	return send, cfg.BackupDir, jwt, apiToken
}

func TestBackups_AdministratorMakesListsDownloadsAndDeletes(t *testing.T) {
	send, dir, admin, _ := backupRouter(t)

	code, body, _ := send("GET", "", admin)
	require.Equal(t, http.StatusOK, code, body)
	assert.JSONEq(t, fmt.Sprintf(`{"backups":[],"enabled":true,"time":"03:15","timezone":"Europe/Berlin","retention_count":2,"directory":%q}`, dir), body)

	type backup struct {
		ID   uint64 `json:"id"`
		Name string `json:"name"`
		Size int64  `json:"size"`
	}
	var made, second, third backup
	code, body, _ = send("POST", "", admin)
	require.Equal(t, http.StatusCreated, code, body)
	require.NoError(t, json.Unmarshal([]byte(body), &made))
	assert.Positive(t, made.Size)
	assert.FileExists(t, filepath.Join(dir, made.Name))

	code, body, _ = send("GET", "", admin)
	require.Equal(t, http.StatusOK, code, body)
	assert.Contains(t, body, made.Name)

	code, body, header := send("GET", fmt.Sprintf("/%d/download", made.ID), admin)
	require.Equal(t, http.StatusOK, code)
	onDisk, err := os.ReadFile(filepath.Join(dir, made.Name))
	require.NoError(t, err)
	assert.Equal(t, string(onDisk), body)
	assert.Contains(t, header.Get("Content-Disposition"), made.Name)
	assert.Equal(t, "no-store", header.Get("Cache-Control"))

	// Two more: the retention count of two deletes the first.
	for _, next := range []*backup{&second, &third} {
		code, body, _ = send("POST", "", admin)
		require.Equal(t, http.StatusCreated, code, body)
		require.NoError(t, json.Unmarshal([]byte(body), next))
	}
	assert.NoFileExists(t, filepath.Join(dir, made.Name))
	code, _, _ = send("GET", fmt.Sprintf("/%d/download", made.ID), admin)
	assert.Equal(t, http.StatusNotFound, code)
	code, _, _ = send("DELETE", fmt.Sprintf("/%d", made.ID), admin)
	assert.Equal(t, http.StatusNotFound, code)

	code, body, _ = send("DELETE", fmt.Sprintf("/%d", second.ID), admin)
	assert.Equal(t, http.StatusOK, code, body)
	left, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, left, 1)
	assert.Equal(t, third.Name, left[0].Name())
}

// An administrator's API token must not reach the backups: they hold every user's
// data, password hashes included.
func TestBackups_RefuseAnAdministratorsAPIToken(t *testing.T) {
	send, dir, _, apiToken := backupRouter(t)
	for _, tc := range []struct{ method, path string }{
		{"GET", ""}, {"POST", ""}, {"GET", "/20260101000000/download"}, {"DELETE", "/20260101000000"},
	} {
		code, body, _ := send(tc.method, tc.path, apiToken)
		assert.Equal(t, http.StatusForbidden, code, "%s %s: %s", tc.method, tc.path, body)
	}
	assert.NoDirExists(t, dir, "a refused request creates nothing")
}

// Making a backup outlasts the server's write timeout on a large instance, so the
// answer must not be bound by it.
func TestBackups_MakingOneIsNotCutOffByTheWriteTimeout(t *testing.T) {
	cfg := testConfig()
	cfg.BackupDir = filepath.Join(t.TempDir(), "backups")
	cfg.BackupRetentionCount = 2
	router, db := newRouter(t, cfg, nil)
	admin := models.User{Username: "root", Email: "root@example.com", Password: "x", IsAdmin: true}
	require.NoError(t, db.Create(&admin).Error)
	jwt, err := middleware.GenerateToken(admin, cfg, time.Now())
	require.NoError(t, err)

	// A write timeout that has passed before the handler answers.
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(50 * time.Millisecond)
		router.ServeHTTP(w, r)
	}))
	srv.Config.WriteTimeout = 10 * time.Millisecond
	srv.Start()
	defer srv.Close()

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/admin/backups", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+jwt)
	res, err := srv.Client().Do(req)
	require.NoError(t, err, "the answer was cut off")
	defer res.Body.Close()
	assert.Equal(t, http.StatusCreated, res.StatusCode)
}
