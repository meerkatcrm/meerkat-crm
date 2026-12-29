package controllers

import (
	"encoding/json"
	"meerkat/models"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newFullMCPTest(t *testing.T) *mcpTest {
	m := newMCPTest(t)
	require.NoError(t, m.db.AutoMigrate(&models.ReminderCompletion{}))
	m.path = "/mcp/full"
	return m
}

// tools lists the names of the server's tools.
func (m *mcpTest) tools() []string {
	w := m.post("tools/list", nil)
	require.Equal(m.t, http.StatusOK, w.Code, w.Body.String())
	var listed struct {
		Result struct{ Tools []struct{ Name string } }
	}
	require.NoError(m.t, json.Unmarshal(w.Body.Bytes(), &listed))
	names := []string{}
	for _, tool := range listed.Result.Tools {
		names = append(names, tool.Name)
	}
	return names
}

func TestMCPFullServerAddsToTheSlimOne(t *testing.T) {
	m := newMCPTest(t)
	slim := m.tools()
	assert.NotContains(t, slim, "update_note")

	m.path = "/mcp/full"
	full := m.tools()
	assert.Subset(t, full, slim, "the full server has every tool of the slim one")
	assert.Len(t, full, len(slim)+10)

	// The slim server neither runs the full one's tools nor shows the ids they take.
	m.path = "/mcp"
	anna := m.contact(models.Contact{Firstname: "Anna"})
	noteID := m.ok("add_note", map[string]any{"contact_id": anna.ID, "text": "Hamburg"})["note_id"]
	w := m.post("tools/call", map[string]any{"name": "update_note", "arguments": map[string]any{"note_id": noteID, "text": "x"}})
	assert.Contains(t, w.Body.String(), "unknown tool")
	assert.NotContains(t, m.ok("get_contact", map[string]any{"contact_id": anna.ID})["notes"].([]any)[0], "id")

	// The full one is behind the same switch.
	m.path = "/mcp/full"
	require.NoError(t, m.db.Model(&m.user).Update("mcp_enabled", false).Error)
	assert.Equal(t, http.StatusForbidden, m.post("tools/list", nil).Code)
}

func TestMCPFullChangesNotesActivitiesRemindersAndGifts(t *testing.T) {
	m := newFullMCPTest(t)
	anna := m.contact(models.Contact{Firstname: "Anna", Lastname: "Meyer"})
	peter := m.contact(models.Contact{Firstname: "Peter", Lastname: "Schulz"})
	get := func() map[string]any { return m.ok("get_contact", map[string]any{"contact_id": anna.ID}) }
	first := func(list any) map[string]any { return list.([]any)[0].(map[string]any) }

	noteID := m.ok("add_note", map[string]any{"contact_id": anna.ID, "text": "Moved to Hamburg", "date": "2026-03-01"})["note_id"]
	assert.Equal(t, noteID, first(get()["notes"])["id"], "the full server shows the ids its tools take")
	m.ok("update_note", map[string]any{"note_id": noteID, "text": "Moved to Bremen"})
	assert.Equal(t, map[string]any{"id": noteID, "date": "2026-03-01", "text": "Moved to Bremen"}, first(get()["notes"]), "the date stays")
	assert.Equal(t, noteID, first(m.ok("search", map[string]any{"query": "bremen"})["notes"])["id"])
	var note models.Note
	require.NoError(t, m.db.First(&note, noteID).Error)
	require.NotNil(t, note.ContactID, "the note stays with its contact")

	activityID := m.ok("log_activity", map[string]any{
		"title": "Dinner", "contact_ids": []uint{anna.ID, peter.ID}, "date": "2026-03-08", "location": "Luigi's", "description": "Pasta",
	})["activity_id"]
	m.ok("update_activity", map[string]any{"activity_id": activityID, "date": "2026-03-09", "location": ""})
	assert.Equal(t, map[string]any{"id": activityID, "date": "2026-03-09", "title": "Dinner", "text": "Pasta", "with": []any{"Peter Schulz"}},
		first(get()["activities"]), "the location is emptied, the rest and the contacts stay")
	m.ok("update_activity", map[string]any{"activity_id": activityID, "contact_ids": []uint{anna.ID}})
	assert.NotContains(t, first(get()["activities"]), "with")
	// An empty list is not the same as none: it takes everyone off the activity.
	m.ok("update_activity", map[string]any{"activity_id": activityID, "contact_ids": []uint{}})
	assert.Empty(t, get()["activities"])
	m.ok("update_activity", map[string]any{"activity_id": activityID, "contact_ids": []uint{anna.ID}})

	// An activity of several days is not cut to one by moving it past its last day.
	lastDay := time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC)
	require.NoError(t, m.db.Model(&models.Activity{}).Where("id = ?", activityID).Update("end_date", lastDay).Error)
	answer, failed := m.call("update_activity", map[string]any{"activity_id": activityID, "date": "2026-03-20"})
	assert.True(t, failed, answer)
	assert.Contains(t, answer, "2026-03-12")
	m.ok("update_activity", map[string]any{"activity_id": activityID, "date": "2026-03-10"})
	var trip models.Activity
	require.NoError(t, m.db.First(&trip, activityID).Error)
	require.NotNil(t, trip.EndDate, "moved within its days, it keeps the last one")
	assert.Equal(t, "2026-03-12", trip.EndDate.Format(time.DateOnly))

	once := m.ok("add_reminder", map[string]any{"contact_id": anna.ID, "message": "Call back", "date": "2026-03-12"})["reminder_id"]
	assert.Equal(t, "2026-03-20", m.ok("update_reminder", map[string]any{"reminder_id": once, "date": "2026-03-20"})["due"])
	assert.Equal(t, "Call back", first(get()["reminders"])["message"])
	yearly := m.ok("add_reminder", map[string]any{"contact_id": anna.ID, "message": "Tax", "date": "2026-03-01", "recurrence": "yearly"})["reminder_id"]
	assert.Equal(t, map[string]any{"removed": true}, m.ok("complete_reminder", map[string]any{"reminder_id": once}))
	assert.Contains(t, m.ok("complete_reminder", map[string]any{"reminder_id": yearly, "skip": true}), "next_due")
	assert.Len(t, get()["reminders"], 1)
	var completions int64
	require.NoError(t, m.db.Model(&models.ReminderCompletion{}).Count(&completions).Error)
	assert.EqualValues(t, 1, completions, "a skipped reminder leaves no entry")

	giftID := m.ok("add_gift", map[string]any{"title": "Cookbook", "contact_ids": []uint{anna.ID, peter.ID}, "url": "https://example.com/x"})["gift_id"]
	assert.Equal(t, "given", m.ok("update_gift", map[string]any{"gift_id": giftID, "status": "given", "date": "2026-03", "url": ""})["status"])
	assert.Equal(t, map[string]any{"id": giftID, "title": "Cookbook", "status": "given", "date": "2026-03", "with": []any{"Peter Schulz"}}, first(get()["gifts"]))

	for tool, arguments := range map[string]map[string]any{
		"update_note":       {"note_id": 999, "text": "x"},
		"update_activity":   {"activity_id": activityID, "title": ""},
		"update_reminder":   {"reminder_id": yearly, "recurrence": "daily"},
		"complete_reminder": {"reminder_id": once},
		"update_gift":       {"gift_id": giftID, "contact_ids": []uint{}},
	} {
		answer, failed := m.call(tool, arguments)
		assert.True(t, failed, "%s: %s", tool, answer)
	}
}

func TestMCPFullRelationshipsLifeEventsAndJobs(t *testing.T) {
	m := newFullMCPTest(t)
	anna := m.contact(models.Contact{Firstname: "Anna", Lastname: "Meyer"})
	peter := m.contact(models.Contact{Firstname: "Peter", Lastname: "Schulz"})
	get := func() map[string]any { return m.ok("get_contact", map[string]any{"contact_id": anna.ID, "history": 0}) }
	id := func(n any) string { return " (id " + jsonNumber(n) + ")" }

	child := m.ok("save_relationship", map[string]any{"contact_id": anna.ID, "type": "Child", "name": "Mia", "birthday": "2015-03-12"})["relationship_id"]
	partner := m.ok("save_relationship", map[string]any{"contact_id": anna.ID, "type": "Partner", "related_contact_id": peter.ID})["relationship_id"]
	assert.ElementsMatch(t, []any{"Child: Mia" + id(child), "Partner: Peter Schulz" + id(partner)}, get()["relationships"])
	m.ok("save_relationship", map[string]any{"contact_id": anna.ID, "relationship_id": child, "name": "Mia Meyer", "gender": "female"})
	var rel models.Relationship
	require.NoError(t, m.db.First(&rel, child).Error)
	assert.Equal(t, []string{"Mia Meyer", "Child", "2015-03-12", "female"}, []string{rel.Name, rel.Type, rel.Birthday, rel.Gender}, "what is not given stays")
	m.ok("save_relationship", map[string]any{"contact_id": anna.ID, "relationship_id": partner, "related_contact_id": 0})
	var unlinked models.Relationship
	require.NoError(t, m.db.First(&unlinked, partner).Error)
	assert.Nil(t, unlinked.RelatedContactID, "0 takes the link to the contact away")
	assert.Equal(t, "Peter Schulz", unlinked.Name, "and the person keeps their name")

	wedding := m.ok("save_life_event", map[string]any{"contact_id": anna.ID, "type": "Wedding", "date": "2020-06-20", "note": "In Lisbon"})["life_event_id"]
	m.ok("save_life_event", map[string]any{"contact_id": anna.ID, "life_event_id": wedding, "date": "2020-06-21", "note": ""})
	assert.Equal(t, []any{"Wedding: 2020-06-21" + id(wedding)}, get()["life_events"])
	var event models.LifeEvent
	require.NoError(t, m.db.First(&event, wedding).Error)
	assert.Empty(t, event.Note)

	job := m.ok("save_job", map[string]any{"contact_id": anna.ID, "organization": "ACME", "job_title": "Engineer", "start_date": "2020"})["job_id"]
	assert.Equal(t, []any{"Engineer, ACME: 2020" + id(job)}, get()["jobs"])
	assert.Equal(t, "ACME", get()["organization"], "the current job is the contact's employer")
	m.ok("save_job", map[string]any{"contact_id": anna.ID, "job_id": job, "end_date": "2025-12", "department": "R&D", "role": "Lead"})
	assert.Equal(t, []any{"Engineer, Lead, ACME, R&D: 2020 to 2025-12" + id(job)}, get()["jobs"])
	m.ok("save_job", map[string]any{"contact_id": anna.ID, "job_id": job, "start_date": ""})
	assert.Equal(t, []any{"Engineer, Lead, ACME, R&D: until 2025-12" + id(job)}, get()["jobs"])

	for name, call := range map[string]struct {
		tool      string
		arguments map[string]any
	}{
		"a relationship without a type":     {"save_relationship", map[string]any{"contact_id": anna.ID, "name": "Tom"}},
		"a relationship of another contact": {"save_relationship", map[string]any{"contact_id": peter.ID, "relationship_id": child, "name": "x"}},
		"a relationship of no known gender": {"save_relationship", map[string]any{"contact_id": anna.ID, "relationship_id": child, "gender": "x"}},
		"a relationship to a stranger":      {"save_relationship", map[string]any{"contact_id": anna.ID, "type": "Friend", "related_contact_id": 999}},
		"a life event on no day":            {"save_life_event", map[string]any{"contact_id": anna.ID, "type": "Wedding", "date": "2021-02-30"}},
		"a job with nothing in it":          {"save_job", map[string]any{"contact_id": anna.ID, "start_date": "2020"}},
		"a job that ends before it starts":  {"save_job", map[string]any{"contact_id": anna.ID, "job_id": job, "start_date": "2020", "end_date": "2019"}},
	} {
		answer, failed := m.call(call.tool, call.arguments)
		assert.True(t, failed, "%s: %s", name, answer)
	}
}

func jsonNumber(n any) string {
	text, _ := json.Marshal(n)
	return string(text)
}

// A field whose name in the contact's body is wrong here would stay as it is, and the
// tool would still answer.
func TestMCPFullClearFieldsEmptiesEveryFieldItNames(t *testing.T) {
	m := newFullMCPTest(t)
	anna := m.contact(models.Contact{
		Firstname: "Anna", Lastname: "Meyer", Nickname: "Anni", Birthday: "1990-03-15", HowWeMet: "School", Note: "Tea",
		FoodPreference: "Vegan", WorkInformation: "w", ContactInformation: "c",
		Circles: []string{"Family"}, Emails: []models.ContactEmail{{Value: "anna@example.com"}}, Phones: []models.ContactPhone{{Value: "+49 30 1234567"}},
		Addresses: []models.ContactAddress{{City: "Hamburg"}}, URLs: []models.ContactURL{{Value: "https://example.com"}},
		IMPPs:          []models.ContactIMPP{{Type: "signal", Value: "anna"}},
		SocialProfiles: []models.ContactSocialProfile{{Type: "github", Value: "https://github.com/anna"}},
	})
	before := m.ok("get_contact", map[string]any{"contact_id": anna.ID})
	assert.Equal(t, `Anna "Anni" Meyer`, before["name"])
	fields := []string{}
	for field := range mcpClearable {
		fields = append(fields, field)
		if field != "lastname" && field != "nickname" { // part of the name
			assert.Contains(t, before, field)
		}
	}
	assert.Equal(t, map[string]any{"id": float64(anna.ID), "name": "Anna"},
		m.ok("clear_fields", map[string]any{"contact_id": anna.ID, "fields": fields}))
}

func TestMCPFullArchivesAndEmptiesFields(t *testing.T) {
	m := newFullMCPTest(t)
	anna := m.contact(models.Contact{
		Firstname: "Anna", Lastname: "Meyer", Nickname: "Anni", Birthday: "1990-03-15", HowWeMet: "At school", Note: "Likes tea",
		Circles: []string{"Family"}, Emails: []models.ContactEmail{{Value: "anna@example.com"}}, Phones: []models.ContactPhone{{Value: "+49 30 1234567"}},
	})
	m.ok("add_reminder", map[string]any{"contact_id": anna.ID, "message": "Call back", "date": "2026-03-12"})

	shown := m.ok("clear_fields", map[string]any{"contact_id": anna.ID, "fields": []string{"nickname", "birthday", "about", "emails", "circles"}})
	for _, field := range []string{"birthday", "about", "emails", "circles"} {
		assert.NotContains(t, shown, field)
	}
	assert.Equal(t, "Anna Meyer", shown["name"])
	assert.Equal(t, "At school", shown["how_we_met"], "the other fields stay")
	assert.Equal(t, []any{"+49 30 1234567"}, shown["phones"])
	var saved models.Contact
	require.NoError(t, m.db.First(&saved, anna.ID).Error)
	assert.Empty(t, saved.Nickname)

	for name, fields := range map[string][]string{
		"the first name": {"firstname"}, "no field": {}, "an unknown field": {"lastname", "shoe_size"},
		"the employer, which is the current job's": {"organization"},
	} {
		answer, failed := m.call("clear_fields", map[string]any{"contact_id": anna.ID, "fields": fields})
		assert.True(t, failed, "%s: %s", name, answer)
	}
	require.NoError(t, m.db.First(&saved, anna.ID).Error)
	assert.Equal(t, "Meyer", saved.Lastname, "a refused call empties nothing")

	assert.Equal(t, true, m.ok("set_archived", map[string]any{"contact_id": anna.ID, "archived": true})["archived"])
	shown = m.ok("get_contact", map[string]any{"contact_id": anna.ID})
	assert.Equal(t, true, shown["archived"])
	assert.NotContains(t, shown, "reminders", "an archived contact has no reminders")
	m.ok("set_archived", map[string]any{"contact_id": anna.ID, "archived": false})
	assert.NotContains(t, m.ok("get_contact", map[string]any{"contact_id": anna.ID}), "archived")
	_, failed := m.call("set_archived", map[string]any{"contact_id": 999, "archived": true})
	assert.True(t, failed)
}
