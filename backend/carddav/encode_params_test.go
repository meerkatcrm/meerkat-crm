package carddav

import (
	"bytes"
	"strings"
	"testing"

	"github.com/emersion/go-vcard"

	"meerkat/models"
)

func TestQuoteParamValue(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"WORK", "WORK"},
		{"my service", "my service"},
		{"a:b", `"a:b"`},
		{"a;b", `"a;b"`},
		{`say "hi"`, "say 'hi'"},
		{`a:"b"`, `"a:'b'"`},
		{"a\r\nb", "a  b"},
		{"a,b", `"a;b"`},
		{"a,b:c", `"a;b:c"`},
		{`"a:b"`, `"a:b"`}, // quoted already
		{"", ""},
	} {
		if got := quoteParamValue(tc.in); got != tc.want {
			t.Errorf("quoteParamValue(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if again := quoteParamValue(tc.want); again != tc.want {
			t.Errorf("quoteParamValue(%q) a second time = %q", tc.want, again)
		}
	}
}

func TestQuoteParamsLeavesSharedParamsAlone(t *testing.T) {
	shared := vcard.Params{"X-SERVICE-TYPE": {"a:b"}, "TYPE": {"HOME"}}
	card := vcard.Card{}
	card.Add(vcard.FieldIMPP, &vcard.Field{Value: "x-apple:me", Params: shared})

	QuoteParams(card)

	if got := shared.Get("X-SERVICE-TYPE"); got != "a:b" {
		t.Errorf("the original's parameter was changed to %q", got)
	}
	if got := card.Get(vcard.FieldIMPP).Params.Get("X-SERVICE-TYPE"); got != `"a:b"` {
		t.Errorf("the card's parameter is %q", got)
	}
}

// A type with a colon, a semicolon or a comma in it comes back as one value, with
// its property.
func TestContactToVCardParamsSurviveEncoding(t *testing.T) {
	contact := &models.Contact{
		Firstname:      "Mira",
		SocialProfiles: []models.ContactSocialProfile{{Type: "my:net;work,x", Value: "https://example.com/mira"}},
	}
	var buf bytes.Buffer
	if err := EncodeCard(&buf, ContactToVCard(contact, "")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `TYPE="MY:NET;WORK;X"`) {
		t.Errorf("the type is not quoted:\n%s", buf.String())
	}

	decoded, err := vcard.NewDecoder(&buf).Decode()
	if err != nil {
		t.Fatal(err)
	}
	field := decoded.Get(fieldXSocialProfile)
	if field == nil {
		t.Fatalf("no %s in the decoded card", fieldXSocialProfile)
	}
	if got := field.Params.Get(vcard.ParamType); got != "MY:NET;WORK;X" {
		t.Errorf("TYPE read back as %q", got)
	}
	if field.Value != "https://example.com/mira" {
		t.Errorf("value read back as %q", field.Value)
	}
}
