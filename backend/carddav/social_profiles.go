package carddav

import (
	"meerkat/models"
	"strings"

	"github.com/emersion/go-vcard"
)

// The vCard properties that hold a social network profile. X-SOCIALPROFILE is what
// Nextcloud and Apple write in a vCard 3.0, and what ContactToVCard writes;
// SOCIALPROFILE is its vCard 4.0 form (RFC 9554, section 3.5).
const (
	fieldXSocialProfile = "X-SOCIALPROFILE"
	fieldSocialProfile  = "SOCIALPROFILE"
)

var socialProfileFields = []string{fieldXSocialProfile, fieldSocialProfile}

// socialProfilesOf reads the card's social network profiles.
func socialProfilesOf(card vcard.Card) []models.ContactSocialProfile {
	var profiles []models.ContactSocialProfile
	for _, name := range socialProfileFields {
		for _, field := range card[name] {
			if profile := socialProfileOf(field); profile.Value != "" {
				profiles = append(profiles, profile)
			}
		}
	}
	return profiles
}

// socialProfileOf reads one property. The service is SERVICE-TYPE in a vCard 4.0
// (RFC 9554) and TYPE in the X-SOCIALPROFILE of Nextcloud and Apple, where a TYPE
// may also carry PREF, HOME or WORK, which name no service. Apple may give only the
// user name: X-SOCIALPROFILE;type=twitter;x-user=ada:
func socialProfileOf(field *vcard.Field) models.ContactSocialProfile {
	value := strings.TrimSpace(field.Value)
	if value == "" {
		value = strings.TrimSpace(field.Params.Get("X-USER"))
	}
	service := strings.TrimSpace(field.Params.Get("SERVICE-TYPE"))
	if service == "" {
		for _, t := range typeParamTokens(field) {
			switch t {
			case "", "PREF", "HOME", "WORK", "OTHER":
				continue
			}
			service = t
			break
		}
	}
	return models.ContactSocialProfile{Type: models.SocialService(service), Value: value}
}

// paramUser is Apple's parameter for the account name of a profile. Apple Contacts
// shows it as the profile's value; for a service it does not know, it shows nothing
// without it.
const paramUser = "X-USER"

// plainSocialProfile is the property ContactToVCard writes for a profile on its own.
func plainSocialProfile(profile models.ContactSocialProfile) *vcard.Field {
	field := &vcard.Field{Value: profile.Value, Params: vcard.Params{}}
	if profile.Type != "" {
		field.Params[vcard.ParamType] = []string{strings.ToUpper(profile.Type)}
	}
	if user := socialUser(profile.Value); user != "" {
		field.Params[paramUser] = []string{user}
	}
	return field
}

// socialUser is the account name in a profile's value: the last part of a URL's
// path without a leading @, the host of a URL without a path, else the value. It is
// empty when the name could not stand in a parameter as it is.
func socialUser(value string) string {
	user := value
	if _, rest, isURL := strings.Cut(value, "://"); isURL {
		rest, _, _ = strings.Cut(rest, "?")
		rest, _, _ = strings.Cut(rest, "#")
		parts := strings.Split(strings.Trim(rest, "/"), "/")
		user = parts[len(parts)-1]
	}
	user = strings.TrimPrefix(user, "@")
	if user == "" || strings.ContainsAny(user, "\";:,\n\r") {
		return ""
	}
	return user
}

// addSocialProfiles writes the contact's profiles. One that is still what the card
// had is written back as it came, under the name and with the parameters it came
// with (see keepSocialProfileOriginals).
func addSocialProfiles(card vcard.Card, profiles []models.ContactSocialProfile, originals originals) {
	for _, profile := range profiles {
		profile.Type, profile.Value = models.SocialService(profile.Type), strings.TrimSpace(profile.Value)
		if profile.Value == "" {
			continue
		}
		written := false
		for _, name := range socialProfileFields {
			if original := originals.take(name, func(o vcard.Field) bool { return socialProfileOf(&o) == profile }); original != nil {
				card.Add(name, original)
				written = true
				break
			}
		}
		if !written {
			card.Add(fieldXSocialProfile, plainSocialProfile(profile))
		}
	}
}

// keepSocialProfileOriginals adds to out the card's profile properties that say
// more than a profile's two columns hold: the vCard 4.0 name, Apple's x-user, a
// PREF. They keep all their parameters, since those are what would be lost.
func keepSocialProfileOriginals(card vcard.Card, out map[string][]vcard.Field) {
	for _, name := range socialProfileFields {
		for _, field := range card[name] {
			profile := socialProfileOf(field)
			if profile.Value == "" {
				continue
			}
			plain := plainSocialProfile(profile)
			same := name == fieldXSocialProfile && field.Value == plain.Value && len(field.Params) == len(plain.Params) &&
				strings.EqualFold(strings.Join(field.Params[vcard.ParamType], ","), strings.Join(plain.Params[vcard.ParamType], ",")) &&
				field.Params.Get(paramUser) == plain.Params.Get(paramUser)
			if !same {
				out[name] = append(out[name], vcard.Field{Value: field.Value, Params: field.Params})
			}
		}
	}
}
