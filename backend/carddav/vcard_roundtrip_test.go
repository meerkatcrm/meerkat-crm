package carddav

import (
	"bytes"
	"strings"
	"testing"

	"meerkat/models"

	"github.com/emersion/go-vcard"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func decodeCard(t *testing.T, lines ...string) vcard.Card {
	t.Helper()
	raw := strings.Join(append(append([]string{"BEGIN:VCARD", "VERSION:3.0"}, lines...), "END:VCARD", ""), "\r\n")
	card, err := vcard.NewDecoder(strings.NewReader(raw)).Decode()
	require.NoError(t, err)
	return card
}

func encodeCard(t *testing.T, card vcard.Card) string {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, vcard.NewEncoder(&buf).Encode(card))
	return buf.String()
}

// What a card says beyond the contact's columns must come back out, or a two-way
// sync strips it from the address book the card came from.
func TestVCardRoundTripKeepsWhatHasNoColumn(t *testing.T) {
	card := decodeCard(t,
		"UID:u1", "FN:Ann Lee", "N:Lee;Ann;;;",
		"item1.EMAIL;TYPE=INTERNET:club@example.com", "item1.X-ABLabel:Club",
		"item9.X-ABRELATEDNAMES:Jane", "item9.X-ABLabel:Friend",
		"TEL;TYPE=WORK,FAX:+1 555 1", "TEL;TYPE=CELL,PREF:+1 555 2",
		"ADR;TYPE=HOME:PO Box 7;Apt 4;Main St 1;Berlin;BE;10115;Germany",
		"ORG:Acme;Research;Lab 3",
	)

	contact, _, _, _ := VCardToContact(card, nil)

	// A custom label is read from a decoded card, whose property names are upper case.
	require.Len(t, contact.Emails, 1)
	assert.Equal(t, "Club", contact.Emails[0].Type)
	assert.NotContains(t, contact.VCardExtra, "Club", "the label of a property with a column is its type")
	assert.Equal(t, "work", contact.Phones[0].Type)
	assert.Equal(t, "Main St 1 Apt 4", contact.Addresses[0].Street)

	out := encodeCard(t, ContactToVCard(contact, ""))
	assert.Contains(t, out, "item1.EMAIL;TYPE=INTERNET:club@example.com")
	assert.Contains(t, out, "item1.X-ABLabel:Club")
	assert.Contains(t, out, "item9.X-ABRELATEDNAMES:Jane")
	assert.Contains(t, strings.ToUpper(out), "ITEM9.X-ABLABEL:FRIEND")
	assert.Contains(t, out, "TEL;TYPE=WORK;TYPE=FAX:+1 555 1")
	assert.Contains(t, out, "TEL;TYPE=CELL;TYPE=PREF:+1 555 2")
	assert.Contains(t, out, "ADR;TYPE=HOME:PO Box 7;Apt 4;Main St 1;Berlin;BE;10115;Germany")
	assert.Contains(t, out, "ORG:Acme;Research;Lab 3")

	// And again: what was written is read back the same.
	again, _, _, _ := VCardToContact(decodeCard(t, strings.Split(strings.TrimSpace(out), "\r\n")[2:len(strings.Split(strings.TrimSpace(out), "\r\n"))-1]...), nil)
	assert.Equal(t, contact.Emails, again.Emails)
	assert.Equal(t, contact.Phones, again.Phones)
	assert.Equal(t, contact.Addresses, again.Addresses)
}

// The kept detail belongs to the value it was read with: an edited value is written
// from the contact's columns.
func TestVCardRoundTripEditedValueIsWrittenFromTheContact(t *testing.T) {
	card := decodeCard(t,
		"UID:u1", "FN:Ann Lee", "N:Lee;Ann;;;",
		"TEL;TYPE=WORK,FAX:+1 555 1", "TEL;TYPE=CELL,PREF:+1 555 2",
		"ADR;TYPE=HOME:PO Box 7;;Main St 1;Berlin;BE;10115;Germany",
		"ORG:Acme;Research;Lab 3",
	)
	contact, _, _, _ := VCardToContact(card, nil)

	contact.Phones[0].Type = "home"       // no longer a work fax
	contact.Phones[1].Value = "+1 555 9"  // another number
	contact.Addresses[0].City = "Hamburg" // moved
	contact.Department = "Sales"          // changed department
	contact.Phones = append(contact.Phones, models.ContactPhone{Type: "work", Value: "+1 555 1"})

	out := encodeCard(t, ContactToVCard(contact, ""))
	assert.Contains(t, out, "TEL;TYPE=HOME:+1 555 1")
	assert.Contains(t, out, "TEL;TYPE=CELL;TYPE=VOICE:+1 555 9")
	// The same number as a work number is the one the card had.
	assert.Contains(t, out, "TEL;TYPE=WORK;TYPE=FAX:+1 555 1")
	assert.Contains(t, out, "ADR;TYPE=HOME:;;Main St 1;Hamburg;BE;10115;Germany")
	assert.Contains(t, out, "ORG:Acme;Sales\r\n")
}

// A plain card needs nothing kept, so a contact's stored extras stay as small as before.
func TestVCardPlainCardKeepsNoOriginals(t *testing.T) {
	card := decodeCard(t,
		"UID:u1", "FN:Ann Lee", "N:Lee;Ann;;;",
		"EMAIL;TYPE=INTERNET,HOME:ann@example.com", "TEL;TYPE=CELL,VOICE:+1 555 2", "TEL;TYPE=WORK:+1 555 3",
		"ADR;TYPE=HOME:;;Main St 1;Berlin;BE;10115;Germany", "ORG:Acme;Research", "URL:https://example.com",
	)
	contact, _, _, _ := VCardToContact(card, nil)
	assert.Empty(t, contact.VCardExtra)
}

// Other clients list categories in one property, in several, or both.
func TestVCardReadsEveryCategoriesProperty(t *testing.T) {
	card := decodeCard(t, "UID:u1", "FN:Ann Lee", "N:Lee;Ann;;;", "CATEGORIES:Friends,Family", "CATEGORIES:Work", "CATEGORIES:friends , Family")
	contact, _, _, _ := VCardToContact(card, nil)
	assert.Equal(t, []string{"Friends", "Family", "Work", "friends"}, contact.Circles)

	// Meerkat's own card, with its escaped commas, reads back as the same circles.
	back, _, _, _ := VCardToContact(decodeCard(t, "UID:u1", "FN:Ann Lee", "N:Lee;Ann;;;", `CATEGORIES:Friends\,Family`), nil)
	assert.Equal(t, []string{"Friends", "Family"}, back.Circles)
}
