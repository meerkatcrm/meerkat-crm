package controllers

import (
	"context"
	"encoding/json"
	apperrors "meerkat/errors"
	"meerkat/models"
	"meerkat/services"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The tools of the full MCP server that the slim one does not have: they change what
// is there. Each takes the id of what it changes, which the full server's get_contact
// and search show, and only the fields to change. None deletes a contact, a note, an
// activity or a gift; a reminder that is done and the reminders of an archived contact
// go, as they do in the web app.

const mcpFullInstructions = " A tool that changes an entry takes its id from get_contact or search. " +
	"It changes the fields given and keeps the others; a field given as an empty text is emptied."

func addFullMCPTools(server *mcp.Server, ctx context.Context, s mcpSession) {
	mcpTool(server, ctx, "update_note", false, s.updateNote, "Change a note's text or date.")
	mcpTool(server, ctx, "update_activity", false, s.updateActivity, "Change an activity.")
	mcpTool(server, ctx, "update_reminder", false, s.updateReminder, "Change a reminder's message, date or recurrence.")
	mcpToolThat(server, ctx, "complete_reminder", false, true, s.completeReminder,
		"Mark a reminder as done. One that recurs moves to its next date; one that happens once is removed.")
	mcpTool(server, ctx, "update_gift", false, s.updateGift, "Change a gift, such as an idea that was given.")
	mcpTool(server, ctx, "save_relationship", false, s.saveRelationship,
		"Add a relationship of a contact to a person, such as a child or partner, or with relationship_id change one.")
	mcpTool(server, ctx, "save_life_event", false, s.saveLifeEvent,
		"Add a dated event in a contact's life, such as a wedding or graduation, or with life_event_id change one.")
	mcpTool(server, ctx, "save_job", false, s.saveJob,
		"Add a job to a contact's employment history, or with job_id change one. An end_date ends it.")
	mcpToolThat(server, ctx, "set_archived", false, true, s.setArchived,
		"Archive a contact, which deletes its reminders, or bring it back.")
	mcpToolThat(server, ctx, "clear_fields", false, true, s.clearFields, "Empty fields of a contact. What was in them is gone. The employer and job title go by ending the job with save_job.")
}

// set lays a field that was given over the one that is there.
func set[T any](field *T, given *T) {
	if given != nil {
		*field = *given
	}
}

// setDay is set for a day given as YYYY-MM-DD.
func setDay(field *time.Time, name string, given *string) error {
	if given == nil {
		return nil
	}
	day, err := time.Parse(time.DateOnly, *given)
	if err != nil {
		return apperrors.ErrInvalidInput(name, name+" must be a date as YYYY-MM-DD")
	}
	*field = day
	return nil
}

func trimmed(text *string) *string {
	if text == nil {
		return nil
	}
	short := strings.TrimSpace(*text)
	return &short
}

// jobs lists a contact's employment history, current and latest first.
func (s mcpSession) jobs(r request, contactID uint) ([]string, error) {
	var entries []models.EmploymentHistory
	if err := r.db.Where("user_id = ? AND contact_id = ?", r.userID, contactID).Find(&entries).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve employment history").WithError(err)
	}
	services.SortEmploymentHistory(entries)
	var jobs []string
	for _, e := range entries {
		var parts []string
		for _, part := range []string{e.JobTitle, e.Role, e.Organization, e.Department} {
			if part != "" {
				parts = append(parts, part)
			}
		}
		line := strings.Join(parts, ", ")
		switch {
		case e.StartDate != "" && e.EndDate != "":
			line += ": " + e.StartDate + " to " + e.EndDate
		case e.StartDate != "":
			line += ": " + e.StartDate
		case e.EndDate != "":
			line += ": until " + e.EndDate
		}
		jobs = append(jobs, s.withID(line, e.ID))
	}
	return jobs, nil
}

type mcpUpdateNoteInput struct {
	NoteID uint    `json:"note_id"`
	Text   *string `json:"text,omitempty"`
	Date   *string `json:"date,omitempty"`
}

func (s mcpSession) updateNote(in mcpUpdateNoteInput) (any, error) {
	note, err := getNote(s.ctx, &idInput{ID: in.NoteID})
	if err != nil {
		return nil, err
	}
	body := NoteBody{Content: note.Body.Content, Date: note.Body.Date, ContactID: note.Body.ContactID}
	set(&body.Content, in.Text)
	if err := setDay(&body.Date, "date", in.Date); err != nil {
		return nil, err
	}
	if err := mcpValidate(&body); err != nil {
		return nil, err
	}
	if _, err := updateNote(s.ctx, &idNoteBodyInput{ID: in.NoteID, Body: body}); err != nil {
		return nil, err
	}
	return map[string]any{"note_id": in.NoteID}, nil
}

type mcpUpdateActivityInput struct {
	ActivityID  uint    `json:"activity_id"`
	Title       *string `json:"title,omitempty"`
	Date        *string `json:"date,omitempty"`
	Description *string `json:"description,omitempty"`
	Location    *string `json:"location,omitempty"`
	ContactIDs  []uint  `json:"contact_ids,omitempty" jsonschema:"Who took part; replaces them"`
}

func (s mcpSession) updateActivity(in mcpUpdateActivityInput) (any, error) {
	activity, err := getActivity(s.ctx, &idInput{ID: in.ActivityID})
	if err != nil {
		return nil, err
	}
	a := activity.Body
	body := ActivityBody{Title: a.Title, Description: a.Description, Location: a.Location, Date: a.Date, EndDate: a.EndDate}
	set(&body.Title, in.Title)
	set(&body.Description, in.Description)
	set(&body.Location, in.Location)
	if err := setDay(&body.Date, "date", in.Date); err != nil {
		return nil, err
	}
	// An activity of several days keeps its last day, which no tool here changes. Moved
	// past it, it would lose it without a word, so that is refused.
	if body.EndDate != nil && body.EndDate.Before(body.Date) {
		return nil, apperrors.ErrInvalidInput("date", "The activity lasts until "+body.EndDate.Format(time.DateOnly)+
			", which is before this date. Its last day is changed in the web app.")
	}
	// Left out, the contacts stay; an empty list takes them all off (ActivityBody).
	body.ContactIDs = in.ContactIDs
	if err := mcpValidate(&body); err != nil {
		return nil, err
	}
	if _, err := updateActivity(s.ctx, &idActivityBodyInput{ID: in.ActivityID, Body: body}); err != nil {
		return nil, err
	}
	return map[string]any{"activity_id": in.ActivityID}, nil
}

type mcpUpdateReminderInput struct {
	ReminderID uint    `json:"reminder_id"`
	Message    *string `json:"message,omitempty"`
	Date       *string `json:"date,omitempty" jsonschema:"The day the reminder is due"`
	Recurrence *string `json:"recurrence,omitempty" jsonschema:"once, weekly, monthly, quarterly, six-months or yearly"`
}

func (s mcpSession) updateReminder(in mcpUpdateReminderInput) (any, error) {
	reminder, err := getReminder(s.ctx, &idInput{ID: in.ReminderID})
	if err != nil {
		return nil, err
	}
	// What the body leaves out stays: whether it is mailed, how it reoccurs, its contact.
	body := ReminderBody{Message: reminder.Body.Message, RemindAt: reminder.Body.RemindAt, Recurrence: reminder.Body.Recurrence}
	set(&body.Message, in.Message)
	set(&body.Recurrence, in.Recurrence)
	if err := setDay(&body.RemindAt, "date", in.Date); err != nil {
		return nil, err
	}
	if err := mcpValidate(&body); err != nil {
		return nil, err
	}
	saved, err := updateReminder(s.ctx, &idReminderBodyInput{ID: in.ReminderID, Body: body})
	if err != nil {
		return nil, err
	}
	return map[string]any{"reminder_id": in.ReminderID, "due": saved.Body.Reminder.RemindAt.Format(time.DateOnly)}, nil
}

type mcpCompleteReminderInput struct {
	ReminderID uint `json:"reminder_id"`
	Skip       bool `json:"skip,omitempty" jsonschema:"It was not done: move on without an entry on the contact's timeline"`
}

func (s mcpSession) completeReminder(in mcpCompleteReminderInput) (any, error) {
	done, err := completeReminder(s.ctx, &completeReminderInput{ID: in.ReminderID, Skip: in.Skip})
	if err != nil {
		return nil, err
	}
	if next := done.Body.Reminder; next != nil {
		return map[string]any{"next_due": next.RemindAt.Format(time.DateOnly)}, nil
	}
	return map[string]any{"removed": true}, nil
}

type mcpUpdateGiftInput struct {
	GiftID      uint    `json:"gift_id"`
	Title       *string `json:"title,omitempty"`
	Status      *string `json:"status,omitempty" jsonschema:"idea, given or received"`
	Date        *string `json:"date,omitempty" jsonschema:"YYYY, YYYY-MM or YYYY-MM-DD"`
	Description *string `json:"description,omitempty"`
	URL         *string `json:"url,omitempty"`
	ContactIDs  []uint  `json:"contact_ids,omitempty" jsonschema:"Who it is for or from; replaces them"`
}

func (s mcpSession) updateGift(in mcpUpdateGiftInput) (any, error) {
	gift, err := getGift(s.ctx, &idInput{ID: in.GiftID})
	if err != nil {
		return nil, err
	}
	g := gift.Body
	body := GiftBody{
		Title: g.Title, Description: g.Description, URL: g.URL, Status: g.Status, Date: g.Date,
		ContactIDs: mapSlice(g.Contacts, func(c ActivityContact) uint { return c.ID }),
	}
	set(&body.Title, trimmed(in.Title))
	set(&body.Status, in.Status)
	set(&body.Date, in.Date)
	set(&body.Description, in.Description)
	set(&body.URL, trimmed(in.URL))
	// Left out, the contacts stay; an empty list is refused, because a gift needs one.
	if in.ContactIDs != nil {
		body.ContactIDs = in.ContactIDs
	}
	if err := mcpValidate(&body); err != nil {
		return nil, err
	}
	saved, err := updateGift(s.ctx, &idGiftBodyInput{ID: in.GiftID, Body: body})
	if err != nil {
		return nil, err
	}
	return map[string]any{"gift_id": saved.Body.ID, "status": saved.Body.Status}, nil
}

type mcpSaveRelationshipInput struct {
	ContactID        uint    `json:"contact_id" jsonschema:"The contact whose relationship it is"`
	RelationshipID   uint    `json:"relationship_id,omitempty"`
	Type             *string `json:"type,omitempty" jsonschema:"What the person is to the contact, such as Child, Mother or Partner"`
	Name             *string `json:"name,omitempty" jsonschema:"The person's name; not needed with related_contact_id"`
	RelatedContactID *uint   `json:"related_contact_id,omitempty" jsonschema:"The person, if they are a contact; 0 takes the link to a contact away"`
	Gender           *string `json:"gender,omitempty" jsonschema:"The person's: male, female, other or prefer_not_to_say"`
	Birthday         *string `json:"birthday,omitempty" jsonschema:"The person's: YYYY-MM-DD, or --MM-DD"`
	StartDate        *string `json:"start_date,omitempty" jsonschema:"YYYY, YYYY-MM or YYYY-MM-DD"`
	EndDate          *string `json:"end_date,omitempty"`
}

func (s mcpSession) saveRelationship(in mcpSaveRelationshipInput) (any, error) {
	r, err := requestOf(s.ctx)
	if err != nil {
		return nil, err
	}
	var body RelationshipBody
	if in.RelationshipID != 0 {
		rel, appErr := loadOwned[models.Relationship](r.db.Where("contact_id = ?", in.ContactID), r.userID, in.RelationshipID, "Relationship")
		if appErr != nil {
			return nil, appErr
		}
		body.RelationshipInput = models.RelationshipInput{
			Name: rel.Name, Type: rel.Type, Gender: rel.Gender, Birthday: rel.Birthday,
			StartDate: rel.StartDate, EndDate: rel.EndDate, RelatedContactID: rel.RelatedContactID,
		}
	}
	set(&body.Type, trimmed(in.Type))
	set(&body.Name, trimmed(in.Name))
	set(&body.Gender, in.Gender)
	set(&body.Birthday, in.Birthday)
	set(&body.StartDate, in.StartDate)
	set(&body.EndDate, in.EndDate)
	if in.RelatedContactID != nil && *in.RelatedContactID == 0 {
		body.RelatedContactID = nil // the person keeps the name they have
	} else if in.RelatedContactID != nil {
		related, appErr := loadOwned[models.Contact](r.db, r.userID, *in.RelatedContactID, "Related contact")
		if appErr != nil {
			return nil, appErr
		}
		body.RelatedContactID = in.RelatedContactID
		if in.Name == nil {
			body.Name = contactName(related) // a relationship to a contact goes by the contact's name
		}
	}
	if err := mcpValidate(&body.RelationshipInput); err != nil {
		return nil, err
	}
	if in.RelationshipID != 0 {
		if _, err := updateRelationship(s.ctx, &relationshipIDBodyInput{ID: in.ContactID, RID: in.RelationshipID, Body: body}); err != nil {
			return nil, err
		}
		return map[string]any{"relationship_id": in.RelationshipID}, nil
	}
	saved, err := createRelationship(s.ctx, &relationshipInput{ID: in.ContactID, Body: body})
	if err != nil {
		return nil, err
	}
	return map[string]any{"relationship_id": saved.Body.Relationship.ID}, nil
}

type mcpSaveLifeEventInput struct {
	ContactID   uint    `json:"contact_id"`
	LifeEventID uint    `json:"life_event_id,omitempty"`
	Type        *string `json:"type,omitempty" jsonschema:"What happened: Anniversary, Wedding, Graduation, or any other text"`
	Date        *string `json:"date,omitempty" jsonschema:"YYYY-MM-DD, or --MM-DD when the year is unknown"`
	Note        *string `json:"note,omitempty"`
}

func (s mcpSession) saveLifeEvent(in mcpSaveLifeEventInput) (any, error) {
	r, err := requestOf(s.ctx)
	if err != nil {
		return nil, err
	}
	var body LifeEventBody
	if in.LifeEventID != 0 {
		event, appErr := loadOwnedLifeEvent(r, in.ContactID, in.LifeEventID)
		if appErr != nil {
			return nil, appErr
		}
		body.LifeEventInput = models.LifeEventInput{Type: event.Type, Date: event.Date, Note: event.Note}
	}
	set(&body.Type, trimmed(in.Type))
	set(&body.Date, in.Date)
	set(&body.Note, in.Note)
	if err := mcpValidate(&body.LifeEventInput); err != nil {
		return nil, err
	}
	if in.LifeEventID != 0 {
		if _, err := updateLifeEvent(s.ctx, &lifeEventIDBodyInput{ID: in.ContactID, EID: in.LifeEventID, Body: body}); err != nil {
			return nil, err
		}
		return map[string]any{"life_event_id": in.LifeEventID}, nil
	}
	saved, err := createLifeEvent(s.ctx, &lifeEventInput{ID: in.ContactID, Body: body})
	if err != nil {
		return nil, err
	}
	return map[string]any{"life_event_id": saved.Body.LifeEvent.ID}, nil
}

type mcpSaveJobInput struct {
	ContactID    uint    `json:"contact_id"`
	JobID        uint    `json:"job_id,omitempty"`
	Organization *string `json:"organization,omitempty" jsonschema:"The employer"`
	JobTitle     *string `json:"job_title,omitempty"`
	Department   *string `json:"department,omitempty"`
	Role         *string `json:"role,omitempty"`
	StartDate    *string `json:"start_date,omitempty" jsonschema:"YYYY, YYYY-MM or YYYY-MM-DD"`
	EndDate      *string `json:"end_date,omitempty" jsonschema:"Not in the future; without one the job is current"`
	Notes        *string `json:"notes,omitempty"`
}

func (s mcpSession) saveJob(in mcpSaveJobInput) (any, error) {
	r, err := requestOf(s.ctx)
	if err != nil {
		return nil, err
	}
	var body EmploymentHistoryBody
	if in.JobID != 0 {
		entry, appErr := loadOwnedEntry(r, in.ContactID, in.JobID)
		if appErr != nil {
			return nil, appErr
		}
		body.EmploymentHistoryInput = models.EmploymentHistoryInput{
			Organization: entry.Organization, Department: entry.Department, JobTitle: entry.JobTitle, Role: entry.Role,
			StartDate: entry.StartDate, EndDate: entry.EndDate, Notes: entry.Notes,
		}
	}
	set(&body.Organization, trimmed(in.Organization))
	set(&body.JobTitle, trimmed(in.JobTitle))
	set(&body.Department, trimmed(in.Department))
	set(&body.Role, trimmed(in.Role))
	set(&body.StartDate, in.StartDate)
	set(&body.EndDate, in.EndDate)
	set(&body.Notes, in.Notes)
	if err := mcpValidate(&body.EmploymentHistoryInput); err != nil {
		return nil, err
	}
	if in.JobID != 0 {
		if _, err := updateEmploymentHistory(s.ctx, &employmentHistoryIDBodyInput{ID: in.ContactID, EID: in.JobID, Body: body}); err != nil {
			return nil, err
		}
		return map[string]any{"job_id": in.JobID}, nil
	}
	saved, err := createEmploymentHistory(s.ctx, &employmentHistoryInput{ID: in.ContactID, Body: body})
	if err != nil {
		return nil, err
	}
	return map[string]any{"job_id": saved.Body.EmploymentHistory.ID}, nil
}

type mcpSetArchivedInput struct {
	ContactID uint `json:"contact_id"`
	Archived  bool `json:"archived" jsonschema:"true archives the contact, false brings it back"`
}

func (s mcpSession) setArchived(in mcpSetArchivedInput) (any, error) {
	change := unarchiveContact
	if in.Archived {
		change = archiveContact
	}
	if _, err := change(s.ctx, &idInput{ID: in.ContactID}); err != nil {
		return nil, err
	}
	return map[string]any{"contact_id": in.ContactID, "archived": in.Archived}, nil
}

// mcpClearable are the contact fields clear_fields empties, by the name get_contact
// shows them under, with their name in models.ContactInput. The first name is not
// among them: a contact needs one. Nor are the employer and the job title: they are
// those of the contact's current job, and a save puts them back. save_job ends the job.
var mcpClearable = map[string][]string{
	"lastname": {"lastname"}, "nickname": {"nickname"}, "birthday": {"birthday"},
	"how_we_met": {"how_we_met"}, "food_preference": {"food_preference"},
	"work_information": {"work_information"}, "contact_information": {"contact_information"},
	"about": {"note"}, "circles": {"circles"},
	// The single address of old and the list are one field to the user.
	"emails": {"emails", "email"}, "phones": {"phones", "phone"}, "addresses": {"addresses", "address"},
	"websites": {"urls"}, "messengers": {"impps"}, "social_profiles": {"social_profiles"},
}

type mcpClearFieldsInput struct {
	ContactID uint     `json:"contact_id"`
	Fields    []string `json:"fields" jsonschema:"Of lastname, nickname, birthday, how_we_met, food_preference, work_information, contact_information, about, circles, emails, phones, addresses, websites, messengers, social_profiles"`
}

func (s mcpSession) clearFields(in mcpClearFieldsInput) (any, error) {
	r, err := requestOf(s.ctx)
	if err != nil {
		return nil, err
	}
	if len(in.Fields) == 0 {
		return nil, apperrors.ErrInvalidInput("fields", "fields names at least one field")
	}
	contact, appErr := loadOwned[models.Contact](r.db.Omit("photo", "photo_thumbnail", "vcard_extra"), r.userID, in.ContactID, "Contact")
	if appErr != nil {
		return nil, appErr
	}
	body, before, err := mcpContactBody(contact)
	if err != nil {
		return nil, err
	}
	// Every field of the input is left out of its JSON when empty, so a field taken
	// out of the JSON is an empty one.
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(before, &fields); err != nil {
		return nil, apperrors.ErrInternal("Could not read the contact").WithError(err)
	}
	for _, field := range in.Fields {
		columns, ok := mcpClearable[field]
		if !ok {
			known := make([]string, 0, len(mcpClearable))
			for name := range mcpClearable {
				known = append(known, name)
			}
			slices.Sort(known)
			return nil, apperrors.ErrInvalidInput("fields", field+" cannot be emptied. The fields that can: "+strings.Join(known, ", "))
		}
		for _, column := range columns {
			delete(fields, column)
		}
	}
	left, err := json.Marshal(fields)
	if err == nil {
		body.ContactInput = models.ContactInput{}
		err = json.Unmarshal(left, &body.ContactInput)
	}
	if err != nil {
		return nil, apperrors.ErrInternal("Could not change the contact").WithError(err)
	}
	if err := mcpValidate(&body.ContactInput); err != nil {
		return nil, err
	}
	return s.saveContact(in.ContactID, body, before)
}
