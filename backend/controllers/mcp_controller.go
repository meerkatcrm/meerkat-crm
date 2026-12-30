package controllers

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"math"
	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/fuzzy"
	"meerkat/middleware"
	"meerkat/models"
	"meerkat/phone"
	"meerkat/services"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gorm.io/gorm"
)

// The MCP server lets an AI assistant (Claude Code, Claude Desktop and the like) work
// with the user's contacts. It is deliberately small, because a client sends every tool
// description with every conversation: a handful of tools for what one asks an
// assistant, with short answers. Nothing here deletes; that stays in the web app.
//
// Assistants often take dictation, so names arrive misspelled. No tool takes a name
// where it needs a contact: find_contacts resolves one to candidates (package fuzzy),
// and the assistant passes an id on, asking the user when it is unsure.

const mcpInstructions = "Meerkat CRM holds the user's personal contacts with their notes, activities and reminders. " +
	"Names are often misspelled or misheard. Before a tool that takes a contact_id, call find_contacts with the name as given " +
	"and use an id it returns. A match of 1 is the name as given; anything lower is a guess, and names that only sound alike " +
	"(Lena and Leon) still score 0.9. Before adding or changing anything, tell the user who you found and let them confirm, " +
	"unless exactly one person matches at 1. Dates are YYYY-MM-DD."

const (
	mcpCandidates       = 8    // the most people find_contacts answers with
	mcpWeakMatch        = 0.5  // below this a contact is not a candidate for a name
	mcpLikelyDuplicate  = 0.85 // from this on create_contact asks before adding the name again
	mcpHistory          = 5    // the notes and activities get_contact shows unless asked for more
	mcpMaxHistory       = 50
	mcpTextLength       = 500 // the most characters of a note or description in an answer
	mcpUpcomingDays     = 14
	mcpMaxUpcomingDays  = 28 // BirthdaysThisAndNextMonth covers no more on 31 January
	mcpSearchResultsMax = "10"
	mcpNameLength       = 100 // find_contacts reads no more of a name
	mcpMaxReminders     = 50  // the most reminders in an answer; upcoming leaves the longest overdue out first
	mcpMaxGifts         = 50  // the most gifts get_contact shows, latest first
)

// MCPHandler serves the Model Context Protocol over HTTP: one JSON answer per POST, no
// sessions. It answers only an API token, and only of a user who turned MCP on in the
// settings, which nobody has by default.
//
// There are two servers. The slim one has the tools for every day. The full one has
// those and the tools to change what is there (mcp_full_controller.go). They are two
// URLs, so that the user adds both to an assistant and turns the full one on there
// when it is needed: its tool list is twice the size.
func MCPHandler(full bool) gin.HandlerFunc {
	schemas := mcp.NewSchemaCache() // a server is built per request; the tools' schemas only once
	handler := mcp.NewStreamableHTTPHandler(func(req *http.Request) *mcp.Server {
		return newMCPServer(req.Context(), schemas, full)
	}, &mcp.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true,
		// The check guards servers that trust whoever reaches them on localhost against
		// DNS rebinding. Every request here carries an API token, which a web page does
		// not have, and the check would turn away a reverse proxy on the same host.
		DisableLocalhostProtection: true,
	})
	return func(c *gin.Context) {
		userID, ok := currentUserID(c)
		if !ok {
			return
		}
		// The web app's session must not reach the tools: a page could then call them
		// with the user's cookie.
		if !c.GetBool("isAPIToken") {
			apperrors.AbortWithError(c, apperrors.ErrForbidden("The MCP server needs an API token"))
			return
		}
		var enabled int64
		if err := c.MustGet("db").(*gorm.DB).Model(&models.User{}).Where("id = ? AND mcp_enabled = ?", userID, true).Count(&enabled).Error; err != nil {
			apperrors.AbortWithError(c, apperrors.ErrDatabase("query user").WithError(err))
			return
		}
		if enabled == 0 {
			apperrors.AbortWithError(c, apperrors.ErrForbidden("The MCP server is switched off. Turn it on in Meerkat under Settings, Integrations."))
			return
		}
		handler.ServeHTTP(c.Writer, c.Request.WithContext(api.WithGin(c.Request.Context(), c)))
	}
}

// newMCPServer returns the server for one request. ctx carries the request's Gin
// context, so that the tools can call the operations' handlers.
func newMCPServer(ctx context.Context, schemas *mcp.SchemaCache, full bool) *mcp.Server {
	instructions := mcpInstructions
	if full {
		instructions += mcpFullInstructions
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "meerkat-crm", Title: "Meerkat CRM", Version: "1"},
		&mcp.ServerOptions{Instructions: instructions, SchemaCache: schemas})
	s := mcpSession{ctx, full}
	mcpTool(server, ctx, "find_contacts", true, s.findContacts,
		"Find contacts by a name that may be misspelled or misheard. Answers with the best candidates and how well each matches, from 0 to 1.")
	mcpTool(server, ctx, "get_contact", true, s.getContact,
		"Show a contact: details, relationships, life events, gifts, open reminders and the latest notes and activities.")
	mcpTool(server, ctx, "search", true, s.search,
		"Full-text search in contacts (employer, address, circle and every other field), notes, activities and gifts. For a person's name use find_contacts.")
	mcpTool(server, ctx, "upcoming", true, s.upcoming,
		"List the reminders that are overdue or due in the next days, and the birthdays in that time.")
	mcpTool(server, ctx, "add_note", false, s.addNote, "Add a note about a contact.")
	mcpTool(server, ctx, "log_activity", false, s.logActivity, "Record something done with one or more contacts, such as a call, a meal or a trip.")
	mcpTool(server, ctx, "add_reminder", false, s.addReminder, "Set a reminder about a contact.")
	mcpTool(server, ctx, "add_gift", false, s.addGift, "Add a gift idea for contacts, or a gift given to or received from them.")
	mcpTool(server, ctx, "create_contact", false, s.createContact,
		"Add a contact; firstname is required. When someone with a similar name exists, nothing is added and they are listed instead.")
	mcpTool(server, ctx, "update_contact", false, s.updateContact,
		"Change the given fields of a contact; the others stay as they are. A field cannot be emptied here.")
	if full {
		addFullMCPTools(server, ctx, s)
	}
	return server
}

// mcpTool adds a tool whose answer is compact JSON text. The tools declare no output
// schema: it would be sent with every conversation and tell the assistant little.
func mcpTool[In any](server *mcp.Server, ctx context.Context, name string, readOnly bool, run func(In) (any, error), description string) {
	mcpToolThat(server, ctx, name, readOnly, false, run, description)
}

// mcpToolThat is mcpTool for a tool that may be destructive: one that removes something.
func mcpToolThat[In any](server *mcp.Server, ctx context.Context, name string, readOnly, destructive bool, run func(In) (any, error), description string) {
	no := false
	mcp.AddTool(server, &mcp.Tool{
		Name: name, Description: description,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: readOnly, DestructiveHint: &destructive, OpenWorldHint: &no},
	}, func(_ context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		var text []byte
		answer, err := run(in)
		if err == nil {
			text, err = json.Marshal(answer)
		}
		if err != nil {
			// An AppError's message is written for the client; what caused it goes to
			// the log, as does any other error, which the client is not told.
			appErr := (*apperrors.AppError)(nil)
			if !errors.As(err, &appErr) {
				appErr = apperrors.ErrInternal("The tool failed").WithError(err)
			}
			apperrors.LogError(api.Gin(ctx), appErr)
			// The reason says what is wrong with a field; the message only names it.
			message := appErr.Message
			if reason, ok := appErr.Details["reason"].(string); ok && reason != "" {
				message += ": " + reason
			}
			return nil, nil, errors.New(message)
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(text)}}}, nil, nil
	})
}

// mcpSession runs the tools of one request. On the full server the answers carry the
// ids its tools take.
type mcpSession struct {
	ctx  context.Context
	full bool
}

// id is an entry's id on the full server and nothing on the slim one.
func (s mcpSession) id(id uint) uint {
	if !s.full {
		return 0
	}
	return id
}

// withID adds an entry's id to its line in an answer of the full server.
func (s mcpSession) withID(line string, id uint) string {
	if !s.full {
		return line
	}
	return line + " (id " + strconv.FormatUint(uint64(id), 10) + ")"
}

// mcpPerson is a contact in a list.
type mcpPerson struct {
	ID           uint     `json:"id"`
	Name         string   `json:"name"`
	Organization string   `json:"organization,omitempty"`
	Circles      []string `json:"circles,omitempty"`
	Archived     bool     `json:"archived,omitempty"`
	Deceased     bool     `json:"deceased,omitempty"`
	Match        float64  `json:"match,omitempty"`
}

func toMCPPerson(c models.Contact) mcpPerson {
	return mcpPerson{ID: c.ID, Name: contactName(c), Organization: c.Organization, Circles: c.Circles, Archived: c.Archived, Deceased: c.IsDeceased}
}

// mcpContact is a contact in full. Empty fields are left out.
type mcpContact struct {
	mcpPerson
	Birthday           string            `json:"birthday,omitempty"`
	Emails             []string          `json:"emails,omitempty"`
	Phones             []string          `json:"phones,omitempty"`
	Addresses          []string          `json:"addresses,omitempty"`
	Websites           []string          `json:"websites,omitempty"`
	Messengers         []string          `json:"messengers,omitempty"`
	SocialProfiles     []string          `json:"social_profiles,omitempty"`
	JobTitle           string            `json:"job_title,omitempty"`
	HowWeMet           string            `json:"how_we_met,omitempty"`
	FoodPreference     string            `json:"food_preference,omitempty"`
	WorkInformation    string            `json:"work_information,omitempty"`
	ContactInformation string            `json:"contact_information,omitempty"`
	About              string            `json:"about,omitempty"`
	CustomFields       map[string]string `json:"custom_fields,omitempty"`
	Relationships      []string          `json:"relationships,omitempty"`
	LifeEvents         []string          `json:"life_events,omitempty"`
	Jobs               []string          `json:"jobs,omitempty"` // the full server only
	Gifts              []mcpGift         `json:"gifts,omitempty"`
	Reminders          []mcpReminder     `json:"reminders,omitempty"`
	Notes              []mcpNote         `json:"notes,omitempty"`
	Activities         []mcpActivity     `json:"activities,omitempty"`
}

type mcpReminder struct {
	ID         uint   `json:"id"`
	Due        string `json:"due"`
	Message    string `json:"message"`
	Recurrence string `json:"recurrence,omitempty"` // left out for a reminder that happens once
	ContactID  uint   `json:"contact_id,omitempty"`
	Contact    string `json:"contact,omitempty"`
}

func toMCPReminder(m models.Reminder) mcpReminder {
	reminder := mcpReminder{ID: m.ID, Due: m.RemindAt.Format(time.DateOnly), Message: m.Message}
	if m.Recurrence != "once" {
		reminder.Recurrence = m.Recurrence
	}
	return reminder
}

// mcpGift is a gift of a contact: an idea, or one given to or received from them.
type mcpGift struct {
	ID     uint     `json:"id,omitempty"` // the full server only
	Title  string   `json:"title"`
	Status string   `json:"status"`
	Date   string   `json:"date,omitempty"`
	Text   string   `json:"text,omitempty"`
	URL    string   `json:"url,omitempty"`
	With   []string `json:"with,omitempty"` // the other contacts the gift is for or from
}

type mcpNote struct {
	ID        uint   `json:"id,omitempty"` // the full server only
	Date      string `json:"date"`
	Text      string `json:"text"`
	ContactID *uint  `json:"contact_id,omitempty"`
	Contact   string `json:"contact,omitempty"`
}

type mcpActivity struct {
	ID    uint     `json:"id,omitempty"` // the full server only
	Date  string   `json:"date"`
	Title string   `json:"title"`
	Text  string   `json:"text,omitempty"`
	With  []string `json:"with,omitempty"`
}

// clip cuts text to what an answer shows of a note or a description.
func clip(text string) string {
	if r := []rune(text); len(r) > mcpTextLength {
		return string(r[:mcpTextLength]) + "…"
	}
	return text
}

// mcpDay parses a day given to a tool; empty is today.
func mcpDay(r request, field, day string) (time.Time, error) {
	if day == "" {
		now := middleware.RequestNow(r.c)
		return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC), nil
	}
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return t, apperrors.ErrInvalidInput(field, field+" must be a date as YYYY-MM-DD")
	}
	return t, nil
}

// mcpValidate runs a body's `validate` tags, as huma does before it calls a handler.
func mcpValidate(body any) error {
	var messages []string
	for _, e := range middleware.ValidateStructJSON(body) {
		messages = append(messages, e.Message)
	}
	if len(messages) > 0 {
		return apperrors.ErrValidation(strings.Join(messages, "; "))
	}
	return nil
}

// people returns the contacts that name could mean, best match first. It scores every
// contact of the user: no index knows that "Maier" sounds like Meyer. That is a few
// milliseconds for the thousands of contacts a personal address book has.
func people(r request, name string, atLeast float64) ([]mcpPerson, error) {
	var contacts []models.Contact
	if err := r.db.Select("ID", "Firstname", "Lastname", "Nickname", "MiddleName", "Organization", "Circles", "Archived", "IsDeceased").
		Where("user_id = ?", r.userID).Find(&contacts).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve contacts").WithError(err)
	}
	if asRunes := []rune(name); len(asRunes) > mcpNameLength {
		name = string(asRunes[:mcpNameLength]) // scoring costs the length of the name per contact
	}
	found := []mcpPerson{}
	for _, c := range contacts {
		names := []string{c.Firstname, c.MiddleName, c.Lastname, c.Nickname}
		if strings.TrimSpace(strings.Join(names, "")) == "" {
			names = []string{c.Organization} // a contact without a name goes by its organization
		}
		if match := fuzzy.Score(name, names...); match >= atLeast {
			person := toMCPPerson(c)
			person.Match = math.Round(match*100) / 100
			found = append(found, person)
		}
	}
	slices.SortStableFunc(found, func(a, b mcpPerson) int {
		return cmp.Or(cmp.Compare(b.Match, a.Match), cmp.Compare(btoi(a.Archived), btoi(b.Archived)), cmp.Compare(a.ID, b.ID))
	})
	return found[:min(len(found), mcpCandidates)], nil
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

type mcpFindContactsInput struct {
	Name string `json:"name" jsonschema:"The name as heard or typed: first name, last name, nickname, or several of them"`
}

func (s mcpSession) findContacts(in mcpFindContactsInput) (any, error) {
	r, err := requestOf(s.ctx)
	if err != nil {
		return nil, err
	}
	found, err := people(r, in.Name, mcpWeakMatch)
	return map[string]any{"contacts": found}, err
}

type mcpGetContactInput struct {
	ContactID uint `json:"contact_id"`
	History   int  `json:"history,omitempty" jsonschema:"How many of the latest notes and activities to show: 5 unless given, 50 at most"`
}

func (s mcpSession) getContact(in mcpGetContactInput) (any, error) {
	if in.History <= 0 {
		in.History = mcpHistory
	}
	return s.contact(in.ContactID, min(in.History, mcpMaxHistory))
}

// contact loads a contact with its relationships and open reminders, and with the
// latest history notes and activities.
func (s mcpSession) contact(id uint, history int) (*mcpContact, error) {
	r, err := requestOf(s.ctx)
	if err != nil {
		return nil, err
	}
	c, appErr := loadOwned[models.Contact](r.db.Omit("photo", "photo_thumbnail", "vcard_extra").
		Preload("Relationships", "relationships.user_id = ?", r.userID).
		Preload("Reminders", func(db *gorm.DB) *gorm.DB {
			return db.Where("reminders.user_id = ? AND completed = ?", r.userID, false).Order("remind_at").Limit(mcpMaxReminders)
		}), r.userID, id, "Contact")
	if appErr != nil {
		return nil, appErr
	}
	contact := &mcpContact{
		mcpPerson: toMCPPerson(c), Birthday: c.Birthday, JobTitle: c.JobTitle,
		HowWeMet: clip(c.HowWeMet), FoodPreference: clip(c.FoodPreference), WorkInformation: clip(c.WorkInformation),
		ContactInformation: clip(c.ContactInformation), About: clip(c.Note), CustomFields: map[string]string{},
		Emails:     mapSlice(c.Emails, func(e models.ContactEmail) string { return e.Value }),
		Phones:     mapSlice(c.Phones, func(p models.ContactPhone) string { return p.Value }),
		Addresses:  mapSlice(c.Addresses, models.FormatAddress),
		Websites:   mapSlice(c.URLs, func(u models.ContactURL) string { return u.Value }),
		Messengers: mapSlice(c.IMPPs, func(i models.ContactIMPP) string { return strings.TrimPrefix(i.Type+": "+i.Value, ": ") }),
		SocialProfiles: mapSlice(c.SocialProfiles, func(p models.ContactSocialProfile) string {
			return strings.TrimPrefix(p.Type+": "+p.Value, ": ")
		}),
		Reminders:  mapSlice(c.Reminders, toMCPReminder),
		Notes:      []mcpNote{},
		Activities: []mcpActivity{},
	}
	for name, value := range c.CustomFields {
		contact.CustomFields[name] = clip(value)
	}
	for _, rel := range c.Relationships {
		contact.Relationships = append(contact.Relationships, s.withID(rel.Type+": "+rel.Name, rel.ID))
	}
	// All of them, like the relationships: a contact has a handful.
	var events []models.LifeEvent
	if err := r.db.Where("user_id = ? AND contact_id = ?", r.userID, c.ID).
		Order("date DESC, id DESC").Find(&events).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve life events").WithError(err)
	}
	for _, event := range events {
		contact.LifeEvents = append(contact.LifeEvents, s.withID(event.Type+": "+event.Date, event.ID))
	}
	if s.full {
		if contact.Jobs, err = s.jobs(r, c.ID); err != nil {
			return nil, err
		}
	}
	var gifts []models.Gift
	if err := r.db.Preload("Contacts", participantNames(r.userID)).
		Where("gifts.user_id = ? AND gifts.id IN (SELECT gift_id FROM gift_contacts WHERE contact_id = ?)", r.userID, c.ID).
		Order("gifts.date DESC, gifts.id DESC").Limit(mcpMaxGifts).Find(&gifts).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve gifts").WithError(err)
	}
	for _, g := range gifts {
		gift := mcpGift{ID: s.id(g.ID), Title: g.Title, Status: g.Status, Date: g.Date, Text: clip(g.Description), URL: g.URL}
		for _, other := range g.Contacts {
			if other.ID != c.ID {
				gift.With = append(gift.With, contactName(other))
			}
		}
		contact.Gifts = append(contact.Gifts, gift)
	}
	if history == 0 {
		contact.Notes, contact.Activities = nil, nil
		return contact, nil
	}

	var notes []models.Note
	if err := r.db.Where("contact_id = ? AND user_id = ?", c.ID, r.userID).Order("date DESC, id DESC").Limit(history).Find(&notes).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve notes").WithError(err)
	}
	for _, n := range notes {
		contact.Notes = append(contact.Notes, mcpNote{ID: s.id(n.ID), Date: n.Date.Format(time.DateOnly), Text: clip(n.Content)})
	}
	var activities []models.Activity
	if err := r.db.Preload("Contacts", participantNames(r.userID)).
		Where("activities.user_id = ? AND activities.id IN (SELECT activity_id FROM activity_contacts WHERE contact_id = ?)", r.userID, c.ID).
		Order("date DESC, id DESC").Limit(history).Find(&activities).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve activities").WithError(err)
	}
	for _, a := range activities {
		activity := mcpActivity{ID: s.id(a.ID), Date: a.Date.Format(time.DateOnly), Title: a.Title, Text: clip(strings.TrimSpace(a.Description + "\n" + a.Location))}
		for _, other := range a.Contacts {
			if other.ID != c.ID {
				activity.With = append(activity.With, contactName(other))
			}
		}
		contact.Activities = append(contact.Activities, activity)
	}
	return contact, nil
}

type mcpSearchInput struct {
	Query string `json:"query" jsonschema:"Words to look for; each matches the start of a word"`
}

func (s mcpSession) search(in mcpSearchInput) (any, error) {
	found, err := search(s.ctx, &searchInput{Q: in.Query, Limit: mcpSearchResultsMax})
	if err != nil {
		return nil, err
	}
	text := func(segments []SearchSegment) string {
		var b strings.Builder
		for _, segment := range segments {
			b.WriteString(segment.Text)
		}
		return b.String()
	}
	type contactHit struct {
		ID      uint   `json:"id"`
		Name    string `json:"name"`
		FoundIn string `json:"found_in,omitempty"`
	}
	contacts, notes, activities, gifts := []contactHit{}, []mcpNote{}, []mcpActivity{}, []mcpGift{}
	for _, c := range found.Body.Contacts.Items {
		hit := contactHit{ID: c.ID, Name: text(c.Name)}
		if c.DetailField != "" {
			hit.FoundIn = cmp.Or(c.DetailName, c.DetailField) + ": " + text(c.Detail)
		}
		contacts = append(contacts, hit)
	}
	for _, n := range found.Body.Notes.Items {
		notes = append(notes, mcpNote{ID: s.id(n.ID), Date: n.Date.Format(time.DateOnly), Text: text(n.Snippet), ContactID: n.ContactID, Contact: n.ContactName})
	}
	for _, a := range found.Body.Activities.Items {
		activities = append(activities, mcpActivity{ID: s.id(a.ID), Date: a.Date.Format(time.DateOnly), Title: text(a.Title), Text: text(a.Snippet), With: a.Contacts})
	}
	for _, g := range found.Body.Gifts.Items {
		gift := mcpGift{ID: s.id(g.ID), Title: text(g.Title), Status: g.Status, Date: g.Date, Text: text(g.Snippet)}
		for _, c := range g.Contacts {
			gift.With = append(gift.With, c.Name)
		}
		gifts = append(gifts, gift)
	}
	answer := map[string]any{"contacts": contacts, "notes": notes, "activities": activities, "gifts": gifts}
	if b := found.Body; b.Contacts.Total > int64(len(contacts)) || b.Notes.Total > int64(len(notes)) || b.Activities.Total > int64(len(activities)) || b.Gifts.Total > int64(len(gifts)) {
		answer["more_results"] = true // there is no second page: the assistant narrows the query
	}
	return answer, nil
}

type mcpUpcomingInput struct {
	Days int `json:"days,omitempty" jsonschema:"How many days ahead to look: 14 unless given, 28 at most"`
}

func (s mcpSession) upcoming(in mcpUpcomingInput) (any, error) {
	r, err := requestOf(s.ctx)
	if err != nil {
		return nil, err
	}
	if in.Days <= 0 {
		in.Days = mcpUpcomingDays
	}
	days := min(in.Days, mcpMaxUpcomingDays)
	now := middleware.RequestNow(r.c)

	var due []models.Reminder
	if err := r.db.Preload("Contact", participantNames(r.userID)).
		Where("user_id = ? AND completed = ? AND remind_at < ?", r.userID, false, dayOf(now).AddDate(0, 0, days+1)).
		Order("remind_at DESC").Limit(mcpMaxReminders + 1).Find(&due).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve reminders").WithError(err)
	}
	// Read latest first, so that a backlog of old reminders cannot push out the ones
	// due now. A contact in the trash took its reminders there with it
	// (models.DeleteContactCascade), so none of these is without a contact.
	answer := map[string]any{}
	if len(due) > mcpMaxReminders {
		due, answer["more_reminders"] = due[:mcpMaxReminders], true
	}
	slices.Reverse(due)
	reminders := mapSlice(due, func(m models.Reminder) mcpReminder {
		reminder := toMCPReminder(m)
		reminder.ContactID, reminder.Contact = m.Contact.ID, contactName(m.Contact)
		return reminder
	})

	all, err := services.BirthdaysThisAndNextMonth(r.db, r.userID, now)
	if err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve upcoming birthdays").WithError(err)
	}
	type birthday struct {
		Name      string `json:"name"`
		Birthday  string `json:"birthday"`
		InDays    int    `json:"in_days"`
		ContactID uint   `json:"contact_id,omitempty"`
		// A relative who is not a contact has no id of their own: of says whose relative
		// they are and of_contact_id is that contact, so nothing is filed under the
		// relative's name by mistake.
		Of          string `json:"of,omitempty"`
		OfContactID uint   `json:"of_contact_id,omitempty"`
	}
	birthdays := []birthday{}
	for _, b := range all {
		if inDays := services.DaysUntilBirthday(b.Birthday, now); inDays <= days {
			entry := birthday{Name: b.Name, Birthday: b.Birthday, InDays: inDays, ContactID: b.ContactID}
			if b.Type == "relationship" {
				entry.ContactID, entry.OfContactID = 0, b.ContactID
				entry.Of = b.RelationshipType + " of " + b.AssociatedContactName
			}
			birthdays = append(birthdays, entry)
		}
	}
	// today tells an assistant that does not know the date which reminders are overdue.
	answer["today"], answer["reminders"], answer["birthdays"] = now.Format(time.DateOnly), reminders, birthdays
	answer["days"] = days // what was looked at: a longer wish is cut to mcpMaxUpcomingDays
	return answer, nil
}

type mcpAddNoteInput struct {
	ContactID uint   `json:"contact_id"`
	Text      string `json:"text"`
	Date      string `json:"date,omitempty" jsonschema:"The day the note is about; today unless given"`
}

func (s mcpSession) addNote(in mcpAddNoteInput) (any, error) {
	r, err := requestOf(s.ctx)
	if err != nil {
		return nil, err
	}
	date, err := mcpDay(r, "date", in.Date)
	if err != nil {
		return nil, err
	}
	body := NoteBody{Content: in.Text, Date: date}
	if err := mcpValidate(&body); err != nil {
		return nil, err
	}
	saved, err := createContactNote(s.ctx, &idNoteBodyInput{ID: in.ContactID, Body: body})
	if err != nil {
		return nil, err
	}
	return map[string]any{"note_id": saved.Body.Note.ID}, nil
}

type mcpLogActivityInput struct {
	Title       string `json:"title" jsonschema:"What was done, in a few words"`
	ContactIDs  []uint `json:"contact_ids" jsonschema:"The contacts who took part"`
	Date        string `json:"date,omitempty" jsonschema:"The day it happened; today unless given"`
	Description string `json:"description,omitempty"`
	Location    string `json:"location,omitempty"`
}

func (s mcpSession) logActivity(in mcpLogActivityInput) (any, error) {
	r, err := requestOf(s.ctx)
	if err != nil {
		return nil, err
	}
	date, err := mcpDay(r, "date", in.Date)
	if err != nil {
		return nil, err
	}
	body := ActivityBody{Title: in.Title, Description: in.Description, Location: in.Location, Date: date, ContactIDs: in.ContactIDs}
	if err := mcpValidate(&body); err != nil {
		return nil, err
	}
	saved, err := createActivity(s.ctx, &activityBodyInput{Body: body})
	if err != nil {
		return nil, err
	}
	return map[string]any{"activity_id": saved.Body.Activity.ID}, nil
}

type mcpAddReminderInput struct {
	ContactID  uint   `json:"contact_id"`
	Message    string `json:"message"`
	Date       string `json:"date" jsonschema:"The day the reminder is due"`
	Recurrence string `json:"recurrence,omitempty" jsonschema:"once (unless given), weekly, monthly, quarterly, six-months or yearly"`
}

func (s mcpSession) addReminder(in mcpAddReminderInput) (any, error) {
	r, err := requestOf(s.ctx)
	if err != nil {
		return nil, err
	}
	if in.Date == "" {
		return nil, apperrors.ErrInvalidInput("date", "date is required")
	}
	date, err := mcpDay(r, "date", in.Date)
	if err != nil {
		return nil, err
	}
	body := ReminderBody{Message: in.Message, RemindAt: date, Recurrence: cmp.Or(in.Recurrence, "once")}
	if err := mcpValidate(&body); err != nil {
		return nil, err
	}
	saved, err := createContactReminder(s.ctx, &idReminderBodyInput{ID: in.ContactID, Body: body})
	if err != nil {
		return nil, err
	}
	return map[string]any{"reminder_id": saved.Body.Reminder.ID, "due": saved.Body.Reminder.RemindAt.Format(time.DateOnly)}, nil
}

type mcpAddGiftInput struct {
	Title       string `json:"title"`
	ContactIDs  []uint `json:"contact_ids" jsonschema:"Who it is for or from"`
	Status      string `json:"status,omitempty" jsonschema:"idea (unless given), given or received"`
	Date        string `json:"date,omitempty" jsonschema:"When, or the occasion of an idea: YYYY, YYYY-MM or YYYY-MM-DD"`
	Description string `json:"description,omitempty"`
	URL         string `json:"url,omitempty"`
}

func (s mcpSession) addGift(in mcpAddGiftInput) (any, error) {
	body := GiftBody{
		Title: strings.TrimSpace(in.Title), Description: in.Description, URL: strings.TrimSpace(in.URL),
		Status: cmp.Or(in.Status, models.GiftIdea), Date: in.Date, ContactIDs: in.ContactIDs,
	}
	if err := mcpValidate(&body); err != nil {
		return nil, err
	}
	saved, err := createGift(s.ctx, &giftBodyInput{Body: body})
	if err != nil {
		return nil, err
	}
	return map[string]any{"gift_id": saved.Body.ID, "status": saved.Body.Status}, nil
}

// mcpContactFields are the contact fields an assistant may set. The json names are
// those of models.ContactInput, which update_contact lays them over.
type mcpContactFields struct {
	Firstname      string   `json:"firstname,omitempty"`
	Lastname       string   `json:"lastname,omitempty"`
	Nickname       string   `json:"nickname,omitempty"`
	Birthday       string   `json:"birthday,omitempty" jsonschema:"YYYY-MM-DD, or --MM-DD when the year is unknown"`
	Organization   string   `json:"organization,omitempty" jsonschema:"The employer"`
	JobTitle       string   `json:"job_title,omitempty"`
	Circles        []string `json:"circles,omitempty" jsonschema:"The groups the contact is in, such as Family or Work; replaces the ones they had, and an empty list is ignored"`
	HowWeMet       string   `json:"how_we_met,omitempty"`
	FoodPreference string   `json:"food_preference,omitempty"`
	Email          string   `json:"add_email,omitempty" jsonschema:"An e-mail address to add"`
	Phone          string   `json:"add_phone,omitempty" jsonschema:"A phone number to add"`
}

// applyTo lays the given fields over body.
func (f mcpContactFields) applyTo(body *ContactBody, region string) error {
	given, err := json.Marshal(f)
	if err == nil {
		err = json.Unmarshal(given, &body.ContactInput)
	}
	if err != nil {
		return err
	}
	if f.Email != "" && !slices.ContainsFunc(body.Emails, func(e models.ContactEmail) bool { return strings.EqualFold(e.Value, f.Email) }) {
		body.Emails = append(body.Emails, models.ContactEmail{Value: f.Email})
	}
	_, label := phone.Split(f.Phone)
	known := func(p models.ContactPhone) bool {
		_, had := phone.Split(p.Value)
		// The same number with a label it does not have yet is something new to keep.
		return phone.Key(p.Value, region) == phone.Key(f.Phone, region) &&
			(label == "" || strings.EqualFold(label, had) || strings.EqualFold(label, p.Type))
	}
	if f.Phone != "" && !slices.ContainsFunc(body.Phones, known) {
		body.Phones = append(body.Phones, models.ContactPhone{Value: f.Phone})
	}
	return mcpValidate(&body.ContactInput)
}

type mcpCreateContactInput struct {
	mcpContactFields
	AllowDuplicate bool `json:"allow_duplicate,omitempty" jsonschema:"Add the contact although someone with a similar name exists. Only after the user said this is another person"`
}

func (s mcpSession) createContact(in mcpCreateContactInput) (any, error) {
	r, err := requestOf(s.ctx)
	if err != nil {
		return nil, err
	}
	if !in.AllowDuplicate {
		similar, err := people(r, in.Firstname+" "+in.Lastname, mcpLikelyDuplicate)
		if err != nil {
			return nil, err
		}
		if len(similar) > 0 {
			return map[string]any{
				"created": false, "similar": similar,
				"next": "Ask the user whether they mean one of these. If it is another person, call again with allow_duplicate.",
			}, nil
		}
	}
	region, err := models.DefaultRegion(r.db, r.userID)
	if err != nil {
		return nil, err
	}
	var body ContactBody
	if err := in.applyTo(&body, region); err != nil {
		return nil, err
	}
	saved, err := createContact(s.ctx, &contactBodyInput{Body: body})
	if err != nil {
		return nil, err
	}
	return s.contact(saved.Body.Contact.ID, 0)
}

type mcpUpdateContactInput struct {
	ContactID uint `json:"contact_id"`
	mcpContactFields
}

func (s mcpSession) updateContact(in mcpUpdateContactInput) (any, error) {
	r, err := requestOf(s.ctx)
	if err != nil {
		return nil, err
	}
	contact, appErr := loadOwned[models.Contact](r.db.Omit("photo", "photo_thumbnail", "vcard_extra"), r.userID, in.ContactID, "Contact")
	if appErr != nil {
		return nil, appErr
	}
	body, before, err := mcpContactBody(contact)
	if err != nil {
		return nil, err
	}
	region, err := models.DefaultRegion(r.db, r.userID)
	if err != nil {
		return nil, err
	}
	if err := in.applyTo(&body, region); err != nil {
		return nil, err
	}
	return s.saveContact(in.ContactID, body, before)
}

// mcpContactBody is the body that saves contact as it is, and that body as JSON. An
// update replaces the whole contact, so it starts from the contact as the API returns
// it, which is what the web app sends back too. A field added to the contact later is
// then carried over without a change here.
func mcpContactBody(contact models.Contact) (body ContactBody, before []byte, err error) {
	current, err := json.Marshal(toContact(contact))
	if err == nil {
		err = json.Unmarshal(current, &body.ContactInput)
	}
	// As JSON: a copy would share its slices with what a tool writes to.
	if err == nil {
		before, err = json.Marshal(body.ContactInput)
	}
	if err != nil {
		return body, nil, apperrors.ErrInternal("Could not read the contact").WithError(err)
	}
	return body, before, nil
}

// saveContact saves a contact that a tool changed and shows it. before is its body
// before the change: nothing changed, nothing saved, because a save would still tell
// the webhooks of an update.
func (s mcpSession) saveContact(id uint, body ContactBody, before []byte) (any, error) {
	if after, err := json.Marshal(body.ContactInput); err == nil && bytes.Equal(before, after) {
		return s.contact(id, 0)
	}
	if _, err := updateContact(s.ctx, &idContactBodyInput{ID: id, Body: body}); err != nil {
		return nil, err
	}
	return s.contact(id, 0)
}
