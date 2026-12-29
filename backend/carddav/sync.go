package carddav

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"meerkat/logger"
	"meerkat/models"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Collection synchronization (RFC 6578). The server gives out a sync token for
// the address book; a client that comes back with it gets the cards that were
// added or changed since, and the names of those that are gone.
//
// Apple Contacts needs this: it lists the address book when the ctag changes and
// fetches what is new, but it removes a contact of its own only when a sync
// report names it as gone. Without the report a contact deleted in Meerkat stays
// in Contacts for good.
//
// go-webdav knows no sync report, so the handler answers it here.

const (
	syncTokenPrefix = "urn:meerkat:carddav:sync:"

	// keptSyncStates is how many states a user keeps: one per client is in use, the
	// rest are states a client may still come back with. A client whose state is
	// gone is told so and starts over.
	keptSyncStates = 50

	maxSyncReportSize = 64 << 10
)

// errInvalidSyncToken: the client's token names no state the server still has.
var errInvalidSyncToken = errors.New("carddav: unknown sync token")

// bookState is what the caller's address book holds: resource name to ETag, and
// the name of that state. The name changes when a contact is added, changed or
// removed, or enters or leaves the sync filter.
func (b *Backend) bookState(ctx context.Context) (map[string]string, string, error) {
	userID, err := b.getUserID(ctx)
	if err != nil {
		return nil, "", err
	}
	contacts, err := b.offeredContacts(ctx, userID)
	if err != nil {
		return nil, "", err
	}
	cards := make(map[string]string, len(contacts))
	state := sha256.New()
	for _, contact := range contacts {
		cards[ResourceName(&contact)] = contact.ETag
		_, _ = fmt.Fprintf(state, "%d %s\n", contact.ID, contact.ETag) // a hash takes every write
	}
	groups, err := b.groups(ctx, userID)
	if err != nil {
		return nil, "", err
	}
	for _, group := range groups {
		cards[group.Name] = group.ETag
		_, _ = fmt.Fprintf(state, "g%d %s\n", group.ID, group.ETag)
	}
	return cards, hex.EncodeToString(state.Sum(nil)[:16]), nil
}

// cTag names the state of the caller's address book. A client that sees the ctag
// it saw last knows that it has nothing to fetch.
func (b *Backend) cTag(ctx context.Context) (string, error) {
	_, name, err := b.bookState(ctx)
	return name, err
}

// syncToken is the token for the address book as it is now. The state is kept,
// so that a client can later ask what changed since.
func (b *Backend) syncToken(ctx context.Context) (string, error) {
	cards, name, err := b.bookState(ctx)
	if err != nil {
		return "", err
	}
	return b.keepSyncState(ctx, cards, name)
}

func (b *Backend) keepSyncState(ctx context.Context, cards map[string]string, name string) (string, error) {
	userID, err := b.getUserID(ctx)
	if err != nil {
		return "", err
	}
	state, err := json.Marshal(cards)
	if err != nil {
		return "", err
	}
	db := b.getDB(ctx)
	// The real clock: used_at only orders the states for pruning, and a state stamped
	// by a fake clock would be pruned first, or never, once that clock changes.
	usedAt := time.Now() //nolint:forbidigo // orders rows for pruning, see above
	kept := models.CardDAVSyncState{UserID: userID, Token: name, State: string(state), UsedAt: usedAt}
	err = db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "token"}},
		DoUpdates: clause.AssignmentColumns([]string{"used_at"}),
	}).Create(&kept).Error
	if err != nil {
		return "", err
	}
	// Prune what no client has asked about for the longest time.
	err = db.Exec(`DELETE FROM carddav_sync_states WHERE user_id = ? AND id NOT IN (
		SELECT id FROM carddav_sync_states WHERE user_id = ? ORDER BY used_at DESC, id DESC LIMIT ?)`,
		userID, userID, keptSyncStates).Error
	if err != nil {
		logger.Warn().Err(err).Msg("CardDAV: could not prune old sync states")
	}
	return syncTokenPrefix + name, nil
}

// syncChange is one line of a sync report.
type syncChange struct {
	Name string
	ETag string
	Gone bool
}

// syncChanges is what happened to the address book since the client got token:
// the cards that are new or changed, and those that are gone. An empty token asks
// for everything. It also gives the token for the state it reports.
func (b *Backend) syncChanges(ctx context.Context, token string) ([]syncChange, string, error) {
	userID, err := b.getUserID(ctx)
	if err != nil {
		return nil, "", err
	}
	before := map[string]string{}
	if token != "" {
		var kept models.CardDAVSyncState
		err := b.getDB(ctx).Where("user_id = ? AND token = ?", userID, strings.TrimPrefix(token, syncTokenPrefix)).First(&kept).Error
		if errors.Is(err, gorm.ErrRecordNotFound) || !strings.HasPrefix(token, syncTokenPrefix) {
			return nil, "", errInvalidSyncToken
		}
		if err != nil {
			return nil, "", err
		}
		if err := json.Unmarshal([]byte(kept.State), &before); err != nil {
			return nil, "", errInvalidSyncToken
		}
	}

	now, name, err := b.bookState(ctx)
	if err != nil {
		return nil, "", err
	}
	var changes []syncChange
	for card, etag := range now {
		if was, known := before[card]; !known || was != etag {
			changes = append(changes, syncChange{Name: card, ETag: etag})
		}
	}
	for card := range before {
		if _, still := now[card]; !still {
			changes = append(changes, syncChange{Name: card, Gone: true})
		}
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Name < changes[j].Name })

	newToken, err := b.keepSyncState(ctx, now, name)
	return changes, newToken, err
}

// syncCollectionReport is the body of a sync report request.
type syncCollectionReport struct {
	XMLName   xml.Name `xml:"DAV: sync-collection"`
	SyncToken string   `xml:"DAV: sync-token"`
	Prop      struct {
		Asked []struct{ XMLName xml.Name } `xml:",any"`
	} `xml:"DAV: prop"`
}

// serveSyncCollection answers a REPORT on the address book if it is a sync
// report, and says whether it was. Any other report is left for go-webdav, with
// its body as it came.
func (h *Handler) serveSyncCollection(w http.ResponseWriter, r *http.Request, username string) bool {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxSyncReportSize+1))
	r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(body), r.Body))
	var report syncCollectionReport
	if err != nil || len(body) > maxSyncReportSize || xml.Unmarshal(body, &report) != nil {
		return false
	}

	ctx := r.Context()
	changes, token, err := h.backend.syncChanges(ctx, strings.TrimSpace(report.SyncToken))
	if errors.Is(err, errInvalidSyncToken) {
		// RFC 6578, section 3.2: the client starts over with an empty token.
		writeXML(w, http.StatusForbidden, `<error xmlns="DAV:"><valid-sync-token/></error>`)
		return true
	}
	if err != nil {
		logger.Error().Err(err).Msg("CardDAV: could not work out the sync report")
		http.Error(w, "could not work out the changes", http.StatusInternalServerError)
		return true
	}

	// The report gives the ETag: the cards are fetched with a multiget, as Apple
	// Contacts does. Any other property the client asked for is answered as not
	// found (RFC 6578, section 3.5), so that it knows to fetch it.
	var notGiven strings.Builder
	for _, prop := range report.Prop.Asked {
		if prop.XMLName != (xml.Name{Space: "DAV:", Local: "getetag"}) {
			notGiven.WriteString(`<` + xmlText(prop.XMLName.Local) + ` xmlns="` + xmlText(prop.XMLName.Space) + `"/>`)
		}
	}
	unanswered := ""
	if notGiven.Len() > 0 {
		unanswered = `<propstat><prop>` + notGiven.String() + `</prop><status>HTTP/1.1 404 Not Found</status></propstat>`
	}

	var out strings.Builder
	out.WriteString(`<multistatus xmlns="DAV:">`)
	for _, change := range changes {
		href := (&url.URL{Path: "/carddav/addressbooks/" + username + "/contacts/" + change.Name + ".vcf"}).EscapedPath()
		out.WriteString(`<response><href>` + xmlText(href) + `</href>`)
		switch {
		case change.Gone:
			out.WriteString(`<status>HTTP/1.1 404 Not Found</status>`)
		case change.ETag == "":
			out.WriteString(`<propstat><prop><getetag/></prop><status>HTTP/1.1 404 Not Found</status></propstat>`)
		default:
			out.WriteString(`<propstat><prop><getetag>` + xmlText(`"`+change.ETag+`"`) + `</getetag></prop><status>HTTP/1.1 200 OK</status></propstat>`)
		}
		if !change.Gone {
			out.WriteString(unanswered)
		}
		out.WriteString(`</response>`)
	}
	out.WriteString(`<sync-token>` + xmlText(token) + `</sync-token></multistatus>`)
	writeXML(w, http.StatusMultiStatus, out.String())
	return true
}

func writeXML(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", `application/xml; charset="utf-8"`)
	w.WriteHeader(status)
	_, _ = io.WriteString(w, xml.Header+body)
}

func xmlText(s string) string {
	var out strings.Builder
	_ = xml.EscapeText(&out, []byte(s))
	return out.String()
}
