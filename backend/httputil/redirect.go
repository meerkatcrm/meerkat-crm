package httputil

import (
	"errors"
	"net/http"
)

// ErrCredentialRedirect is returned for a redirect that would carry the request's
// credentials somewhere they were not given for.
var ErrCredentialRedirect = errors.New("the server redirected a request with credentials to another host or to plain http")

// KeepCredentialsOnRedirect is a CheckRedirect for clients that sign in to a server
// the user named (CardDAV, CalDAV, Monica). Go follows a redirect with the
// Authorization header still on it unless the target is another domain; that
// leaves a subdomain, and the same host over plain http, where the password or
// token would travel in the clear. A request that carries credentials is only
// followed to the same host, and never from https to http. One without (a public
// calendar feed, or after Go dropped the header) is followed as before.
func KeepCredentialsOnRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if req.Header.Get("Authorization") == "" {
		return nil
	}
	first := via[0].URL
	if req.URL.Host != first.Host || (first.Scheme == "https" && req.URL.Scheme != "https") {
		return ErrCredentialRedirect
	}
	return nil
}
