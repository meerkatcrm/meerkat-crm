package immich

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const person = "00000000-0000-4000-8000-00000000000a"

func client(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	c, err := NewClient(server.URL, "key", false)
	require.NoError(t, err)
	return c
}

func TestNormalizeURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://photos.example.com/api/":       "https://photos.example.com",
		"HTTPS://Photos.Example.com:443":        "https://photos.example.com",
		"http://immich:80/":                     "http://immich",
		"http://[::1]:80/api":                   "http://[::1]",
		" http://user:pw@immich:2283/sub/?q=1 ": "http://immich:2283/sub",
	} {
		got, err := NormalizeURL(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got.String())
	}
	for _, in := range []string{"", "immich:2283", "ftp://immich", "file:///etc/passwd"} {
		_, err := NormalizeURL(in)
		assert.ErrorIs(t, err, ErrInvalidURL, in)
	}
}

func TestPeopleFollowsPagesAndReadsBirthDates(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "key", r.Header.Get("x-api-key"))
		if r.URL.Query().Get("page") == "1" {
			fmt.Fprint(w, `{"hasNextPage":true,"people":[{"id":"1","name":" Ada ","birthDate":"1815-12-10T00:00:00.000Z"}]}`)
			return
		}
		fmt.Fprint(w, `{"hasNextPage":false,"people":[{"id":"2","name":null,"birthDate":"soon"},{"id":"3","name":"Bob","birthDate":null}]}`)
	})
	people, err := c.People(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []Person{{ID: "1", Name: "Ada", BirthDate: "1815-12-10"}, {ID: "2"}, {ID: "3", Name: "Bob"}}, people)
}

func TestPeopleDoesNotPassOffAnEndlessListAsComplete(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"hasNextPage":true,"people":[]}`) })
	_, err := c.People(context.Background())
	assert.ErrorIs(t, err, ErrInvalidData)
}

func TestFailuresAreTold(t *testing.T) {
	for status, want := range map[int]error{
		http.StatusUnauthorized: ErrUnauthorized, http.StatusForbidden: ErrUnauthorized,
		http.StatusNotFound: ErrNotFound, http.StatusBadGateway: ErrUnreachable, http.StatusTeapot: ErrInvalidData,
	} {
		c := client(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
		_, err := c.People(context.Background())
		assert.ErrorIs(t, err, want, status)
	}
	c := client(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<html>not Immich</html>") })
	_, err := c.People(context.Background())
	assert.ErrorIs(t, err, ErrInvalidData)

	// An id that is not a UUID never reaches the server.
	c = client(t, func(http.ResponseWriter, *http.Request) { t.Error("request sent") })
	_, _, err = c.Thumbnail(context.Background(), "../../admin")
	assert.ErrorIs(t, err, ErrNotFound)
}

func TestSetBirthDateFallsBackToPutBeforeVersion4(t *testing.T) {
	var methods []string
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		if r.Method == http.MethodPatch {
			w.WriteHeader(http.StatusNotFound)
		}
	})
	require.NoError(t, c.SetBirthDate(context.Background(), person, "1990-05-06"))
	assert.Equal(t, []string{http.MethodPatch, http.MethodPut}, methods)
}

func TestSetBirthDateTellsARefusedDateFromAMissingRoute(t *testing.T) {
	var methods []string
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		w.WriteHeader(http.StatusBadRequest)
	})
	assert.ErrorIs(t, c.SetBirthDate(context.Background(), person, "1990-05-06"), ErrRejected)
	assert.Equal(t, []string{http.MethodPatch}, methods)
}

func TestTheKeyDoesNotFollowARedirectToAnotherHost(t *testing.T) {
	elsewhere := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("the redirect was followed, with key %q", r.Header.Get("x-api-key"))
	}))
	t.Cleanup(elsewhere.Close)
	c := client(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, elsewhere.URL, http.StatusFound) })
	_, err := c.People(context.Background())
	assert.ErrorIs(t, err, ErrUnreachable)
}

func TestTheKeyDoesNotFollowARedirectFromHTTPSToHTTP(t *testing.T) {
	c, err := NewClient("https://immich.example.com", "key", false)
	require.NoError(t, err)
	first := httptest.NewRequest(http.MethodGet, "https://immich.example.com/api/people", nil)
	next := httptest.NewRequest(http.MethodGet, "http://immich.example.com/api/people", nil)
	assert.Error(t, c.http.CheckRedirect(next, []*http.Request{first}))
	// The other way is what a proxy does to an address entered with http.
	assert.NoError(t, c.http.CheckRedirect(first, []*http.Request{next}))
}
