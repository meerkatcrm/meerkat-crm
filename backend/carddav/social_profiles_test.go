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

func contactOfCard(t *testing.T, lines ...string) *models.Contact {
	t.Helper()
	text := "BEGIN:VCARD\r\nVERSION:3.0\r\nFN:Ada Example\r\nN:Example;Ada;;;\r\n" +
		strings.Join(lines, "\r\n") + "\r\nEND:VCARD\r\n"
	card, err := vcard.NewDecoder(strings.NewReader(text)).Decode()
	require.NoError(t, err)
	contact, _, _, _ := VCardToContact(card, nil)
	return contact
}

// socialLines are the profile lines of the card served for the contact, in order.
func socialLines(t *testing.T, contact *models.Contact) []string {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, vcard.NewEncoder(&buf).Encode(ContactToVCard(contact, "")))
	var lines []string
	for _, line := range strings.Split(buf.String(), "\r\n") {
		if strings.Contains(line, "SOCIALPROFILE") {
			lines = append(lines, line)
		}
	}
	return lines
}

// The card of issue 443: Nextcloud names the service in an inline TYPE.
func TestSocialProfiles_Nextcloud(t *testing.T) {
	contact := contactOfCard(t,
		"URL:https://example.org/",
		"X-SOCIALPROFILE;TYPE=LINKEDIN:https://www.linkedin.com/in/example-person/",
		"X-SOCIALPROFILE;TYPE=GITHUB:https://github.com/example-person",
	)
	assert.Equal(t, []models.ContactSocialProfile{
		{Type: "linkedin", Value: "https://www.linkedin.com/in/example-person/"},
		{Type: "github", Value: "https://github.com/example-person"},
	}, contact.SocialProfiles)
	assert.Equal(t, []models.ContactURL{{Value: "https://example.org/"}}, contact.URLs)
	assert.NotContains(t, contact.VCardExtra, `"properties"`, "a mapped property is not kept as an unknown one")

	// The card had no account name, so it gets none: a sync writes nothing back.

	assert.Equal(t, []string{
		"X-SOCIALPROFILE;TYPE=LINKEDIN:https://www.linkedin.com/in/example-person/",
		"X-SOCIALPROFILE;TYPE=GITHUB:https://github.com/example-person",
	}, socialLines(t, contact))
}

func TestSocialProfiles_OtherForms(t *testing.T) {
	contact := contactOfCard(t,
		"X-SOCIALPROFILE;type=twitter;x-user=ada:",
		"X-SOCIALPROFILE;TYPE=pref;TYPE=mastodon:https://example.social/@ada",
		"X-SOCIALPROFILE:https://example.net/ada",
		"X-SOCIALPROFILE;TYPE=facebook:",
		"SOCIALPROFILE;SERVICE-TYPE=Mastodon:https://example.social/@ada2",
	)
	assert.Equal(t, []models.ContactSocialProfile{
		{Type: "twitter", Value: "ada"},
		{Type: "mastodon", Value: "https://example.social/@ada"},
		{Type: "", Value: "https://example.net/ada"},
		{Type: "mastodon", Value: "https://example.social/@ada2"},
	}, contact.SocialProfiles)

	// What a profile's two columns cannot hold comes back as the card had it.
	// (The encoder writes the properties in the order of their names.)
	assert.Equal(t, []string{
		"SOCIALPROFILE;SERVICE-TYPE=Mastodon:https://example.social/@ada2",
		"X-SOCIALPROFILE;TYPE=twitter;X-USER=ada:",
		"X-SOCIALPROFILE;TYPE=pref;TYPE=mastodon:https://example.social/@ada",
		"X-SOCIALPROFILE:https://example.net/ada",
	}, socialLines(t, contact))
}

// An edit in Meerkat is what the card says next: the changed profile is written
// plainly, the untouched one as it came, the removed one not at all.
func TestSocialProfiles_EditedInMeerkat(t *testing.T) {
	contact := contactOfCard(t,
		"X-SOCIALPROFILE;type=twitter;x-user=ada:",
		"X-SOCIALPROFILE;TYPE=pref;TYPE=mastodon:https://example.social/@ada",
		"X-SOCIALPROFILE;TYPE=GITHUB:https://github.com/old",
	)
	contact.SocialProfiles = []models.ContactSocialProfile{
		{Type: "twitter", Value: "ada"},
		{Type: "mastodon", Value: "https://example.social/@ada-moved"},
		{Type: "LinkedIn", Value: "https://www.linkedin.com/in/ada/"},
		{Type: "", Value: " "},
	}
	assert.Equal(t, []string{
		"X-SOCIALPROFILE;TYPE=twitter;X-USER=ada:",
		"X-SOCIALPROFILE;TYPE=MASTODON;X-USER=ada-moved:https://example.social/@ada-moved",
		"X-SOCIALPROFILE;TYPE=LINKEDIN;X-USER=ada:https://www.linkedin.com/in/ada/",
	}, socialLines(t, contact))
}

// A PUT replaces the card: a profile the client removed is gone, and a row that still
// has the property in vcard_extra (from before it had a column) does not serve it twice.
func TestSocialProfiles_ReplacedByTheCard(t *testing.T) {
	existing := &models.Contact{
		SocialProfiles: []models.ContactSocialProfile{{Type: "github", Value: "https://github.com/old"}},
		VCardExtra:     `{"properties":{"X-SOCIALPROFILE":[{"Value":"https://github.com/old","Params":{"TYPE":["GITHUB"]}}]}}`,
	}
	assert.Equal(t, []string{"X-SOCIALPROFILE;TYPE=GITHUB;X-USER=old:https://github.com/old"}, socialLines(t, existing))

	card, err := vcard.NewDecoder(strings.NewReader("BEGIN:VCARD\r\nVERSION:3.0\r\nFN:Ada Example\r\nN:Example;Ada;;;\r\nEND:VCARD\r\n")).Decode()
	require.NoError(t, err)
	updated, _, _, _ := VCardToContact(card, existing)
	assert.Empty(t, updated.SocialProfiles)
	assert.Empty(t, socialLines(t, updated))
}

// Apple Contacts shows a profile's account name, not its URL: without one, a
// service it does not know shows as an empty line.
func TestSocialProfiles_AccountNameForApple(t *testing.T) {
	for value, want := range map[string]string{
		"https://example.social/@ada":       "ada",
		"https://www.linkedin.com/in/ada/":  "ada",
		"https://example.net/ada?tab=1#top": "ada",
		"https://example.net":               "example.net",
		"ada":                               "ada",
		"@ada":                              "ada",
		"https://example.net/a;b":           "",
		"ada, the first":                    "",
	} {
		assert.Equal(t, want, socialUser(value), value)
	}

	// A card that Meerkat wrote comes back the same and leaves nothing to keep.
	contact := contactOfCard(t, "X-SOCIALPROFILE;TYPE=MASTODON;X-USER=ada:https://example.social/@ada")
	assert.Empty(t, contact.VCardExtra)
	assert.Equal(t, []string{"X-SOCIALPROFILE;TYPE=MASTODON;X-USER=ada:https://example.social/@ada"}, socialLines(t, contact))
}
