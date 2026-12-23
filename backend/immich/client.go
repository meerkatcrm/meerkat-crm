// Package immich is a client for the few Immich API calls Meerkat needs: the named
// people, their face thumbnails and their birthdays, and the photos.
package immich

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"meerkat/netguard"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Sentinel errors; the controller maps these to user-facing apperrors.
var (
	ErrUnauthorized   = errors.New("immich: the API key was refused")
	ErrUnreachable    = errors.New("immich: server could not be reached")
	ErrInvalidURL     = errors.New("immich: base URL is invalid")
	ErrPrivateAddress = errors.New("immich: URL resolves to a private address")
	ErrInvalidData    = errors.New("immich: response could not be parsed")
	ErrNotFound       = errors.New("immich: not found")
	// ErrRejected means the server refused a change as invalid.
	ErrRejected = errors.New("immich: the server refused the change")

	// errBadRequest is a 400. Immich answers it for an id it does not know, so it
	// counts as not found, but unlike a 404 it does not mean the route is missing.
	errBadRequest = fmt.Errorf("%w (bad request)", ErrNotFound)

	// ErrRedirect means the server redirects somewhere the API key does not follow.
	ErrRedirect = errors.New("immich: redirect to another address")
)

const (
	maxResponseBytes = 10 << 20
	pageSize         = 1000 // the most Immich returns per page
	// maxPages bounds the paging loop in case the server keeps saying there is more.
	maxPages = 100
)

// personIDPattern matches an Immich id, a UUID. Ids go into request paths, so
// anything else is refused before a request is made.
var personIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// ValidID reports whether id looks like an Immich id.
func ValidID(id string) bool { return personIDPattern.MatchString(id) }

// Person is a person Immich recognised in the user's photos.
type Person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// BirthDate is YYYY-MM-DD, or empty when Immich has none.
	BirthDate string `json:"-"`
}

func (p *Person) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID        string  `json:"id"`
		Name      string  `json:"name"`
		BirthDate *string `json:"birthDate"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	p.ID, p.Name, p.BirthDate = raw.ID, strings.TrimSpace(raw.Name), ""
	// Older servers answer with a full timestamp.
	if raw.BirthDate != nil && len(*raw.BirthDate) >= 10 {
		if _, err := time.Parse(time.DateOnly, (*raw.BirthDate)[:10]); err == nil {
			p.BirthDate = (*raw.BirthDate)[:10]
		}
	}
	return nil
}

// Client calls one Immich server with one API key.
type Client struct {
	baseURL *url.URL
	apiKey  string
	http    *http.Client
}

// NormalizeURL returns the server's address without a trailing slash, an "/api"
// suffix, query or inline credentials, with the host in lower case and without the
// scheme's own port: two spellings of one server are one address.
func NormalizeURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, ErrInvalidURL
	}
	u.Host = strings.ToLower(u.Host)
	if (u.Scheme == "http" && u.Port() == "80") || (u.Scheme == "https" && u.Port() == "443") {
		u.Host = strings.TrimSuffix(u.Host, ":"+u.Port())
	}
	u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/api")
	u.User, u.RawQuery, u.Fragment = nil, "", ""
	return u, nil
}

// NewClient builds a client. With blockPrivate, connections to private and loopback
// addresses are refused (see BLOCK_PRIVATE_URLS).
func NewClient(baseURL, apiKey string, blockPrivate bool) (*Client, error) {
	u, err := NormalizeURL(baseURL)
	if err != nil {
		return nil, err
	}
	transport := &http.Transport{}
	if blockPrivate {
		transport = netguard.NewTransport(ErrUnreachable, ErrPrivateAddress)
	}
	return &Client{baseURL: u, apiKey: apiKey, http: &http.Client{
		Timeout:   30 * time.Second,
		Transport: transport,
		// Go resends the x-api-key header on a redirect, so one that leaves the
		// server's host would hand the key to someone else, and one from https to
		// http would send it in the clear.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			downgrade := via[0].URL.Scheme == "https" && req.URL.Scheme != "https"
			if req.URL.Host != via[0].URL.Host || downgrade || len(via) >= 3 {
				return ErrRedirect
			}
			return nil
		},
	}}, nil
}

// do sends one request and returns the body of a 2xx answer.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, body any) ([]byte, string, error) {
	u := *c.baseURL
	u.Path += "/api" + path
	u.RawQuery = query.Encode()
	var payload io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, "", err
		}
		payload = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), payload)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrInvalidURL, err)
	}
	req.Header.Set("x-api-key", c.apiKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		if errors.Is(err, ErrPrivateAddress) {
			return nil, "", ErrPrivateAddress
		}
		// Told apart from a server that is down: the address is what needs changing.
		if errors.Is(err, ErrRedirect) {
			return nil, "", ErrRedirect
		}
		return nil, "", fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	defer resp.Body.Close()
	// Read what an error answer carries, so the connection can be used again.
	defer io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16)) //nolint:errcheck
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, "", ErrUnauthorized
	case resp.StatusCode == http.StatusBadRequest:
		return nil, "", errBadRequest
	case resp.StatusCode == http.StatusNotFound:
		return nil, "", ErrNotFound
	case resp.StatusCode >= 500:
		return nil, "", fmt.Errorf("%w: server error %d", ErrUnreachable, resp.StatusCode)
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return nil, "", fmt.Errorf("%w: unexpected status %d", ErrInvalidData, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	return data, resp.Header.Get("Content-Type"), nil
}

func (c *Client) json(ctx context.Context, method, path string, query url.Values, body, out any) error {
	data, _, err := c.do(ctx, method, path, query, body)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidData, err)
	}
	return nil
}

// Check tells whether the server answers as Immich and accepts the key, with one
// small request.
func (c *Client) Check(ctx context.Context) error {
	var result struct {
		People []Person `json:"people"`
	}
	return c.json(ctx, http.MethodGet, "/people", url.Values{"page": {"1"}, "size": {"1"}}, nil, &result)
}

// People lists the people that are not hidden, named or not.
func (c *Client) People(ctx context.Context) ([]Person, error) {
	var people []Person
	for page := 1; page <= maxPages; page++ {
		var result struct {
			People      []Person `json:"people"`
			HasNextPage bool     `json:"hasNextPage"`
		}
		query := url.Values{"page": {strconv.Itoa(page)}, "size": {strconv.Itoa(pageSize)}, "withHidden": {"false"}}
		if err := c.json(ctx, http.MethodGet, "/people", query, nil, &result); err != nil {
			return nil, err
		}
		people = append(people, result.People...)
		if !result.HasNextPage {
			return people, nil
		}
	}
	return nil, fmt.Errorf("%w: more than %d pages of people", ErrInvalidData, maxPages)
}

// Person returns one person, or ErrNotFound.
func (c *Client) Person(ctx context.Context, id string) (Person, error) {
	var person Person
	if !ValidID(id) {
		return person, ErrNotFound
	}
	err := c.json(ctx, http.MethodGet, "/people/"+id, nil, nil, &person)
	return person, err
}

// Thumbnail returns the picture of a person's face and its media type.
func (c *Client) Thumbnail(ctx context.Context, id string) ([]byte, string, error) {
	if !ValidID(id) {
		return nil, "", ErrNotFound
	}
	return c.do(ctx, http.MethodGet, "/people/"+id+"/thumbnail", nil, nil)
}

// SetBirthDate writes a person's birthday (YYYY-MM-DD). The key needs the
// person.update permission.
func (c *Client) SetBirthDate(ctx context.Context, id, date string) error {
	if !ValidID(id) {
		return ErrNotFound
	}
	body := map[string]string{"birthDate": date}
	_, _, err := c.do(ctx, http.MethodPatch, "/people/"+id, nil, body)
	// Immich before version 4 updates a person with PUT and has no PATCH route.
	if errors.Is(err, ErrNotFound) && !errors.Is(err, errBadRequest) {
		_, _, err = c.do(ctx, http.MethodPut, "/people/"+id, nil, body)
	}
	if errors.Is(err, errBadRequest) {
		return ErrRejected
	}
	return err
}

// WebURL is where a browser reaches the server: the external domain set in Immich,
// or the address this client uses when there is none.
func (c *Client) WebURL(ctx context.Context) string {
	var config struct {
		ExternalDomain string `json:"externalDomain"`
	}
	if err := c.json(ctx, http.MethodGet, "/server/config", nil, nil, &config); err == nil {
		if u, err := NormalizeURL(config.ExternalDomain); err == nil {
			return u.String()
		}
	}
	return c.baseURL.String()
}

// Asset is a photo on the Immich server.
type Asset struct {
	ID       string `json:"id"`
	FileName string `json:"originalFileName"`
	// TakenAt is when the photo was taken, as the camera's clock showed it. Should a
	// server leave that out, it is the UTC time the photo was taken at, and the day
	// of a photo taken around midnight may then be the one before or after. Zero
	// when the server tells neither.
	TakenAt time.Time `json:"-"`
}

func (a *Asset) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID            string `json:"id"`
		FileName      string `json:"originalFileName"`
		LocalDateTime string `json:"localDateTime"`
		FileCreatedAt string `json:"fileCreatedAt"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	a.ID, a.FileName, a.TakenAt = raw.ID, raw.FileName, assetTime(raw.LocalDateTime)
	if a.TakenAt.IsZero() {
		a.TakenAt = assetTime(raw.FileCreatedAt)
	}
	return nil
}

// assetTime reads a time with or without an offset, and is the zero time for anything
// else: one photo with a time that cannot be read must not cost the whole answer.
func assetTime(value string) time.Time {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, value); err == nil {
			return t
		}
	}
	return time.Time{}
}

// AssetQuery narrows a search for photos. Zero fields do not narrow it.
type AssetQuery struct {
	// TakenAfter and TakenBefore are instants; Immich compares them with the UTC
	// time of the photo, not with the camera's clock.
	TakenAfter, TakenBefore time.Time
	// PersonID keeps the photos the person is in.
	PersonID string
	Page     int
	Size     int
}

// Assets searches the photos, newest first, and tells whether there is a next page.
// The key needs the asset.read permission.
//
// The fields sent are the ones every server version reads: version 3.2 has newer
// spellings of them (filter, cursor) and keeps these.
func (c *Client) Assets(ctx context.Context, q AssetQuery) (assets []Asset, more bool, err error) {
	body := map[string]any{"type": "IMAGE", "order": "desc", "page": max(q.Page, 1), "size": q.Size}
	if !q.TakenAfter.IsZero() {
		body["takenAfter"] = q.TakenAfter.UTC().Format(time.RFC3339)
	}
	if !q.TakenBefore.IsZero() {
		body["takenBefore"] = q.TakenBefore.UTC().Format(time.RFC3339)
	}
	if q.PersonID != "" {
		if !ValidID(q.PersonID) {
			return nil, false, ErrNotFound
		}
		body["personIds"] = []string{q.PersonID}
	}
	var result struct {
		Assets struct {
			Items    []Asset `json:"items"`
			NextPage *string `json:"nextPage"`
		} `json:"assets"`
	}
	if err := c.json(ctx, http.MethodPost, "/search/metadata", nil, body, &result); err != nil {
		return nil, false, err
	}
	return result.Assets.Items, result.Assets.NextPage != nil && *result.Assets.NextPage != "", nil
}

// AssetImage returns a photo scaled down by Immich and its media type: the small
// thumbnail, or with preview the large one. The key needs the asset.view permission.
func (c *Client) AssetImage(ctx context.Context, id string, preview bool) ([]byte, string, error) {
	if !ValidID(id) {
		return nil, "", ErrNotFound
	}
	size := "thumbnail"
	if preview {
		size = "preview"
	}
	return c.do(ctx, http.MethodGet, "/assets/"+id+"/thumbnail", url.Values{"size": {size}}, nil)
}
