package controllers

import (
	"context"
	"maps"
	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/models"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"gorm.io/gorm"
)

// RegisterSearchOperations adds the global search to a, the authenticated API.
func RegisterSearchOperations(a huma.API) {
	api.Register(a, huma.Operation{
		OperationID: "search", Method: http.MethodGet, Path: "/search",
		Summary: "Search contacts, notes, activities and gifts at once", Tags: []string{"search"},
		Description: "Without type the answer has the four groups, each with its total and one page of results. " +
			"With type only that group is answered. Contacts are found by any of their text (names, e-mail addresses, phone numbers, organization, addresses, websites, messenger handles, circles, custom fields and so on), best match first; " +
			"notes, activities and gifts by their text, newest first. Contacts in the trash, their notes and the gifts that are for no one else are never found. " +
			"The matched text comes as segments, never as HTML.",
	}, search)
}

type searchInput struct {
	Q    string `query:"q" required:"true" doc:"What to search for; the first 200 characters count. Each word matches the start of a word; case and accents are ignored. Digits-only text, and scripts written without spaces (Chinese, Japanese, Korean, Thai, Lao, Khmer, Myanmar, Tibetan), match anywhere"`
	Type string `query:"type" enum:"contacts,notes,activities,gifts," doc:"Only this group"`
	// Strings, so a value that does not parse falls back to its default instead of failing.
	Page  string `query:"page" doc:"Page number, from 1 (default 1)"`
	Limit string `query:"limit" doc:"Results per group, 1 to 100 (default 25)"`
}

type SearchContact struct {
	ID          uint            `json:"id"`
	Name        []SearchSegment `json:"name" doc:"The name with the match marked"`
	Detail      []SearchSegment `json:"detail" doc:"The text that matched, when the name did not"`
	DetailField string          `json:"detail_field" enum:"emails,phones,organization,job_title,department,role,middle_name,addresses,urls,impps,social_profiles,circles,how_we_met,food_preference,work_information,contact_information,note,custom_field,relationship," doc:"Which field detail is from; empty without a detail"`
	DetailName  string          `json:"detail_name" doc:"The name of the custom field that matched, otherwise empty"`
	Archived    bool            `json:"archived"`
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
	EndDate  *time.Time      `json:"end_date,omitempty" doc:"The last day, when the activity spans several days"`
	Snippet  []SearchSegment `json:"snippet" doc:"The description or location around the first match"`
	Contacts []string        `json:"contacts" doc:"The names of the contacts that took part"`
}

type SearchGift struct {
	ID       uint                `json:"id"`
	Title    []SearchSegment     `json:"title"`
	Status   string              `json:"status" enum:"idea,given,received"`
	Date     string              `json:"date" doc:"YYYY, YYYY-MM or YYYY-MM-DD; empty when not known"`
	Snippet  []SearchSegment     `json:"snippet" doc:"The description around the first match"`
	Contacts []SearchGiftContact `json:"contacts" nullable:"false" doc:"The contacts the gift is for or from, those in the trash left out"`
}

// SearchGiftContact is a contact of a found gift: a gift is opened on a contact's page.
type SearchGiftContact struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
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
	Gifts      *SearchGroup[SearchGift]     `json:"gifts,omitempty"`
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
	if err == nil && want("gifts") {
		res.Gifts, err = s.gifts()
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
	query := applyContactSearch(s.db.Model(&models.Contact{}).Where("contacts.user_id = ?", s.userID), s.userID, s.term, s.match, true)
	total, page, err := s.counted(query)
	if err != nil {
		return nil, err
	}
	var contacts []models.Contact
	// The people without a contact of their own, whose names applyContactSearch also looks at
	if err := orderContactHits(page, s.term, s.match).
		Preload("Relationships", "relationships.user_id = ? AND relationships.related_contact_id IS NULL", s.userID).
		Omit("photo", "photo_thumbnail", "vcard_extra").
		Find(&contacts).Error; err != nil {
		return nil, err
	}
	group := &SearchGroup[SearchContact]{Total: total, Items: make([]SearchContact, len(contacts))}
	for i, c := range contacts {
		hit := SearchContact{ID: c.ID, Archived: c.Archived, Name: s.mark(contactName(c))}
		for _, text := range contactTexts(c) {
			if hasMatch(hit.Name) {
				break
			}
			segs := s.excerpt(text.value)
			if text.field == "relationship" {
				segs = highlight(text.value, s.term, true) // these names match anywhere, whatever the search
			}
			if hasMatch(segs) {
				hit.Detail, hit.DetailField, hit.DetailName = segs, text.field, text.name
				break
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
		hit := SearchActivity{ID: a.ID, Title: s.mark(a.Title), Date: a.Date, EndDate: a.EndDate, Contacts: make([]string, len(a.Contacts))}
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

// Gifts are found by their own text, like activities. A gift is only reached through a
// contact, so one whose contacts are all in the trash is not found.
func (s searcher) gifts() (*SearchGroup[SearchGift], error) {
	query := s.db.Model(&models.Gift{}).Where(
		"gifts.user_id = ? AND gifts.id IN (SELECT gc.gift_id FROM gift_contacts gc JOIN contacts c ON c.id = gc.contact_id WHERE c.user_id = ? AND c.deleted_at IS NULL)",
		s.userID, s.userID)
	if s.match != "" {
		query = query.Where("gifts.id IN (SELECT rowid FROM gifts_fts WHERE gifts_fts MATCH ?)", s.match)
	} else {
		query = query.Where(likeAny("LOWER(gifts.title)", "LOWER(gifts.description)"), searchArg(strings.ToLower(s.term)))
	}
	total, page, err := s.counted(query)
	if err != nil {
		return nil, err
	}
	var gifts []models.Gift
	if err := page.Preload("Contacts", participantNames(s.userID)).Order("gifts.date DESC, gifts.id DESC").Find(&gifts).Error; err != nil {
		return nil, err
	}
	group := &SearchGroup[SearchGift]{Total: total, Items: make([]SearchGift, len(gifts))}
	for i, g := range gifts {
		hit := SearchGift{ID: g.ID, Title: s.mark(g.Title), Status: g.Status, Date: g.Date, Contacts: make([]SearchGiftContact, len(g.Contacts))}
		for j, c := range g.Contacts {
			hit.Contacts[j] = SearchGiftContact{ID: c.ID, Name: contactName(c)}
		}
		if segs := s.excerpt(g.Description); hasMatch(segs) {
			hit.Snippet = segs
		}
		group.Items[i] = hit
	}
	return group, nil
}

// contactText is one searchable text of a contact; name is set for a custom field.
type contactText struct{ field, name, value string }

// contactTexts lists what a contact is found by besides its name, in the order a result
// looks for the text that matched. field is the key the web app labels the field by.
func contactTexts(c models.Contact) []contactText {
	texts := []contactText{{field: "emails", value: c.Email}, {field: "phones", value: c.Phone}}
	add := func(field, value string) { texts = append(texts, contactText{field: field, value: value}) }
	for _, e := range c.Emails {
		add("emails", e.Value)
	}
	for _, p := range c.Phones {
		add("phones", p.Value)
		if p.Typed != p.Value {
			add("phones", p.Typed)
		}
	}
	add("organization", c.Organization)
	add("job_title", c.JobTitle)
	add("department", c.Department)
	add("role", c.Role)
	add("middle_name", c.MiddleName)
	for _, a := range c.Addresses {
		add("addresses", models.FormatAddress(a))
	}
	add("addresses", c.Address)
	for _, u := range c.URLs {
		add("urls", u.Value)
	}
	for _, i := range c.IMPPs {
		add("impps", i.Value)
	}
	for _, p := range c.SocialProfiles {
		add("social_profiles", p.Value)
	}
	for _, circle := range c.Circles {
		add("circles", circle)
	}
	add("how_we_met", c.HowWeMet)
	add("food_preference", c.FoodPreference)
	add("work_information", c.WorkInformation)
	add("contact_information", c.ContactInformation)
	add("note", c.Note)
	for _, name := range slices.Sorted(maps.Keys(c.CustomFields)) {
		texts = append(texts, contactText{field: "custom_field", name: name, value: c.CustomFields[name]})
	}
	for _, rel := range c.Relationships {
		add("relationship", rel.Name)
	}
	return texts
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
