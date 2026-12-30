package controllers

import (
	"encoding/json"
	"meerkat/clock"
	"meerkat/models"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// mcpTest is the MCP endpoint as an API token of the seeded user reaches it, on
// 10 March 2026, with MCP turned on.
type mcpTest struct {
	t        *testing.T
	db       *gorm.DB
	router   *gin.Engine
	user     models.User
	apiToken bool
	path     string // /mcp, or /mcp/full for the full server
}

func newMCPTest(t *testing.T) *mcpTest {
	db, router := setupRouter()
	m := &mcpTest{t: t, db: db, router: router, apiToken: true, path: "/mcp"}
	require.NoError(t, db.First(&m.user).Error)
	require.NoError(t, db.Model(&m.user).Update("mcp_enabled", true).Error)
	router.Use(func(c *gin.Context) {
		c.Set("isAPIToken", m.apiToken)
		c.Set(clock.ContextKey, time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC))
	})
	router.Any("/mcp", MCPHandler(false))
	router.Any("/mcp/full", MCPHandler(true))
	return m
}

func (m *mcpTest) post(method string, params any) *httptest.ResponseRecorder {
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	require.NoError(m.t, err)
	req := httptest.NewRequest(http.MethodPost, m.path, strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	w := httptest.NewRecorder()
	m.router.ServeHTTP(w, req)
	return w
}

// call runs a tool and returns its answer, which is JSON unless failed.
func (m *mcpTest) call(tool string, arguments map[string]any) (answer string, failed bool) {
	w := m.post("tools/call", map[string]any{"name": tool, "arguments": arguments})
	require.Equal(m.t, http.StatusOK, w.Code, w.Body.String())
	var response struct {
		Result struct {
			Content []struct{ Text string }
			IsError bool
		}
	}
	require.NoError(m.t, json.Unmarshal(w.Body.Bytes(), &response), w.Body.String())
	require.Len(m.t, response.Result.Content, 1, w.Body.String())
	return response.Result.Content[0].Text, response.Result.IsError
}

// ok runs a tool that has to succeed and decodes its answer.
func (m *mcpTest) ok(tool string, arguments map[string]any) map[string]any {
	answer, failed := m.call(tool, arguments)
	require.False(m.t, failed, answer)
	var decoded map[string]any
	require.NoError(m.t, json.Unmarshal([]byte(answer), &decoded), answer)
	return decoded
}

func (m *mcpTest) contact(c models.Contact) models.Contact {
	c.UserID = m.user.ID
	require.NoError(m.t, m.db.Create(&c).Error)
	return c
}

func TestMCPIsOffUntilTheUserTurnsItOn(t *testing.T) {
	m := newMCPTest(t)
	require.NoError(t, m.db.Model(&m.user).Update("mcp_enabled", false).Error)

	var fresh models.User
	require.NoError(t, m.db.Create(&models.User{Username: "new", Email: "new@example.com", Password: "x"}).Error)
	require.NoError(t, m.db.Where("username = ?", "new").First(&fresh).Error)
	assert.False(t, fresh.MCPEnabled, "off by default")

	w := m.post("tools/list", nil)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), "switched off")

	// Turned on the way the web app does it, which an API token cannot do for itself.
	mountContacts(m.router)
	assert.Equal(t, http.StatusForbidden, doJSON(t, m.router, http.MethodPatch, "/users/mcp", map[string]any{"mcp_enabled": true}).Code)
	m.apiToken = false
	assert.Equal(t, http.StatusBadRequest, doJSON(t, m.router, http.MethodPatch, "/users/mcp", map[string]any{}).Code)
	require.Equal(t, http.StatusOK, doJSON(t, m.router, http.MethodPatch, "/users/mcp", map[string]any{"mcp_enabled": true}).Code)
	assert.Contains(t, doRequest(m.router, http.MethodGet, "/users/me", nil, "").Body.String(), `"mcp_enabled":true`)
	m.apiToken = true
	w = m.post("tools/list", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var listed struct {
		Result struct{ Tools []struct{ Name string } }
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &listed))
	assert.Len(t, listed.Result.Tools, 10)
	// What a client sends with every conversation stays small.
	assert.Less(t, w.Body.Len(), 6700, "the tool list has grown: %d bytes", w.Body.Len())

	// The web app's session is refused even with MCP on.
	m.apiToken = false
	assert.Equal(t, http.StatusForbidden, m.post("tools/list", nil).Code)
}

func TestMCPFindContactsByAMisheardName(t *testing.T) {
	m := newMCPTest(t)
	meyer := m.contact(models.Contact{Firstname: "Anna", Lastname: "Meyer", Organization: "Acme"})
	m.contact(models.Contact{Firstname: "Anna", Lastname: "Müller"})
	m.contact(models.Contact{Firstname: "Peter", Lastname: "Schulz"})
	other := models.User{Username: "other", Email: "other@example.com", Password: "x"}
	require.NoError(t, m.db.Create(&other).Error)
	require.NoError(t, m.db.Create(&models.Contact{UserID: other.ID, Firstname: "Anna", Lastname: "Maier"}).Error)

	found := m.ok("find_contacts", map[string]any{"name": "Anna Maier"})["contacts"].([]any)
	require.Len(t, found, 2, "the two Annas of this user, not Peter and not the other user's")
	best := found[0].(map[string]any)
	assert.EqualValues(t, meyer.ID, best["id"])
	assert.Equal(t, "Anna Meyer", best["name"])
	assert.Equal(t, "Acme", best["organization"])
	assert.GreaterOrEqual(t, best["match"], 0.9)
	assert.Equal(t, 0.5, found[1].(map[string]any)["match"])

	assert.Empty(t, m.ok("find_contacts", map[string]any{"name": "Zebedee"})["contacts"])
	assert.Empty(t, m.ok("find_contacts", map[string]any{"name": "Acme"})["contacts"], "a person is not found by their employer")

	// A contact without a name goes by its organization.
	bakery := m.contact(models.Contact{Organization: "Bakery Schmidt"})
	assert.EqualValues(t, bakery.ID, m.ok("find_contacts", map[string]any{"name": "Bakery Schmitt"})["contacts"].([]any)[0].(map[string]any)["id"])

	// A candidate who has died is marked, so that no reminder is set for them unnoticed.
	m.contact(models.Contact{Firstname: "Otto", Lastname: "Brandt", IsDeceased: true})
	assert.Equal(t, true, m.ok("find_contacts", map[string]any{"name": "Otto Brandt"})["contacts"].([]any)[0].(map[string]any)["deceased"])
}

func TestMCPCreateContactAsksBeforeAddingADuplicate(t *testing.T) {
	m := newMCPTest(t)
	m.contact(models.Contact{Firstname: "Katrin", Lastname: "Schmidt"})

	fields := map[string]any{"firstname": "Catherine", "lastname": "Schmitt", "add_email": "c@example.com", "circles": []string{"Work"}}
	answer := m.ok("create_contact", fields)
	assert.Equal(t, false, answer["created"])
	assert.Len(t, answer["similar"], 1)
	var count int64
	m.db.Model(&models.Contact{}).Count(&count)
	assert.EqualValues(t, 1, count)

	fields["allow_duplicate"] = true
	created := m.ok("create_contact", fields)
	assert.Equal(t, "Catherine Schmitt", created["name"])
	assert.Equal(t, []any{"c@example.com"}, created["emails"])
	assert.Equal(t, []any{"Work"}, created["circles"])

	answer2, failed := m.call("create_contact", map[string]any{"firstname": "Bob", "add_email": "not an address"})
	assert.True(t, failed, answer2)
}

// update_contact replaces the contact through the same handler as the web app, so what
// it does not name has to survive.
func TestMCPUpdateContactKeepsTheOtherFields(t *testing.T) {
	m := newMCPTest(t)
	before := m.contact(models.Contact{
		Firstname: "Anna", Lastname: "Meyer", Nickname: "Anni", Gender: "female", Pronouns: "she/her", Birthday: "1990-05-17",
		Emails: []models.ContactEmail{{Type: "work", Value: "anna@example.com"}}, Phones: []models.ContactPhone{{Value: "+4930123456"}},
		Addresses: []models.ContactAddress{{Street: "Hauptstr. 1", City: "Berlin"}}, URLs: []models.ContactURL{{Value: "https://example.com"}},
		IMPPs: []models.ContactIMPP{{Type: "signal", Value: "anna"}}, Circles: []string{"Family"},
		SocialProfiles: []models.ContactSocialProfile{{Type: "github", Value: "https://github.com/anna"}},
		HowWeMet:       "At school", FoodPreference: "Vegetarian", WorkInformation: "Remote", ContactInformation: "Evenings", Note: "Likes tea",
		CustomFields: map[string]string{"Shoe size": "38"}, Prefix: "Dr.", MiddleName: "Maria", Suffix: "PhD",
		Organization: "Acme", Department: "R&D", JobTitle: "Engineer", Role: "Lead",
		Archived: true, IsDeceased: true, DeceasedDate: "2024-02-03",
	})

	updated := m.ok("update_contact", map[string]any{"contact_id": before.ID, "food_preference": "Vegan", "add_phone": "+49170111222"})
	assert.Equal(t, "Vegan", updated["food_preference"])
	assert.Equal(t, []any{"+4930123456", "+49170111222"}, updated["phones"])
	assert.Equal(t, []any{"Hauptstr. 1, Berlin"}, updated["addresses"])
	assert.Equal(t, []any{"https://example.com"}, updated["websites"])

	var after models.Contact
	require.NoError(t, m.db.First(&after, before.ID).Error)
	// Everything but the two changes and what a save always touches is as it was.
	before.FoodPreference, before.Phones = after.FoodPreference, after.Phones
	before.UpdatedAt, before.ETag = after.UpdatedAt, after.ETag
	before.CreatedAt = after.CreatedAt // read back in another location
	assert.Equal(t, before, after)

	// Circles are replaced, also by a list as long as the old one.
	assert.Equal(t, []any{"Work"}, m.ok("update_contact", map[string]any{"contact_id": before.ID, "circles": []string{"Work"}})["circles"])
	require.NoError(t, m.db.First(&after, before.ID).Error)
	assert.Equal(t, []string{"Work"}, after.Circles)

	// A call that names no field saves nothing.
	m.ok("update_contact", map[string]any{"contact_id": before.ID})
	m.ok("update_contact", map[string]any{"contact_id": before.ID, "circles": []string{}})
	m.ok("update_contact", map[string]any{"contact_id": before.ID, "add_phone": "+49170111222", "food_preference": "Vegan"})
	var untouched models.Contact
	require.NoError(t, m.db.First(&untouched, before.ID).Error)
	assert.Equal(t, after.ETag, untouched.ETag)

	_, failed := m.call("update_contact", map[string]any{"contact_id": before.ID, "birthday": "17 May"})
	assert.True(t, failed)
}

func TestMCPNotesActivitiesAndReminders(t *testing.T) {
	m := newMCPTest(t)
	anna := m.contact(models.Contact{Firstname: "Anna", Lastname: "Meyer", Birthday: "1990-03-15"})
	peter := m.contact(models.Contact{Firstname: "Peter", Lastname: "Schulz", Birthday: "--06-01"})

	assert.NotZero(t, m.ok("add_note", map[string]any{"contact_id": anna.ID, "text": "Moved to Hamburg"})["note_id"])
	assert.NotZero(t, m.ok("log_activity", map[string]any{
		"title": "Dinner", "contact_ids": []uint{anna.ID, peter.ID}, "date": "2026-03-08", "location": "Luigi's",
	})["activity_id"])
	assert.Equal(t, "2026-03-12", m.ok("add_reminder", map[string]any{"contact_id": anna.ID, "message": "Call back", "date": "2026-03-12"})["due"])
	m.ok("add_reminder", map[string]any{"contact_id": peter.ID, "message": "Overdue", "date": "2026-02-01", "recurrence": "yearly"})
	m.ok("add_reminder", map[string]any{"contact_id": peter.ID, "message": "Far off", "date": "2026-09-01"})

	shown := m.ok("get_contact", map[string]any{"contact_id": anna.ID})
	assert.Equal(t, []any{map[string]any{"date": "2026-03-10", "text": "Moved to Hamburg"}}, shown["notes"], "a note without a date is of today")
	assert.Equal(t, []any{map[string]any{"date": "2026-03-08", "title": "Dinner", "text": "Luigi's", "with": []any{"Peter Schulz"}}}, shown["activities"])
	assert.Len(t, shown["reminders"], 1)
	assert.NotContains(t, shown, "emails", "empty fields are left out")

	upcoming := m.ok("upcoming", nil)
	assert.Equal(t, "2026-03-10", upcoming["today"])
	reminders := upcoming["reminders"].([]any)
	require.Len(t, reminders, 2, "the overdue one and the one in two days, not the one in September")
	assert.Equal(t, map[string]any{
		"id": reminders[0].(map[string]any)["id"], "due": "2026-02-01", "message": "Overdue", "recurrence": "yearly",
		"contact_id": float64(peter.ID), "contact": "Peter Schulz",
	}, reminders[0])
	assert.Equal(t, "Call back", reminders[1].(map[string]any)["message"])
	birthdays := upcoming["birthdays"].([]any)
	require.Len(t, birthdays, 1)
	assert.Equal(t, map[string]any{"name": "Anna Meyer", "birthday": "1990-03-15", "in_days": float64(5), "contact_id": float64(anna.ID)}, birthdays[0])

	// A relative without a contact of their own is not given the contact's id as theirs.
	require.NoError(t, m.db.Create(&models.Relationship{UserID: m.user.ID, ContactID: peter.ID, Name: "Mia", Type: "Child", Birthday: "2015-03-12"}).Error)
	assert.Equal(t, map[string]any{"name": "Mia", "birthday": "2015-03-12", "in_days": float64(2), "of": "Child of Peter Schulz", "of_contact_id": float64(peter.ID)},
		m.ok("upcoming", nil)["birthdays"].([]any)[0])

	// Long texts of the contact itself are cut like those of notes.
	require.NoError(t, m.db.Model(&anna).Updates(map[string]any{"note": strings.Repeat("x", 2000)}).Error)
	assert.Len(t, []rune(m.ok("get_contact", map[string]any{"contact_id": anna.ID})["about"].(string)), mcpTextLength+1)

	found := m.ok("search", map[string]any{"query": "hamburg"})
	assert.Len(t, found["notes"], 1)
	assert.Equal(t, "Anna Meyer", found["notes"].([]any)[0].(map[string]any)["contact"])
	assert.Empty(t, found["activities"])
	assert.NotContains(t, found, "more_results")
	for range 11 {
		m.ok("add_note", map[string]any{"contact_id": anna.ID, "text": "Hamburg again"})
	}
	found = m.ok("search", map[string]any{"query": "hamburg"})
	assert.Len(t, found["notes"], 10)
	assert.Equal(t, true, found["more_results"])

	// Wrong input and other people's contacts are refused, with a message for the assistant.
	for tool, arguments := range map[string]map[string]any{
		"add_note":     {"contact_id": anna.ID, "text": "x", "date": "yesterday"},
		"add_reminder": {"contact_id": anna.ID, "message": "x", "date": "2026-03-12", "recurrence": "daily"},
		"get_contact":  {"contact_id": 999},
		"log_activity": {"title": "x", "contact_ids": []uint{999}},
	} {
		answer, failed := m.call(tool, arguments)
		assert.True(t, failed, "%s: %s", tool, answer)
	}
}

func TestMCPGifts(t *testing.T) {
	m := newMCPTest(t)
	anna := m.contact(models.Contact{Firstname: "Anna", Lastname: "Meyer"})
	peter := m.contact(models.Contact{Firstname: "Peter", Lastname: "Schulz"})

	idea := m.ok("add_gift", map[string]any{"title": "  Espresso machine ", "contact_ids": []uint{anna.ID}})
	assert.Equal(t, "idea", idea["status"], "a gift without a status is an idea")
	m.ok("add_gift", map[string]any{
		"title": "Cookbook", "contact_ids": []uint{anna.ID, peter.ID}, "status": "given", "date": "2025-12",
		"description": "For the new flat", "url": "https://example.com/cookbook",
	})

	assert.Equal(t, []any{
		map[string]any{"title": "Cookbook", "status": "given", "date": "2025-12",
			"text": "For the new flat", "url": "https://example.com/cookbook", "with": []any{"Peter Schulz"}},
		map[string]any{"title": "Espresso machine", "status": "idea"},
	}, m.ok("get_contact", map[string]any{"contact_id": anna.ID})["gifts"], "latest first, and without ids: no tool here takes one")
	assert.Len(t, m.ok("get_contact", map[string]any{"contact_id": peter.ID, "history": 0})["gifts"], 1)

	for name, arguments := range map[string]map[string]any{
		"no title":          {"title": " ", "contact_ids": []uint{anna.ID}},
		"no contact":        {"title": "x", "contact_ids": []uint{}},
		"a stranger":        {"title": "x", "contact_ids": []uint{999}},
		"an unknown status": {"title": "x", "contact_ids": []uint{anna.ID}, "status": "wished"},
		"a date in words":   {"title": "x", "contact_ids": []uint{anna.ID}, "date": "Christmas"},
		"a script as link":  {"title": "x", "contact_ids": []uint{anna.ID}, "url": "javascript:alert(1)"},
	} {
		answer, failed := m.call("add_gift", arguments)
		assert.True(t, failed, "%s: %s", name, answer)
	}
	var count int64
	require.NoError(t, m.db.Model(&models.Gift{}).Count(&count).Error)
	assert.EqualValues(t, 2, count, "a refused gift is not saved")
}

// The dashboard's list stops at five birthdays beyond two weeks; the tool must not.
func TestMCPUpcomingListsEveryBirthdayInTheWindow(t *testing.T) {
	m := newMCPTest(t)
	for _, day := range []string{"26", "27", "28", "29", "30", "31"} { // 16 to 21 days after 10 March
		m.contact(models.Contact{Firstname: "Born " + day, Birthday: "1990-03-" + day})
	}
	m.contact(models.Contact{Firstname: "Later", Birthday: "1990-04-20"})
	assert.Len(t, m.ok("upcoming", map[string]any{"days": 28})["birthdays"], 6)
	assert.Empty(t, m.ok("upcoming", nil)["birthdays"])
}

// Years of ignored reminders must not flood the answer.
func TestMCPUpcomingCapsTheReminders(t *testing.T) {
	m := newMCPTest(t)
	anna := m.contact(models.Contact{Firstname: "Anna"})
	for i := range mcpMaxReminders + 3 {
		require.NoError(t, m.db.Create(&models.Reminder{
			UserID: m.user.ID, ContactID: &anna.ID, Message: "Old", Recurrence: "once", RemindAt: time.Date(2025, 1, 1+i, 0, 0, 0, 0, time.UTC),
		}).Error)
	}
	upcoming := m.ok("upcoming", nil)
	reminders := upcoming["reminders"].([]any)
	assert.Len(t, reminders, mcpMaxReminders)
	assert.Equal(t, "2025-01-04", reminders[0].(map[string]any)["due"], "the three longest overdue are left out")
	assert.Equal(t, true, upcoming["more_reminders"])

	// The backlog does not push out what is due now.
	m.ok("add_reminder", map[string]any{"contact_id": anna.ID, "message": "This week", "date": "2026-03-13"})
	reminders = m.ok("upcoming", nil)["reminders"].([]any)
	assert.Equal(t, "This week", reminders[len(reminders)-1].(map[string]any)["message"])

	// A contact in the trash takes its reminders along.
	require.NoError(t, models.DeleteContactCascade(m.db, m.user.ID, anna.ID))
	assert.Empty(t, m.ok("upcoming", nil)["reminders"])
}

func TestMCPAddPhoneSkipsAKnownNumberSpelledNationally(t *testing.T) {
	m := newMCPTest(t)
	require.NoError(t, m.db.Model(&models.User{}).Where("1 = 1").Update("default_country", "FR").Error)
	anna := m.contact(models.Contact{Firstname: "Anna", Phones: []models.ContactPhone{{Value: "+33612345678"}}})

	updated := m.ok("update_contact", map[string]any{"contact_id": anna.ID, "add_phone": "06 12 34 56 78"})
	assert.Equal(t, []any{"+33612345678"}, updated["phones"])

	// With a label the number does not have, there is something to keep.
	updated = m.ok("update_contact", map[string]any{"contact_id": anna.ID, "add_phone": "+33612345678 (work)"})
	assert.Len(t, updated["phones"], 2)
}
