package carddav

import (
	"meerkat/models"
	"strings"

	"github.com/emersion/go-vcard"
)

// fieldShowAs is Apple's marker for a card that stands for a company.
const fieldShowAs = "X-ABSHOWAS"

// cardNames are the name columns of a contact.
type cardNames struct{ first, last, middle, prefix, suffix string }

func namesOfContact(contact *models.Contact) cardNames {
	return cardNames{contact.Firstname, contact.Lastname, contact.MiddleName, contact.Prefix, contact.Suffix}
}

// isOrganizationCard reports whether the card stands for a company and not a person.
func isOrganizationCard(card vcard.Card) bool {
	return strings.EqualFold(strings.TrimSpace(card.Value(fieldShowAs)), "COMPANY") ||
		strings.EqualFold(strings.TrimSpace(card.Value(vcard.FieldKind)), "org")
}

// namesOf reads the name columns from a card. N is preferred. A card with an empty
// N is a company, or comes from a client that only fills FN: its name is then the
// FN, the organization, the nickname or the first email address, in this order.
// A company's name is kept whole in the first name; a person's FN is split at its
// first space. The result is empty only when the card has none of these.
func namesOf(card vcard.Card) cardNames {
	if n := card.Get(vcard.FieldName); n != nil {
		comps := splitComponents(n.Value)
		part := func(i int) string { return strings.TrimSpace(component(comps, i)) }
		if names := (cardNames{last: part(0), first: part(1), middle: part(2), prefix: part(3), suffix: part(4)}); names != (cardNames{}) {
			return names
		}
	}

	fn := strings.TrimSpace(card.Value(vcard.FieldFormattedName))
	org := strings.TrimSpace(component(splitComponents(card.Value(vcard.FieldOrganization)), 0))
	if fn != "" {
		if isOrganizationCard(card) || fn == org {
			return cardNames{first: fn}
		}
		first, last, _ := strings.Cut(fn, " ")
		return cardNames{first: first, last: strings.TrimSpace(last)}
	}
	for _, name := range []string{org, strings.TrimSpace(card.Value(vcard.FieldNickname)), strings.TrimSpace(card.Value(vcard.FieldEmail))} {
		if name != "" {
			return cardNames{first: name}
		}
	}
	return cardNames{}
}

// writtenNames are the N and FN that ContactToVCard writes from the name columns alone.
func writtenNames(contact *models.Contact) (n, fn string) {
	parts := []string{contact.Lastname, contact.Firstname, contact.MiddleName, contact.Prefix, contact.Suffix}
	for i := range parts {
		parts[i] = escapeComponent(strings.TrimSpace(parts[i]))
	}
	fn = strings.TrimSpace(contact.Firstname + " " + contact.Lastname)
	if fn == "" {
		fn = contact.Nickname
	}
	if fn == "" {
		fn = contact.Organization
	}
	if fn == "" {
		fn = "Unknown"
	}
	return strings.Join(parts, ";"), fn
}

// addNames writes N and FN. A card whose N and FN say more than the name columns
// (a company's empty N, an FN in the client's own wording) gets them back as they
// came for as long as the contact still has the name read from them.
func addNames(card vcard.Card, contact *models.Contact, stored VCardExtra, originals originals) {
	n, fn := writtenNames(contact)

	origN := originals.take(vcard.FieldName, func(vcard.Field) bool { return true })
	origFN := originals.take(vcard.FieldFormattedName, func(vcard.Field) bool { return true })
	if origN != nil || origFN != nil {
		// What the card these came from would be read as today.
		probe := vcard.Card{}
		for _, name := range []string{fieldShowAs, vcard.FieldKind} {
			for _, f := range stored.Properties[name] {
				probe.Add(name, &f)
			}
		}
		if origN != nil {
			probe.SetValue(vcard.FieldName, origN.Value)
		}
		if origFN != nil {
			probe.SetValue(vcard.FieldFormattedName, origFN.Value)
		}
		if contact.Organization != "" {
			probe.SetValue(vcard.FieldOrganization, escapeComponent(contact.Organization))
		}
		want := namesOfContact(contact)
		for _, p := range []*string{&want.first, &want.last, &want.middle, &want.prefix, &want.suffix} {
			*p = strings.TrimSpace(*p)
		}
		if namesOf(probe) == want {
			if origN != nil {
				n = origN.Value
			}
			if origFN != nil {
				fn = origFN.Value
			}
		}
	}

	card.SetValue(vcard.FieldFormattedName, fn)
	card.SetValue(vcard.FieldName, n)
}

// keepNameOriginals adds the card's N and FN to out when they are not what
// ContactToVCard would write for the contact read from the card.
func keepNameOriginals(card vcard.Card, out map[string][]vcard.Field) {
	names := namesOf(card)
	n, fn := writtenNames(&models.Contact{
		Firstname: names.first, Lastname: names.last, MiddleName: names.middle, Prefix: names.prefix, Suffix: names.suffix,
		Nickname:     strings.TrimSpace(card.Value(vcard.FieldNickname)),
		Organization: strings.TrimSpace(component(splitComponents(card.Value(vcard.FieldOrganization)), 0)),
	})
	cardN, cardFN := card.Get(vcard.FieldName), card.Get(vcard.FieldFormattedName)

	sameN := cardN == nil
	if cardN != nil {
		// As written: five components, each trimmed.
		comps := splitComponents(cardN.Value)
		parts := make([]string, 5)
		for i := range parts {
			parts[i] = escapeComponent(strings.TrimSpace(component(comps, i)))
		}
		sameN = len(comps) <= 5 && strings.Join(parts, ";") == n
	}
	sameFN := cardFN == nil || strings.TrimSpace(cardFN.Value) == fn
	if sameN && sameFN {
		return
	}
	if cardN != nil {
		out[vcard.FieldName] = []vcard.Field{{Value: cardN.Value}}
	}
	if cardFN != nil && strings.TrimSpace(cardFN.Value) != "" {
		out[vcard.FieldFormattedName] = []vcard.Field{{Value: cardFN.Value}}
	}
}
