package controllers

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"meerkat/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPhoneReviewEndpoints(t *testing.T) {
	db, r, u := searchRouter(t)
	require.NoError(t, db.Model(&u).Update("default_country", "FR").Error)
	c := models.Contact{UserID: u.ID, Firstname: "Marie", Phones: []models.ContactPhone{{Type: "cell", Value: "06 12 34 56 78"}}}
	require.NoError(t, db.Create(&c).Error)

	call := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		return w
	}
	list := call(http.MethodGet, "/contacts/phone-reviews", "")
	require.Equal(t, http.StatusOK, list.Code, list.Body.String())
	assert.Contains(t, list.Body.String(), `"proposed":"+33612345678"`)

	decision := `{"contact_id":` + strconv.FormatUint(uint64(c.ID), 10) + `,"value":"06 12 34 56 78","type":"cell","proposed":"+33612345678","duplicate_labels":[],"new_type":null}`
	hook := make(chan string, 4)
	receiver := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		hook <- req.Header.Get("X-Meerkat-Event")
	}))
	defer receiver.Close()
	require.NoError(t, db.Create(&models.Webhook{UserID: u.ID, Name: "w", URL: receiver.URL, Secret: "s", IsActive: true,
		Events: []string{"contact.updated"}}).Error)

	stale := strings.Replace(decision, `"proposed":"+33612345678"`, `"proposed":"+41612345678"`, 1)
	assert.Equal(t, http.StatusConflict, call(http.MethodPost, "/contacts/phone-reviews/accept", stale).Code)
	assert.Equal(t, http.StatusConflict, call(http.MethodPost, "/contacts/phone-reviews/reject", stale).Code)

	accept := call(http.MethodPost, "/contacts/phone-reviews/accept", decision)
	assert.Equal(t, http.StatusOK, accept.Code, accept.Body.String())
	select {
	case event := <-hook:
		assert.Equal(t, "contact.updated", event)
	case <-time.After(5 * time.Second):
		t.Error("no webhook")
	}
	// The entry is converted now, so the same decision finds nothing.
	assert.Equal(t, http.StatusNotFound, call(http.MethodPost, "/contacts/phone-reviews/accept", decision).Code)
	assert.Equal(t, http.StatusNotFound, call(http.MethodPost, "/contacts/phone-reviews/reject", decision).Code)
	assert.JSONEq(t, `[]`, call(http.MethodGet, "/contacts/phone-reviews", "").Body.String())
}
