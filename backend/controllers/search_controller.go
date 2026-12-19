package controllers

import (
	"context"
	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/models"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"gorm.io/gorm"
)

// RegisterSearchOperations adds the global search to a, the authenticated API.
func RegisterSearchOperations(a huma.API) {
	api.Register(a, huma.Operation{
		OperationID: "search", Method: http.MethodGet, Path: "/search",
		Summary: "Search contacts, notes and activities at once", Tags: []string{"search"},
		Description: "Without type the answer has the three groups, each with its total and one page of results. " +
			"With type only that group is answered. Contacts are found by name, e-mail address and phone number, best match first; " +
			"notes and activities by their text, newest first. Contacts in the trash and their notes are never found. " +
			"The matched text comes as segments, never as HTML.",
	}, search)
}

type searchInput struct {
	Q    string `query:"q" required:"true" doc:"What to search for; the first 200 characters count. Each word matches the start of a word; case and accents are ignored. Digits-only text, and scripts written without spaces (Chinese, Japanese, Korean, Thai, Lao, Khmer, Myanmar, Tibetan), match anywhere"`
	Type string `query:"type" enum:"contacts,notes,activities," doc:"Only this group"`
	// Strings, so a value that does not parse falls back to its default instead of failing.
	Page  string `query:"page" doc:"Page number, from 1 (default 1)"`
	Limit string `query:"limit" doc:"Results per group, 1 to 100 (default 25)"`
}

type SearchContact struct {
	ID       uint            `json:"id"`
	Name     []SearchSegment `json:"name" doc:"The name with the match marked"`
	Detail   []SearchSegment `json:"detail" doc:"The e-mail address, phone number or name of a relationship that matched, when the name did not"`
	Archived bool            `json:"archived"`
}

type SearchNote struct {
	ID          uint            `json:"id"`
	ContactID   *uint           `json:"contact_id" doc:"Null for a note without a contact"`
	ContactName string          `json:"contact_name"`
	Date        time.Time       `json:"date"`
	Snippet     []SearchSegment `json:"snippet" doc:"The content around the first match"`
}

type SearchActivity struct {
	ID       uint            `json:"id"`
	Title    []SearchSegment `json:"title"`
	Date     time.Time       `json:"date"`
	Snippet  []SearchSegment `json:"snippet" doc:"The description or location around the first match"`
	Contacts []string        `json:"contacts" doc:"The names of the contacts that took part"`
}

type SearchGroup[T any] struct {
	Total int64 `json:"total"`
	Items []T   `json:"items"`
}

// SearchResults has the groups that were asked for.
type SearchResults struct {
	Contacts   *SearchGroup[SearchContact]  `json:"contacts,omitempty"`
	Notes      *SearchGroup[SearchNote]     `json:"notes,omitempty"`
	Activities *SearchGroup[SearchActivity] `json:"activities,omitempty"`
}

// searcher is one search: who asks, for what, and which page of each group.
type searcher struct {
	request
	term  string
	match string // the ftsMatch expression, "" for a substring search
	page  PaginationParams
}

func search(ctx context.Context, in *searchInput) (*out[SearchResults], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	s := searcher{request: r, term: strings.TrimSpace(in.Q), page: paginationOf(in.Page, in.Limit)}
	if s.term == "" {
		return nil, apperrors.ErrInvalidInput("q", "q must not be empty")
	}
	s.match, _ = ftsMatch(s.term)

	var res SearchResults
	want := func(group string) bool { return in.Type == "" || in.Type == group }
	if want("contacts") {
		res.Contacts, err = s.contacts()
	}
	if err == nil && want("notes") {
		res.Notes, err = s.notes()
	}
	if err == nil && want("activities") {
		res.Activities, err = s.activities()
	}
	if err != nil {
		return nil, apperrors.ErrDatabase("Search failed").WithError(err)
	}
	return respond(res), nil
}

func (s searcher) mark(text string) []SearchSegment    { return highlight(text, s.term, s.match == "") }
func (s searcher) excerpt(text string) []SearchSegment { return excerpt(text, s.term, s.match == "") }

// counted counts the rows of query and returns the query for the asked page of them.
func (s searcher) counted(query *gorm.DB) (int64, *gorm.DB, error) {
	var total int64
	err := query.Session(&gorm.Session{}).Count(&total).Error
	return total, query.Session(&gorm.Session{}).Limit(s.page.Limit).Offset(s.page.Offset), err
}

func (s searcher) contacts() (*SearchGroup[SearchContact], error) {
	query := applyContactSearch(s.db.Model(&models.Contact{}).Where("contacts.user_id = ?", s.userID), s.userID, s.term, s.match)
	total, page, err := s.counted(query)
	if err != nil {
		return nil, err
	}
	var contacts []models.Contact
	// The people without a contact of their own, whose names applyContactSearch also looks at
	if err := orderContactHits(page, s.term, s.match).
		Preload("Relationships", "relationships.user_id = ? AND relationships.related_contact_id IS NULL", s.userID).
		Select("contacts.id", "firstname", "lastname", "nickname", "archived", "email", "phone", "emails", "phones").
		Find(&contacts).Error; err != nil {
		return nil, err
	}
	group := &SearchGroup[SearchContact]{Total: total, Items: make([]SearchContact, len(contacts))}
	for i, c := range contacts {
		hit := SearchContact{ID: c.ID, Archived: c.Archived, Name: s.mark(contactName(c))}
		if !hasMatch(hit.Name) {
			values := []string{c.Email, c.Phone}
			for _, e := range c.Emails {
				values = append(values, e.Value)
			}
			for _, p := range c.Phones {
				values = append(values, p.Value)
			}
			for _, v := range values {
				if segs := s.mark(v); hasMatch(segs) {
					hit.Detail = segs
					break
				}
			}
			// A relationship's name matches anywhere, whatever kind of search this is
			for _, rel := range c.Relationships {
				if segs := highlight(rel.Name, s.term, true); hit.Detail == nil && hasMatch(segs) {
					hit.Detail = segs
				}
			}
		}
		group.Items[i] = hit
	}
	return group, nil
}

func (s searcher) notes() (*SearchGroup[SearchNote], error) {
	query := applyNoteSearch(s.db.Model(&models.Note{}).Where(
		"notes.user_id = ? AND (notes.contact_id IS NULL OR notes.contact_id IN (SELECT id FROM contacts WHERE user_id = ? AND deleted_at IS NULL))",
		s.userID, s.userID), s.term)
	total, page, err := s.counted(query)
	if err != nil {
		return nil, err
	}
	var notes []models.Note
	if err := page.Preload("Contact", "user_id = ?", s.userID).Order("notes.date DESC, notes.id DESC").Find(&notes).Error; err != nil {
		return nil, err
	}
	group := &SearchGroup[SearchNote]{Total: total, Items: make([]SearchNote, len(notes))}
	for i, n := range notes {
		group.Items[i] = SearchNote{ID: n.ID, ContactID: n.ContactID, ContactName: contactName(n.Contact), Date: n.Date, Snippet: s.excerpt(n.Content)}
	}
	return group, nil
}

// Activities are found by their own text only: the people of an activity are in the contacts group.
func (s searcher) activities() (*SearchGroup[SearchActivity], error) {
	query := s.db.Model(&models.Activity{}).Where("activities.user_id = ?", s.userID)
	if s.match != "" {
		query = query.Where("activities.id IN (SELECT rowid FROM activities_fts WHERE activities_fts MATCH ?)", s.match)
	} else {
		query = query.Where(likeAny("LOWER(activities.title)", "LOWER(activities.description)", "LOWER(activities.location)"),
			searchArg(strings.ToLower(s.term)))
	}
	total, page, err := s.counted(query)
	if err != nil {
		return nil, err
	}
	var activities []models.Activity
	if err := page.Preload("Contacts", "contacts.user_id = ?", s.userID).Order("activities.date DESC, activities.id DESC").Find(&activities).Error; err != nil {
		return nil, err
	}
	group := &SearchGroup[SearchActivity]{Total: total, Items: make([]SearchActivity, len(activities))}
	for i, a := range activities {
		hit := SearchActivity{ID: a.ID, Title: s.mark(a.Title), Date: a.Date, Contacts: make([]string, len(a.Contacts))}
		for j, c := range a.Contacts {
			hit.Contacts[j] = contactName(c)
		}
		// The text that matched; when that was the title alone, nothing more
		for _, text := range []string{a.Description, a.Location} {
			if segs := s.excerpt(text); hasMatch(segs) {
				hit.Snippet = segs
				break
			}
		}
		group.Items[i] = hit
	}
	return group, nil
}

// contactName is the name as the header search shows it: first name, "nickname", last name.
func contactName(c models.Contact) string {
	parts := []string{c.Firstname, c.Lastname}
	if nick := strings.TrimSpace(c.Nickname); nick != "" {
		parts = []string{c.Firstname, `"` + nick + `"`, c.Lastname}
	}
	return strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
}

func hasMatch(segs []SearchSegment) bool {
	for _, s := range segs {
		if s.Match {
			return true
		}
	}
	return false
}
