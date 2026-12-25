package httputil

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/emersion/go-webdav"
)

func TestKeepCredentialsOnRedirect(t *testing.T) {
	var seen []string
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("Authorization"))
	}))
	defer plain.Close()
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/same":
			http.Redirect(w, r, "/landed", http.StatusFound)
		case "/downgrade":
			// The same host name, over plain http.
			http.Redirect(w, r, strings.Replace(plain.URL, "127.0.0.1", r.Host[:strings.LastIndex(r.Host, ":")], 1), http.StatusFound)
		}
	}))
	defer secure.Close()
	client := secure.Client()
	client.CheckRedirect = KeepCredentialsOnRedirect

	get := func(path string, withAuth bool) error {
		req, _ := http.NewRequest(http.MethodGet, secure.URL+path, nil)
		if withAuth {
			req.SetBasicAuth("ada", "secret")
		}
		resp, err := client.Do(req)
		if err == nil {
			resp.Body.Close()
		}
		return err
	}

	if err := get("/same", true); err != nil {
		t.Errorf("redirect on the same host: %v", err)
	}
	if err := get("/downgrade", true); !errors.Is(err, ErrCredentialRedirect) {
		t.Errorf("https to http with credentials: got %v, want ErrCredentialRedirect", err)
	}
	if len(seen) != 0 {
		t.Errorf("credentials reached the plain http server: %q", seen)
	}
	// The DAV clients sign in through go-webdav's wrapper. It sets the header on
	// the request before it is sent, so the redirect check sees it there too.
	req, _ := http.NewRequest(http.MethodGet, secure.URL+"/downgrade", nil)
	if resp, err := webdav.HTTPClientWithBasicAuth(client, "ada", "secret").Do(req); !errors.Is(err, ErrCredentialRedirect) {
		if err == nil {
			resp.Body.Close()
		}
		t.Errorf("https to http through the webdav client: got %v, want ErrCredentialRedirect", err)
	}
	if len(seen) != 0 {
		t.Errorf("credentials reached the plain http server: %q", seen)
	}
	if err := get("/downgrade", false); err != nil {
		t.Errorf("redirect without credentials: %v", err)
	}
}
