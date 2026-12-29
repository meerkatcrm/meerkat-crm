package controllers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"meerkat/api"
	"meerkat/models"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestFTSMatch(t *testing.T) {
	for in, want := range map[string]string{
		"zoe":              `"zoe"*`,
		"  Zoë   Müller ":  `"Zoë"* "Müller"*`,
		"john-smith":       `"john"* "smith"*`,
		"zoe@work.example": `"zoe"* "work"* "example"*`,
		`o"brien`:          `"o"* "brien"*`,
		"AND OR NOT NEAR":  `"AND"* "OR"* "NOT"* "NEAR"*`,
		"col:val*":         `"col"* "val"*`,
		"room 12":          `"room"* "12"*`,
		"+41 anna":         `"41"* "anna"*`,
	} {
		got, ok := ftsMatch(in)
		assert.True(t, ok, in)
		assert.Equal(t, want, got, in)
	}
	// LIKE handles these: no words, phone-like digits, scripts without spaces
	for _, in := range []string{"", "   ", "+", "-*", `""`, "%_",
		"795550", "+41 79", "(030) 1234", "555-0101", "1.2.3",
		"山田", "やまだ", "ヤマダ", "김민수", "Yamada 山田",
		"มชาย", "ສົມ", "សុខ", "မောင်", "བཀྲ"} {
		_, ok := ftsMatch(in)
		assert.False(t, ok, in)
	}
}

func TestFTSMatchCapsLongInput(t *testing.T) {
	got, _ := ftsMatch(strings.Repeat("ab ", 100))
	assert.Equal(t, maxSearchWords, strings.Count(got, `"*`))
	got, _ = ftsMatch(strings.Repeat("é", 300))
	assert.Equal(t, `"`+strings.Repeat("é", maxSearchRunes)+`"*`, got, "cut by character, not byte")
}

// searchRouter is setupRouter with the three searchable lists mounted.
func searchRouter(t *testing.T) (*gorm.DB, *gin.Engine, models.User) {
	t.Helper()
	db, router := setupRouter()
	var user models.User
	require.NoError(t, db.First(&user).Error)
	mountContacts(router)
	mountNotes(router)
	RegisterSearchOperations(api.Mount(router, &router.RouterGroup, api.NewSpec()))
	return db, router, user
}

func getJSON(t *testing.T, router *gin.Engine, path string, params url.Values) map[string]any {
	t.Helper()
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", path+"?"+params.Encode(), nil))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var out map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	return out
}

func contactField(out map[string]any, field string) []string {
	var values []string
	for _, c := range out["contacts"].([]any) {
		values = append(values, c.(map[string]any)[field].(string))
	}
	return values
}

func TestContactSearchFoldsAccentsAndMatchesWordPrefixes(t *testing.T) {
	db, r, u := searchRouter(t)
	require.NoError(t, db.Create(&[]models.Contact{
		{UserID: u.ID, Firstname: "Zoë", Lastname: "Müller", Emails: []models.ContactEmail{{Type: "home", Value: "zoe@work.example"}}},
		{UserID: u.ID, Firstname: "Bob", Lastname: "Smith", Phones: []models.ContactPhone{{Type: "mobile", Value: "+41 79 555 0101"}}},
		{UserID: u.ID, Firstname: "José", Lastname: "García", Nickname: "Pepe"},
	}).Error)

	for term, want := range map[string]string{
		"zoe": "Zoë", "ZOË": "Zoë", "mull": "Zoë", "zoe muller": "Zoë", "muller zoe": "Zoë",
		"work.exa": "Zoë", "555": "Bob", "0101": "Bob", "jose": "José", "garcia": "José", "pepe": "José",
	} {
		out := getJSON(t, r, "/contacts", url.Values{"search": {term}})
		assert.Equal(t, []string{want}, contactField(out, "firstname"), term)
		assert.EqualValues(t, 1, out["total"], term)
	}
	assert.Empty(t, contactField(getJSON(t, r, "/contacts", url.Values{"search": {"zoe smith"}}), "firstname"), "every word must match")
	assert.Empty(t, contactField(getJSON(t, r, "/contacts", url.Values{"search": {"ller"}}), "firstname"), "no match in the middle of a word")
}

func TestContactSearchKeepsSubstringMatchingForPhonesAndCJK(t *testing.T) {
	db, r, u := searchRouter(t)
	require.NoError(t, db.Create(&[]models.Contact{
		{UserID: u.ID, Firstname: "Plain", Phones: []models.ContactPhone{{Value: "+41795550101"}}},
		{UserID: u.ID, Firstname: "Spaced", Phones: []models.ContactPhone{{Value: "030 1234567"}}},
		{UserID: u.ID, Firstname: "太郎", Lastname: "山田"},
		{UserID: u.ID, Firstname: "민수", Lastname: "김"},
		{UserID: u.ID, Firstname: "สมชาย"},
	}).Error)
	for term, want := range map[string]string{
		"795550": "Plain", "+4179": "Plain", "1234567": "Spaced", "030 123": "Spaced",
		"山田": "太郎", "太": "太郎", "민수": "민수", "มชาย": "สมชาย",
	} {
		assert.Equal(t, []string{want}, contactField(getJSON(t, r, "/contacts", url.Values{"search": {term}}), "firstname"), term)
	}
}

func TestContactSearchSurvivesFTSSyntax(t *testing.T) {
	db, r, u := searchRouter(t)
	require.NoError(t, db.Create(&models.Contact{UserID: u.ID, Firstname: "Pat", Lastname: "O'Brien"}).Error)
	for _, term := range []string{`"`, `a"b`, "AND", "OR NOT", "pat*", "(pat)", "col:pat", "-", "'", "pat OR", "NEAR(pat", strings.Repeat("pat ", 500)} {
		getJSON(t, r, "/contacts", url.Values{"search": {term}}) // must not be a 500
	}
	assert.Equal(t, []string{"Pat"}, contactField(getJSON(t, r, "/contacts", url.Values{"search": {"o'brien"}}), "firstname"))
}

func TestContactSearchIsScopedAndSkipsDeletedAndArchived(t *testing.T) {
	db, r, u := searchRouter(t)
	other := models.User{Username: "other", Password: "password123", Email: "other@example.com"}
	require.NoError(t, db.Create(&other).Error)
	require.NoError(t, db.Create(&[]models.Contact{
		{UserID: u.ID, Firstname: "Mine"},
		{UserID: other.ID, Firstname: "Mine"},
		{UserID: u.ID, Firstname: "MineGone"},
		{UserID: u.ID, Firstname: "MineOld", Archived: true},
	}).Error)
	require.NoError(t, db.Where("firstname = ?", "MineGone").Delete(&models.Contact{}).Error)

	out := getJSON(t, r, "/contacts", url.Values{"search": {"mine"}})
	assert.Equal(t, []string{"Mine"}, contactField(out, "firstname"))
	out = getJSON(t, r, "/contacts", url.Values{"search": {"mine"}, "include_archived": {"true"}})
	assert.Equal(t, []string{"Mine", "MineOld"}, contactField(out, "firstname"), "archived last")
	assert.EqualValues(t, 2, out["total"])
}

func TestContactSearchRanksUnlessASortIsRequested(t *testing.T) {
	db, r, u := searchRouter(t)
	// created oldest first, so the default newest-first order would be the reverse of the ranking
	parent := models.Contact{UserID: u.ID, Firstname: "Zed", Lastname: "Parent"}
	require.NoError(t, db.Create(&parent).Error)
	require.NoError(t, db.Create(&models.Relationship{UserID: u.ID, ContactID: parent.ID, Name: "Ann Junior", Type: "Child"}).Error)
	require.NoError(t, db.Create(&models.Contact{UserID: u.ID, Firstname: "Ann", Lastname: "Lee"}).Error)
	require.NoError(t, db.Create(&models.Contact{UserID: u.ID, Firstname: "Ann", Lastname: "Marie Louise Van Der Berg Of Somewhere"}).Error)

	ranked := getJSON(t, r, "/contacts", url.Values{"search": {"ann"}})
	assert.Equal(t, []string{"Lee", "Marie Louise Van Der Berg Of Somewhere", "Parent"}, contactField(ranked, "lastname"),
		"shorter, more specific match first; a match through a relationship only comes last")

	sorted := getJSON(t, r, "/contacts", url.Values{"search": {"ann"}, "sort": {"lastname"}, "order": {"asc"}})
	assert.Equal(t, []string{"Lee", "Marie Louise Van Der Berg Of Somewhere", "Parent"}, contactField(sorted, "lastname"))
	sorted = getJSON(t, r, "/contacts", url.Values{"search": {"ann"}, "sort": {"lastname"}, "order": {"desc"}})
	assert.Equal(t, "Parent", contactField(sorted, "lastname")[0])

	paged := getJSON(t, r, "/contacts", url.Values{"search": {"ann"}, "limit": {"2"}, "page": {"2"}})
	assert.Equal(t, []string{"Parent"}, contactField(paged, "lastname"))
	assert.EqualValues(t, 3, paged["total"])
}

func TestSubstringSearchListsNamesStartingWithTheTermFirst(t *testing.T) {
	db, r, u := searchRouter(t)
	require.NoError(t, db.Create(&models.Contact{UserID: u.ID, Firstname: "太郎", Lastname: "山田"}).Error)
	require.NoError(t, db.Create(&models.Contact{UserID: u.ID, Firstname: "花子", Lastname: "小山田"}).Error)
	assert.Equal(t, []string{"太郎", "花子"}, contactField(getJSON(t, r, "/contacts", url.Values{"search": {"山田"}}), "firstname"),
		"name starting with the term first, although it is older")
	assert.Equal(t, []string{"花子", "太郎"}, contactField(getJSON(t, r, "/contacts", url.Values{"search": {"山田"}, "sort": {"id"}}), "firstname"))
}

func TestNoteAndActivitySearch(t *testing.T) {
	db, r, u := searchRouter(t)
	other := models.User{Username: "other", Password: "password123", Email: "other@example.com"}
	require.NoError(t, db.Create(&other).Error)
	now := time.Now()
	require.NoError(t, db.Create(&[]models.Note{
		{UserID: u.ID, Content: "Trip to Zürich next week", Date: now},
		{UserID: u.ID, Content: "Groceries", Date: now},
		{UserID: u.ID, Content: "来週東京で会議", Date: now},
		{UserID: other.ID, Content: "Zürich is not yours", Date: now},
	}).Error)
	for _, term := range []string{"zurich", "zür", "東京"} {
		assert.EqualValues(t, 1, getJSON(t, r, "/notes", url.Values{"search": {term}})["total"], term)
	}

	contact := models.Contact{UserID: u.ID, Firstname: "Renée", Lastname: "Dupont", Phones: []models.ContactPhone{{Value: "555 0100"}}}
	require.NoError(t, db.Create(&contact).Error)
	require.NoError(t, db.Create(&[]models.Activity{
		{UserID: u.ID, Title: "Café catch-up", Description: "Planning", Location: "Münster", Date: now},
		{UserID: u.ID, Title: "Dinner", Date: now, Contacts: []models.Contact{contact}},
		{UserID: other.ID, Title: "Café of someone else", Date: now},
	}).Error)

	titles := func(term string) []string {
		var out []string
		for _, a := range getJSON(t, r, "/activities", url.Values{"search": {term}})["activities"].([]any) {
			out = append(out, a.(map[string]any)["title"].(string))
		}
		return out
	}
	assert.Equal(t, []string{"Café catch-up"}, titles("cafe"))
	assert.Equal(t, []string{"Café catch-up"}, titles("munster plan"))
	assert.Equal(t, []string{"Dinner"}, titles("renee"))
	assert.Equal(t, []string{"Dinner"}, titles("dupo"))
	assert.Empty(t, titles("dinner renee"), "every word must match in the activity or in one contact's name")
	assert.Empty(t, titles("0100"), "activities match contact names, not their phone numbers")
	assert.Empty(t, titles("someone"), "other users' activities are not searched")

	require.NoError(t, db.Delete(&contact).Error)
	assert.Empty(t, titles("renee"), "a deleted contact's name no longer matches")
	assert.Equal(t, []string{"Café catch-up"}, titles("caf"))
}

func TestLikeSearchTermsAreCapped(t *testing.T) {
	long := strings.Repeat("山", 300)
	assert.Equal(t, "%"+strings.Repeat("山", maxSearchRunes)+"%", searchArg(long).Value)
}

// markedText is the text of a result with the matches in brackets.
func markedText(segments any) string {
	var b strings.Builder
	list, _ := segments.([]any) // null when there is nothing to show
	for _, s := range list {
		seg := s.(map[string]any)
		if seg["match"] == true {
			b.WriteString("[" + seg["text"].(string) + "]")
		} else {
			b.WriteString(seg["text"].(string))
		}
	}
	return b.String()
}

func searchItems(out map[string]any, group string) []map[string]any {
	var items []map[string]any
	for _, i := range out[group].(map[string]any)["items"].([]any) {
		items = append(items, i.(map[string]any))
	}
	return items
}

func TestGlobalSearchFindsContactsNotesAndActivities(t *testing.T) {
	db, r, u := searchRouter(t)
	day := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	zoe := models.Contact{UserID: u.ID, Firstname: "Zoë", Lastname: "Müller", Nickname: "Zed"}
	mail := models.Contact{UserID: u.ID, Firstname: "Bob", Emails: []models.ContactEmail{{Value: "bob@zoetrope.example"}}}
	old := models.Contact{UserID: u.ID, Firstname: "Zoe", Lastname: "Old", Archived: true}
	require.NoError(t, db.Create(&zoe).Error)
	require.NoError(t, db.Create(&mail).Error)
	require.NoError(t, db.Create(&old).Error)
	require.NoError(t, db.Create(&[]models.Note{
		{UserID: u.ID, Date: day, Content: "Journal: saw a zoetrope"},
		{UserID: u.ID, Date: day.AddDate(0, 0, 1), ContactID: &zoe.ID, Content: strings.Repeat("filler ", 40) + "Zoe likes tea"},
	}).Error)
	require.NoError(t, db.Create(&models.Activity{UserID: u.ID, Date: day, Title: "Dinner", Description: "At Zoe's place", Contacts: []models.Contact{zoe}}).Error)
	require.NoError(t, db.Create(&models.Activity{UserID: u.ID, Date: day, Title: "Zoetrope show"}).Error)

	out := getJSON(t, r, "/search", url.Values{"q": {" zoe "}})

	contacts := searchItems(out, "contacts")
	require.Len(t, contacts, 3)
	assert.Equal(t, `[Zoë] "Zed" Müller`, markedText(contacts[0]["name"]))
	assert.Equal(t, "Bob", markedText(contacts[1]["name"]))
	assert.Equal(t, "bob@[zoe]trope.example", markedText(contacts[1]["detail"]), "the value that matched when the name did not")
	assert.Equal(t, true, contacts[2]["archived"], "archived contacts come last")

	require.NoError(t, db.Create(&models.Relationship{UserID: u.ID, ContactID: mail.ID, Name: "Ann Junior", Type: "Child"}).Error)
	contacts = searchItems(getJSON(t, r, "/search", url.Values{"q": {"junior"}}), "contacts")
	require.Len(t, contacts, 1)
	assert.Equal(t, "Ann [Junior]", markedText(contacts[0]["detail"]), "a person stored only as a relationship")

	notes := searchItems(out, "notes")
	require.Len(t, notes, 2)
	assert.Equal(t, `Zoë "Zed" Müller`, notes[0]["contact_name"], "newest first")
	assert.EqualValues(t, zoe.ID, notes[0]["contact_id"])
	assert.Contains(t, markedText(notes[0]["snippet"]), "[Zoe] likes tea")
	assert.True(t, strings.HasPrefix(markedText(notes[0]["snippet"]), "…"), "a long note is cut around the match")
	assert.Nil(t, notes[1]["contact_id"])

	activities := searchItems(out, "activities")
	require.Len(t, activities, 2)
	assert.Equal(t, "[Zoe]trope show", markedText(activities[0]["title"]))
	assert.Equal(t, "At [Zoe]'s place", markedText(activities[1]["snippet"]))
	assert.Equal(t, []any{`Zoë "Zed" Müller`}, activities[1]["contacts"])
}

func TestGlobalSearchPagesOneGroup(t *testing.T) {
	db, r, u := searchRouter(t)
	for i := range 3 {
		require.NoError(t, db.Create(&models.Note{UserID: u.ID, Date: time.Date(2026, 1, 1+i, 0, 0, 0, 0, time.UTC), Content: "tea " + string(rune('a'+i))}).Error)
	}

	out := getJSON(t, r, "/search", url.Values{"q": {"tea"}, "type": {"notes"}, "limit": {"2"}, "page": {"2"}})

	assert.EqualValues(t, 3, out["notes"].(map[string]any)["total"])
	notes := searchItems(out, "notes")
	require.Len(t, notes, 1)
	assert.Equal(t, "[tea] a", markedText(notes[0]["snippet"]), "the oldest is on the last page")
	assert.NotContains(t, out, "contacts", "only the group that was asked for")
	assert.NotContains(t, out, "activities")
}

func TestGlobalSearchLeavesOutOtherUsersAndTheTrash(t *testing.T) {
	db, r, u := searchRouter(t)
	other := models.User{Username: "other", Email: "other@example.com", Password: "x"}
	require.NoError(t, db.Create(&other).Error)
	theirs := models.Contact{UserID: other.ID, Firstname: "Tealeaf"}
	trashed := models.Contact{UserID: u.ID, Firstname: "Teagan"}
	require.NoError(t, db.Create(&theirs).Error)
	require.NoError(t, db.Create(&trashed).Error)
	require.NoError(t, db.Create(&[]models.Note{
		{UserID: other.ID, Date: time.Now(), Content: "tea with them"},
		{UserID: u.ID, Date: time.Now(), ContactID: &trashed.ID, Content: "tea in the trash"},
	}).Error)
	require.NoError(t, db.Create(&models.Activity{UserID: other.ID, Date: time.Now(), Title: "Tea party"}).Error)
	require.NoError(t, db.Create(&models.Gift{UserID: other.ID, Title: "Tea set", Contacts: []models.Contact{theirs}}).Error)
	require.NoError(t, db.Create(&models.Gift{UserID: u.ID, Title: "Tea cosy 茶", Contacts: []models.Contact{trashed}}).Error)
	require.NoError(t, db.Delete(&trashed).Error)

	// The index, and the substring search that digits and unspaced scripts use
	for _, term := range []string{"tea", "茶"} {
		out := getJSON(t, r, "/search", url.Values{"q": {term}})
		for _, group := range []string{"contacts", "notes", "activities", "gifts"} {
			assert.EqualValues(t, 0, out[group].(map[string]any)["total"], term+" "+group)
			assert.Empty(t, searchItems(out, group), term+" "+group)
		}
	}
}

func TestGlobalSearchNeedsATerm(t *testing.T) {
	_, r, _ := searchRouter(t)
	for _, q := range []string{"", "   "} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/search?"+url.Values{"q": {q}}.Encode(), nil))
		assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	}
}

func TestGlobalSearchFindsAContactByAnyOfItsText(t *testing.T) {
	db, r, u := searchRouter(t)
	require.NoError(t, db.Create(&models.Contact{
		UserID: u.ID, Firstname: "Ada", Organization: "Wölfe & Söhne", JobTitle: "Gärtnerin",
		Addresses:      []models.ContactAddress{{Street: "Hauptstrasse 5", City: "Zürich"}},
		URLs:           []models.ContactURL{{Value: "https://blumen.example/ada"}},
		IMPPs:          []models.ContactIMPP{{Type: "signal", Value: "adagarten"}},
		SocialProfiles: []models.ContactSocialProfile{{Type: "linkedin", Value: "https://www.linkedin.com/in/adalovelace/"}},
		Circles:        []string{"Chor"},
		Note:           strings.Repeat("filler ", 40) + "collects orchids",
		CustomFields:   map[string]string{"Allergy": "Peanuts", "Pet": "Dackel 山田"},
	}).Error)

	for term, want := range map[string][2]string{
		"wolfe":   {"organization", "[Wölfe] & Söhne"},
		"gart":    {"job_title", "[Gärt]nerin"},
		"zurich":  {"addresses", "Hauptstrasse 5, [Zürich]"},
		"chor":    {"circles", "[Chor]"},
		"blumen":  {"urls", "https://[blumen].example/ada"},
		"adagart": {"impps", "[adagart]en"},
		"adalove": {"social_profiles", "https://www.linkedin.com/in/[adalove]lace/"},
		"peanuts": {"custom_field", "[Peanuts]"},
		"山田":      {"custom_field", "Dackel [山田]"}, // a substring search
	} {
		contacts := searchItems(getJSON(t, r, "/search", url.Values{"q": {term}}), "contacts")
		require.Len(t, contacts, 1, term)
		assert.Equal(t, "Ada", markedText(contacts[0]["name"]), term)
		assert.Equal(t, want[0], contacts[0]["detail_field"], term)
		assert.Equal(t, want[1], markedText(contacts[0]["detail"]), term)
	}
	contacts := searchItems(getJSON(t, r, "/search", url.Values{"q": {"peanuts"}}), "contacts")
	assert.Equal(t, "Allergy", contacts[0]["detail_name"])
	contacts = searchItems(getJSON(t, r, "/search", url.Values{"q": {"orchid"}}), "contacts")
	assert.True(t, strings.HasPrefix(markedText(contacts[0]["detail"]), "…"), "a long note is cut around the match")

	// The contact list and the pickers keep to names, e-mail addresses and phone numbers
	for _, term := range []string{"wolfe", "zurich", "山田"} {
		assert.Empty(t, contactField(getJSON(t, r, "/contacts", url.Values{"search": {term}}), "firstname"), term)
	}
}

func TestGlobalSearchFindsGifts(t *testing.T) {
	db, r, u := searchRouter(t)
	zoe := models.Contact{UserID: u.ID, Firstname: "Zoë", Lastname: "Müller"}
	ben := models.Contact{UserID: u.ID, Firstname: "Ben"}
	require.NoError(t, db.Create(&zoe).Error)
	require.NoError(t, db.Create(&ben).Error)
	require.NoError(t, db.Create(&[]models.Gift{
		{UserID: u.ID, Title: "Théière", Status: models.GiftGiven, Date: "2025-12", Contacts: []models.Contact{zoe, ben}},
		{UserID: u.ID, Title: "Voucher", Description: "For the theiere shop 茶器", Status: models.GiftIdea, Contacts: []models.Contact{ben}},
		{UserID: u.ID, Title: "Socks", Status: models.GiftReceived, Contacts: []models.Contact{zoe}},
	}).Error)

	out := getJSON(t, r, "/search", url.Values{"q": {"theiere"}})
	gifts := searchItems(out, "gifts")
	require.Len(t, gifts, 2)
	assert.EqualValues(t, 2, out["gifts"].(map[string]any)["total"])
	assert.Equal(t, "[Théière]", markedText(gifts[0]["title"]), "the dated gift comes first")
	assert.Equal(t, []any{"given", "2025-12"}, []any{gifts[0]["status"], gifts[0]["date"]})
	assert.Len(t, gifts[0]["contacts"], 2)
	assert.Equal(t, "Voucher", markedText(gifts[1]["title"]))
	assert.Equal(t, "For the [theiere] shop 茶器", markedText(gifts[1]["snippet"]))
	assert.Equal(t, []any{map[string]any{"id": float64(ben.ID), "name": "Ben"}}, gifts[1]["contacts"])

	// The substring search, and one group alone
	out = getJSON(t, r, "/search", url.Values{"q": {"茶器"}, "type": {"gifts"}})
	require.Len(t, searchItems(out, "gifts"), 1)
	assert.NotContains(t, out, "contacts")

	// With one of its contacts in the trash the gift is still found, without that contact
	require.NoError(t, db.Delete(&zoe).Error)
	gifts = searchItems(getJSON(t, r, "/search", url.Values{"q": {"théi"}}), "gifts")
	require.Len(t, gifts, 2)
	assert.Equal(t, []any{map[string]any{"id": float64(ben.ID), "name": "Ben"}}, gifts[0]["contacts"])
	assert.Empty(t, searchItems(getJSON(t, r, "/search", url.Values{"q": {"socks"}}), "gifts"), "a gift of a contact in the trash alone")
}
