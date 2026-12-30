package controllers

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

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

	decision := `{"contact_id":` + strconv.FormatUint(uint64(c.ID), 10) + `,"value":"06 12 34 56 78","type":"cell"}`
	accept := call(http.MethodPost, "/contacts/phone-reviews/accept", decision)
	assert.Equal(t, http.StatusOK, accept.Code, accept.Body.String())
	// The entry is converted now, so the same decision finds nothing.
	assert.Equal(t, http.StatusNotFound, call(http.MethodPost, "/contacts/phone-reviews/accept", decision).Code)
	assert.Equal(t, http.StatusNotFound, call(http.MethodPost, "/contacts/phone-reviews/reject", decision).Code)
	assert.JSONEq(t, `[]`, call(http.MethodGet, "/contacts/phone-reviews", "").Body.String())
}
