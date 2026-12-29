package carddav

import (
	"meerkat/models"
	"net/url"
	"regexp"
	"strings"

	"github.com/emersion/go-vcard"
)

// uriSchemeRe matches the scheme that starts a URI (RFC 3986, section 3.1).
var uriSchemeRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// appleIMPPScheme is the scheme Apple gives an IMPP of a service that has none of its own.
const appleIMPPScheme = "x-apple"

// imppSchemes maps a messaging service, in lower case, to the URI scheme of its handles.
var imppSchemes = map[string]string{
	"aim":        "aim",
	"icq":        "aim",
	"skype":      "skype",
	"jabber":     "xmpp",
	"xmpp":       "xmpp",
	"googletalk": "xmpp",
	"msn":        "msnim",
	"yahoo":      "ymsgr",
	"sip":        "sip",
	"matrix":     "matrix",
	"irc":        "irc",
}

// imppScheme is the URI scheme for a handle of the service.
func imppScheme(service string) string {
	if scheme := imppSchemes[strings.ToLower(strings.TrimSpace(service))]; scheme != "" {
		return scheme
	}
	return appleIMPPScheme
}

// imppOf reads one IMPP property. Its value is a URI (RFC 4770): the scheme is
// taken off where it only repeats the service, so that the contact holds the
// handle. The service is X-SERVICE-TYPE, else a TYPE that names one (HOME, WORK
// and the like name none), else the scheme.
func imppOf(field *vcard.Field) models.ContactIMPP {
	value := strings.TrimSpace(field.Value)
	service := strings.TrimSpace(field.Params.Get("X-SERVICE-TYPE"))
	if service == "" {
		for _, t := range typeParamTokens(field) {
			switch t {
			case "PREF", "HOME", "WORK", "OTHER", "PERSONAL", "BUSINESS", "MOBILE":
				continue
			}
			service = strings.ToLower(t)
			break
		}
	}

	scheme := strings.ToLower(strings.TrimSuffix(uriSchemeRe.FindString(value), ":"))
	rest := value[min(len(scheme)+1, len(value)):]
	switch {
	case scheme == "" || strings.HasPrefix(rest, "//"):
		// A bare handle, or a web address (https://t.me/ada), which is kept whole.
	case service == "" && scheme != appleIMPPScheme:
		service, value = scheme, rest
	case scheme == appleIMPPScheme || scheme == imppScheme(service):
		value = rest
	}
	if scheme == appleIMPPScheme {
		if decoded, err := url.PathUnescape(value); err == nil {
			value = decoded
		}
	}
	return models.ContactIMPP{Type: service, Value: value}
}

// plainIMPP is the property ContactToVCard writes for a handle on its own.
func plainIMPP(im models.ContactIMPP) *vcard.Field {
	value := im.Value
	if !uriSchemeRe.MatchString(value) {
		scheme := imppScheme(im.Type)
		if scheme == appleIMPPScheme {
			value = url.PathEscape(value)
		}
		value = scheme + ":" + value
	}
	field := &vcard.Field{Value: value, Params: vcard.Params{}}
	if im.Type != "" {
		field.Params["X-SERVICE-TYPE"] = []string{im.Type}
	}
	return field
}

// sameProperty reports whether two properties have the same value and parameters,
// whatever the case of the parameter values.
func sameProperty(a, b *vcard.Field) bool {
	if a.Value != b.Value || len(a.Params) != len(b.Params) {
		return false
	}
	for name, values := range a.Params {
		if !strings.EqualFold(strings.Join(values, ","), strings.Join(b.Params[name], ",")) {
			return false
		}
	}
	return true
}

// addIMPPs writes the contact's messaging handles. One that is still what the card
// had is written back as it came (see keepIMPPOriginals).
func addIMPPs(card vcard.Card, impps []models.ContactIMPP, originals originals) {
	for _, im := range impps {
		if im.Value == "" {
			continue
		}
		if original := originals.take(vcard.FieldIMPP, func(o vcard.Field) bool { return imppOf(&o) == im }); original != nil {
			card.Add(vcard.FieldIMPP, original)
			continue
		}
		card.Add(vcard.FieldIMPP, plainIMPP(im))
	}
}

// keepIMPPOriginals adds to out the card's IMPP properties that ContactToVCard
// would write differently, with all their parameters.
func keepIMPPOriginals(card vcard.Card, out map[string][]vcard.Field) {
	for _, field := range card[vcard.FieldIMPP] {
		im := imppOf(field)
		if im.Value == "" || sameProperty(field, plainIMPP(im)) {
			continue
		}
		out[vcard.FieldIMPP] = append(out[vcard.FieldIMPP], vcard.Field{Value: field.Value, Params: field.Params})
	}
}

// phoneValue is the number of a TEL property. A vCard 4.0 gives it as a URI
// (TEL;VALUE=uri:tel:+1-555-0100), whose scheme is no part of the number.
func phoneValue(field *vcard.Field) string {
	value := strings.TrimSpace(field.Value)
	if len(value) > 4 && strings.EqualFold(value[:4], "tel:") {
		value = strings.TrimSpace(value[4:])
	}
	return value
}

// repeatedFields are the properties with one column each that a card may still
// carry several times: a second organization, a title in another language.
var repeatedFields = []string{vcard.FieldOrganization, vcard.FieldTitle, vcard.FieldRole, vcard.FieldNickname}

// furtherOf returns every instance after the first of the repeatedFields. The
// first is the one read into the contact's column.
func furtherOf(card vcard.Card) map[string][]vcard.Field {
	out := map[string][]vcard.Field{}
	for _, name := range repeatedFields {
		for i, f := range card[name] {
			if i > 0 && f.Value != "" {
				out[name] = append(out[name], vcard.Field{Value: f.Value, Params: f.Params, Group: f.Group})
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// IsGroupCard reports whether the card is a group of contacts and not a contact:
// KIND:group in a vCard 4.0, X-ADDRESSBOOKSERVER-KIND:group from Apple.
func IsGroupCard(card vcard.Card) bool {
	for _, name := range []string{vcard.FieldKind, "X-ADDRESSBOOKSERVER-KIND"} {
		if strings.EqualFold(strings.TrimSpace(card.Value(name)), "group") {
			return true
		}
	}
	return false
}
