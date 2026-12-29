package carddav

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"meerkat/models"

	"github.com/emersion/go-vcard"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// served is the card Meerkat serves for the contact, as its lines on the wire.
func served(t *testing.T, contact *models.Contact) []string {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, EncodeCard(&buf, ContactToVCard(contact, "")))
	return strings.Split(strings.TrimSpace(buf.String()), "\r\n")
}

func contactOf(t *testing.T, lines ...string) *models.Contact {
	t.Helper()
	contact, _, _, _ := VCardToContact(decodeCard(t, lines...), nil)
	return contact
}

// A company's card has an empty N. It used to become a contact without a name,
// served as "Unknown".
func TestACompanyCardKeepsItsNameAndItsEmptyN(t *testing.T) {
	contact := contactOf(t, "UID:acme", "FN:Acme Rockets Inc.", "N:;;;;", "ORG:Acme Rockets Inc.", "X-ABShowAs:COMPANY")
	assert.Equal(t, "Acme Rockets Inc.", contact.Firstname)
	assert.Empty(t, contact.Lastname)

	lines := served(t, contact)
	assert.Contains(t, lines, "FN:Acme Rockets Inc.")
	assert.Contains(t, lines, "N:;;;;")
	assert.Contains(t, lines, "X-ABSHOWAS:COMPANY")

	// Renamed in Meerkat, the card says the new name.
	contact.Firstname = "Acme Space"
	lines = served(t, contact)
	assert.Contains(t, lines, "FN:Acme Space")
	assert.Contains(t, lines, "N:;Acme Space;;;")
}

func TestACardWithoutANameIsNamedAfterWhatItHas(t *testing.T) {
	assert.Equal(t, "Ada", contactOf(t, "FN:Ada Lovelace", "N:;;;;").Firstname)
	assert.Equal(t, "Lovelace", contactOf(t, "FN:Ada Lovelace", "N:;;;;").Lastname)
	assert.Equal(t, "Analytical Engines", contactOf(t, "N:;;;;", "ORG:Analytical Engines;Research").Firstname)
	assert.Equal(t, "ada@example.com", contactOf(t, "EMAIL:ada@example.com").Firstname)

	// A card that names nothing leaves a contact the name it has.
	existing := &models.Contact{Firstname: "Ada", Lastname: "Lovelace"}
	updated, _, _, _ := VCardToContact(decodeCard(t, "UID:ada", "TEL:+1 555 0100"), existing)
	assert.Equal(t, "Ada", updated.Firstname)
}

// The client's own FN goes back out as long as the name is the card's.
func TestTheCardsFormattedNameIsKept(t *testing.T) {
	contact := contactOf(t, "FN:Dr. Ada K. Lovelace", "N:Lovelace;Ada;King;Dr.;")
	assert.Contains(t, served(t, contact), "FN:Dr. Ada K. Lovelace")

	contact.Lastname = "Byron"
	assert.Contains(t, served(t, contact), "FN:Ada Byron")
}

// RFC 6350, section 3.4: a semicolon inside a component is written "\;".
func TestASemicolonInANameIsEscaped(t *testing.T) {
	contact := &models.Contact{Firstname: "Ada", Lastname: "Lovelace; Byron"}
	lines := served(t, contact)
	assert.Contains(t, lines, `N:Lovelace\; Byron;Ada;;;`)

	back := contactOf(t, lines[2:len(lines)-1]...)
	assert.Equal(t, "Lovelace; Byron", back.Lastname)
	assert.Equal(t, "Ada", back.Firstname)
}

func TestSemicolonWriterAcrossWrites(t *testing.T) {
	var out bytes.Buffer
	w := &semicolonWriter{w: &out}
	for _, part := range []string{`a\`, `\`, `;b\\`, `;c\`, `\\`, `\;d\`} {
		_, err := w.Write([]byte(part))
		require.NoError(t, err)
	}
	require.NoError(t, w.Flush())
	assert.Equal(t, `a\;b\;c\\\;d\`, out.String())
}

// A second organization, a title in another language: the first is the column's,
// the others come back out behind it.
func TestRepeatedPropertiesAreKept(t *testing.T) {
	contact := contactOf(t, "FN:Ada Lovelace", "N:Lovelace;Ada;;;",
		"ORG:Analytical Engines", "ORG:Royal Society",
		"TITLE:Mathematician", "TITLE;LANGUAGE=fr:Mathématicienne",
		"NICKNAME:Ada", "NICKNAME:The Enchantress")
	assert.Equal(t, "Analytical Engines", contact.Organization)
	assert.Equal(t, "Mathematician", contact.JobTitle)

	lines := served(t, contact)
	for _, line := range []string{"ORG:Analytical Engines", "ORG:Royal Society", "TITLE:Mathematician", "TITLE;LANGUAGE=fr:Mathématicienne", "NICKNAME:Ada", "NICKNAME:The Enchantress"} {
		assert.Contains(t, lines, line)
	}

	// Edited in Meerkat, the column's value changes and the others stay.
	contact.JobTitle = "Programmer"
	lines = served(t, contact)
	assert.Contains(t, lines, "TITLE:Programmer")
	assert.Contains(t, lines, "TITLE;LANGUAGE=fr:Mathématicienne")
	assert.NotContains(t, lines, "TITLE:Mathematician")
}

// A custom label is written in a group of its own. It must not take the group of
// a property that was kept as it came, or the label names that one too.
func TestCustomLabelsDoNotShareAGroupWithKeptProperties(t *testing.T) {
	contact := contactOf(t, "FN:Ada Lovelace", "N:Lovelace;Ada;;;",
		"item1.X-ABRELATEDNAMES:Annabella", "item1.X-ABLabel:_$!<Mother>!$_",
		"item2.EMAIL:ada@example.com", "item2.X-ABLabel:Engine")
	require.Equal(t, "Engine", contact.Emails[0].Type)

	lines := served(t, contact)
	assert.Contains(t, lines, "item1.X-ABRELATEDNAMES:Annabella")
	assert.Contains(t, lines, "item2.EMAIL;TYPE=INTERNET:ada@example.com")
	assert.Contains(t, lines, "item2.X-ABLabel:Engine")
}

// RFC 4770: the value of IMPP is a URI.
func TestMessagingHandlesAreURIs(t *testing.T) {
	contact := &models.Contact{Firstname: "Ada", IMPPs: []models.ContactIMPP{
		{Type: "Skype", Value: "ada.l"}, {Type: "Signal", Value: "ada@example.com"}, {Type: "telegram", Value: "https://t.me/ada"},
	}}
	lines := served(t, contact)
	assert.Contains(t, lines, "IMPP;X-SERVICE-TYPE=Skype:skype:ada.l")
	assert.Contains(t, lines, "IMPP;X-SERVICE-TYPE=Signal:x-apple:ada@example.com")
	assert.Contains(t, lines, "IMPP;X-SERVICE-TYPE=telegram:https://t.me/ada")

	back := contactOf(t, lines[2:len(lines)-1]...)
	assert.Equal(t, contact.IMPPs, back.IMPPs)
}

func TestMessagingHandlesFromOtherClients(t *testing.T) {
	contact := contactOf(t, "FN:Ada Lovelace", "N:Lovelace;Ada;;;",
		"IMPP;TYPE=home:xmpp:ada@example.com",
		"IMPP;X-SERVICE-TYPE=Jabber;TYPE=WORK:xmpp:ada@work.example",
		"IMPP;X-SERVICE-TYPE=Matrix:x-apple:%40ada%3Aexample.com")
	assert.Equal(t, []models.ContactIMPP{
		{Type: "xmpp", Value: "ada@example.com"},
		{Type: "Jabber", Value: "ada@work.example"},
		{Type: "Matrix", Value: "@ada:example.com"},
	}, contact.IMPPs)

	// Untouched, each goes back as it came.
	lines := served(t, contact)
	assert.Contains(t, lines, "IMPP;TYPE=home:xmpp:ada@example.com")
	assert.Contains(t, lines, "IMPP;TYPE=WORK;X-SERVICE-TYPE=Jabber:xmpp:ada@work.example")
	assert.Contains(t, lines, "IMPP;X-SERVICE-TYPE=Matrix:x-apple:%40ada%3Aexample.com")
}

// A vCard 4.0 gives a number as a tel: URI.
func TestATelURIIsReadAsANumber(t *testing.T) {
	contact := contactOf(t, "FN:Ada Lovelace", "N:Lovelace;Ada;;;", `TEL;VALUE=uri;TYPE="voice,work";PREF=1:tel:+1-555-0100`)
	require.Len(t, contact.Phones, 1)
	assert.Equal(t, "+1-555-0100", contact.Phones[0].Value)
	assert.Equal(t, "work", contact.Phones[0].Type)
	assert.Equal(t, "+1-555-0100", contact.Phone)
}

// A year alone has no column; it must not be lost from the address book it came from.
func TestABirthdayThatIsNoFullDateIsKept(t *testing.T) {
	contact := contactOf(t, "FN:Ada Lovelace", "N:Lovelace;Ada;;;", "BDAY:1815")
	assert.Empty(t, contact.Birthday)
	assert.Contains(t, served(t, contact), "BDAY:1815")

	contact.Birthday = "1815-12-10"
	lines := served(t, contact)
	assert.Contains(t, lines, "BDAY:1815-12-10")
	assert.NotContains(t, lines, "BDAY:1815")
}

func TestGroupCards(t *testing.T) {
	assert.True(t, IsGroupCard(decodeCard(t, "FN:Friends", "N:Friends;;;;", "X-ADDRESSBOOKSERVER-KIND:group")))
	assert.True(t, IsGroupCard(decodeCard(t, "FN:Friends", "KIND:Group")))
	assert.False(t, IsGroupCard(decodeCard(t, "FN:Acme", "KIND:org")))
	assert.False(t, IsGroupCard(decodeCard(t, "FN:Ada Lovelace")))
}

// --- the server ---

const book = "/carddav/addressbooks/alice/contacts/"

// A client may name the resource as it likes (RFC 6352, section 5.1) and must
// find its card again under that name.
func TestACardStoredUnderAnotherNameThanItsUIDStaysThere(t *testing.T) {
	s := newServer(t)
	w := s.put("my-name", vcardBody("uid-1", "Carla", "Cole"))
	require.Equal(t, http.StatusCreated, w.Code)
	assert.Equal(t, book+"my-name.vcf", w.Header().Get("Location"))

	got := s.get("my-name")
	require.Equal(t, http.StatusOK, got.Code)
	assert.Contains(t, got.Body.String(), "UID:uid-1")
	assert.Equal(t, http.StatusNotFound, s.get("uid-1").Code, "one contact, one path")
	assert.Contains(t, s.addressBook(), "my-name.vcf")
	assert.NotContains(t, s.addressBook(), "uid-1.vcf")

	// An update keeps the name, and so does an edit in Meerkat.
	assertUpdated(t, s.put("my-name", vcardBody("uid-1", "Carla", "Colt"), "If-Match", got.Header().Get("ETag")))
	var contact models.Contact
	require.NoError(t, s.db.Where("vcard_uid = ?", "uid-1").First(&contact).Error)
	assert.Equal(t, "Colt", contact.Lastname)
	assert.Equal(t, "my-name", ResourceName(&contact))

	require.Less(t, s.do("DELETE", book+"my-name.vcf", "alice", alicePassword).Code, 300)
	assert.Equal(t, http.StatusNotFound, s.get("my-name").Code)
}

// RFC 6352, section 6.3.2.1: no two resources with one UID.
func TestAUIDThatAnotherResourceHasIsRefused(t *testing.T) {
	s := newServer(t)
	require.Equal(t, http.StatusCreated, s.put("uid-1", vcardBody("uid-1", "Carla", "Cole")).Code)

	w := s.put("copy", vcardBody("uid-1", "Carla", "Copy"))
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "no-uid-conflict")

	w = s.put("uid-1", vcardBody("uid-2", "Carla", "Cole"))
	assert.Equal(t, http.StatusConflict, w.Code, "a contact keeps its UID")

	var count int64
	require.NoError(t, s.db.Model(&models.Contact{}).Where("user_id = ?", s.alice.ID).Count(&count).Error)
	assert.EqualValues(t, 1, count)
}

func TestADeleteOfAStaleCardIsRefused(t *testing.T) {
	s := newServer(t)
	require.Equal(t, http.StatusCreated, s.put("c-1", vcardBody("c-1", "Carla", "Cole")).Code)
	etag := s.get("c-1").Header().Get("ETag")
	require.NotEmpty(t, etag)
	assertUpdated(t, s.put("c-1", vcardBody("c-1", "Carla", "Colt")))

	w := s.do("DELETE", book+"c-1.vcf", "alice", alicePassword, "If-Match", etag)
	assert.Equal(t, http.StatusPreconditionFailed, w.Code)
	assert.Equal(t, http.StatusOK, s.get("c-1").Code, "the changed contact is still there")

	w = s.do("DELETE", book+"c-1.vcf", "alice", alicePassword, "If-Match", s.get("c-1").Header().Get("ETag"))
	assert.Equal(t, http.StatusNoContent, w.Code)
}

func TestTheOneAddressBookCanNeitherBeMadeNorDeleted(t *testing.T) {
	s := newServer(t)
	assert.Equal(t, http.StatusForbidden, s.do("MKCOL", "/carddav/addressbooks/alice/other/", "alice", alicePassword).Code)
	assert.Equal(t, http.StatusForbidden, s.do("DELETE", book, "alice", alicePassword).Code)
}

func (s *server) query(filter string) string {
	return s.request("REPORT", book, "1",
		`<C:addressbook-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:prop><D:getetag/></D:prop>`+
			`<C:filter>`+filter+`</C:filter></C:addressbook-query>`).Body.String()
}

// The default collation of a text-match ignores case, and a property that a card
// has several times matches by any of them.
func TestAQueryIgnoresCaseAndLooksAtEveryInstance(t *testing.T) {
	s := newServer(t)
	require.Equal(t, http.StatusCreated, s.put("c-1", vcardBody("c-1", "Carla", "Cole", "EMAIL:carla@home.example", "EMAIL;TYPE=WORK:Carla@Work.example")).Code)
	require.Equal(t, http.StatusCreated, s.put("c-2", vcardBody("c-2", "Dan", "Dole", "item1.EMAIL:dan@home.example")).Code)

	found := s.query(`<C:prop-filter name="FN"><C:text-match match-type="starts-with">carla</C:text-match></C:prop-filter>`)
	assert.Contains(t, found, "c-1.vcf")
	assert.NotContains(t, found, "c-2.vcf")

	found = s.query(`<C:prop-filter name="EMAIL"><C:text-match match-type="contains">WORK.EXAMPLE</C:text-match></C:prop-filter>`)
	assert.Contains(t, found, "c-1.vcf", "the second address matches")
	assert.NotContains(t, found, "c-2.vcf")

	found = s.query(`<C:prop-filter name="EMAIL"><C:param-filter name="TYPE"><C:text-match match-type="equals">work</C:text-match></C:param-filter></C:prop-filter>`)
	assert.Contains(t, found, "c-1.vcf")
	assert.NotContains(t, found, "c-2.vcf")

	found = s.query(`<C:prop-filter name="NICKNAME"><C:is-not-defined/></C:prop-filter>`)
	assert.Contains(t, found, "c-1.vcf")
	assert.Contains(t, found, "c-2.vcf")
}

// What the server answers is escaped as RFC 6350 says, on every way out.
func TestServedCardsEscapeSemicolons(t *testing.T) {
	s := newServer(t)
	require.Equal(t, http.StatusCreated, s.put("c-1", vcardBody("c-1", "Carla", "Cole", `ADR;TYPE=HOME:;;1 Main St\; Unit 2;Town;;;`)).Code)
	var contact models.Contact
	require.NoError(t, s.db.Where("vcard_uid = ?", "c-1").First(&contact).Error)
	require.Equal(t, "1 Main St; Unit 2", contact.Addresses[0].Street)

	const want = `1 Main St\; Unit 2;Town`
	assert.Contains(t, s.get("c-1").Body.String(), want)
	report := s.request("REPORT", book, "1",
		`<C:addressbook-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:prop><C:address-data/></D:prop></C:addressbook-query>`).Body.String()
	assert.Contains(t, report, want)
	assert.NotContains(t, report, `\\;`)
}

// Apple marks an iPhone's number TYPE=IPHONE,CELL,VOICE and names a web page
// with a label of its own. Neither may come back as a label in plain words.
func TestApplesTypesAndLabelsGoBackAsTheyCame(t *testing.T) {
	contact := contactOf(t, "FN:Ada Lovelace", "N:Lovelace;Ada;;;",
		"TEL;type=IPHONE;type=CELL;type=VOICE:+44 20 7946 0002",
		"TEL;type=MAIN:+44 20 7946 0003",
		"item1.URL;type=pref:https://ada.example", "item1.X-ABLabel:_$!<HomePage>!$_")
	assert.Equal(t, "cell", contact.Phones[0].Type)
	assert.Equal(t, "main", contact.Phones[1].Type)
	assert.Equal(t, "homepage", contact.URLs[0].Type)

	lines := served(t, contact)
	assert.Contains(t, lines, "TEL;TYPE=IPHONE;TYPE=CELL;TYPE=VOICE:+44 20 7946 0002")
	assert.Contains(t, lines, "TEL;TYPE=MAIN:+44 20 7946 0003")
	assert.Contains(t, lines, "item1.URL;TYPE=PREF:https://ada.example")
	assert.Contains(t, lines, "item1.X-ABLabel:_$!<HomePage>!$_")
	for _, line := range lines {
		assert.NotContains(t, line, originalLabelParam)
	}

	// A type given in Meerkat is written as a label, as before.
	contact.Phones[1].Type = "Switchboard"
	lines = served(t, contact)
	assert.Contains(t, lines, "item1.TEL:+44 20 7946 0003")
	assert.Contains(t, lines, "item1.X-ABLabel:Switchboard")
}

// A contact without a name is served with an FN made from its nickname, its
// organization or "Unknown". A client that sends the card back has not named it.
func TestTheFallbackFormattedNameDoesNotBecomeAName(t *testing.T) {
	for _, contact := range []*models.Contact{
		{Nickname: "Ada the Countess"},
		{Organization: "Analytical Engines Ltd"},
		{},
	} {
		served := ContactToVCard(contact, "")
		fn := served.Value(vcard.FieldFormattedName)
		served.SetValue(vcard.FieldTelephone, "+44 20 0000") // the client's edit
		back, _, _, _ := VCardToContact(served, contact)
		assert.Equal(t, cardNames{}, namesOfContact(back), fn)
		assert.Equal(t, "+44 20 0000", back.Phones[0].Value)
		assert.Equal(t, fn, ContactToVCard(back, "").Value(vcard.FieldFormattedName))
	}

	// A name the client gives is taken, in N or in a new FN.
	nameless := &models.Contact{Nickname: "Ada the Countess"}
	card := ContactToVCard(nameless, "")
	card.SetValue(vcard.FieldName, "Lovelace;Ada;;;")
	named, _, _, _ := VCardToContact(card, nameless)
	assert.Equal(t, cardNames{first: "Ada", last: "Lovelace"}, namesOfContact(named))

	nameless = &models.Contact{Nickname: "Ada the Countess"}
	card = ContactToVCard(nameless, "")
	card.SetValue(vcard.FieldFormattedName, "Ada Lovelace")
	named, _, _, _ = VCardToContact(card, nameless)
	assert.Equal(t, cardNames{first: "Ada", last: "Lovelace"}, namesOfContact(named))
}

// A repeated property keeps its group, and with it the label that names it.
func TestARepeatedPropertyKeepsItsGroup(t *testing.T) {
	contact := contactOfCard(t, "TITLE:Mathematician", "item2.TITLE;LANGUAGE=fr:Mathématicienne", "item2.X-ABLabel:French")
	var out bytes.Buffer
	require.NoError(t, EncodeCard(&out, ContactToVCard(contact, "")))
	assert.Contains(t, out.String(), "item2.TITLE;LANGUAGE=fr:Mathématicienne\r\n")
	assert.Contains(t, out.String(), "item2.X-ABLABEL:French\r\n")
}

// A repeated property in a group of its own, without a label: a new label must
// not take that group, or it would name the repeated property too.
func TestANewLabelDoesNotTakeTheGroupOfARepeatedProperty(t *testing.T) {
	contact := contactOfCard(t, "NICKNAME:Ada", "item1.NICKNAME:The Enchantress")
	contact.Phones = []models.ContactPhone{{Type: "Switchboard", Value: "+44 20 0000"}}
	var out bytes.Buffer
	require.NoError(t, EncodeCard(&out, ContactToVCard(contact, "")))
	assert.Contains(t, out.String(), "item1.NICKNAME:The Enchantress\r\n")
	assert.Contains(t, out.String(), "item2.TEL:+44 20 0000\r\n")
	assert.Contains(t, out.String(), "item2.X-ABLabel:Switchboard\r\n")
	assert.NotContains(t, strings.ToUpper(out.String()), "ITEM1.X-ABLABEL")
}
