package carddav

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"meerkat/httputil"
	"meerkat/logger"
	"meerkat/models"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/emersion/go-vcard"
	"github.com/google/uuid"
	"github.com/nfnt/resize"
	"golang.org/x/image/webp"
	"gorm.io/gorm"
)

// for unmapped vCard properties
type VCardExtra struct {
	Properties map[string][]vcard.Field `json:"properties,omitempty"`
	// Originals holds the card's own N, FN, EMAIL, TEL, ADR, URL, IMPP, BDAY, ORG and social profile properties where
	// they say more than the contact's columns can hold: a second TYPE (WORK and
	// FAX), PREF, a post office box, a third organizational unit. ContactToVCard
	// writes such a property back as it came for as long as the contact's value
	// still is the one read from it, so a two-way sync does not strip the detail
	// from the address book it came from. See keepOriginals.
	Originals map[string][]vcard.Field `json:"originals,omitempty"`
	// Further holds every ORG, TITLE, ROLE and NICKNAME of the card after its first,
	// which is the one in the contact's column. They are written back behind it.
	Further map[string][]vcard.Field `json:"further,omitempty"`
	// Href is the name of the resource a CardDAV client stored the card under,
	// where that is not the card's UID. See Backend.PutAddressObject.
	Href string `json:"href,omitempty"`
}

// storedExtra reads the contact's VCardExtra.
func storedExtra(contact *models.Contact) VCardExtra {
	var stored VCardExtra
	if contact != nil && contact.VCardExtra != "" {
		_ = json.Unmarshal([]byte(contact.VCardExtra), &stored)
	}
	return stored
}

// setHref records the name a CardDAV client stored the contact's card under.
func setHref(contact *models.Contact, href string) {
	stored := storedExtra(contact)
	stored.Href = href
	extraJSON, _ := json.Marshal(stored)
	contact.VCardExtra = string(extraJSON)
}

// ResourceName is the last part of the contact's CardDAV path, without ".vcf":
// the name a client gave it, else its vCard UID, else its ID.
func ResourceName(contact *models.Contact) string {
	if href := storedExtra(contact).Href; href != "" {
		return href
	}
	if contact.VCardUID != "" {
		return contact.VCardUID
	}
	return fmt.Sprintf("%d", contact.ID)
}

// SyncsTypedPhones reports whether the user asked CardDAV for numbers as typed. db must
// not be the outer handle of an open transaction: it would wait for its own connection.
func SyncsTypedPhones(db *gorm.DB, userID uint) bool {
	var user models.User
	err := db.Session(&gorm.Session{NewDB: true}).Select("phone_sync_typed").
		Where("id = ?", userID).Limit(1).Find(&user).Error
	if err != nil {
		logger.Error().Err(err).Uint("user_id", userID).Msg("read phone sync setting")
	}
	return user.PhoneSyncTyped
}

// SyncCard is the card CardDAV sends: ContactToVCard, with the numbers as typed if asked.
func SyncCard(contact *models.Contact, photoDir string, typedPhones bool) vcard.Card {
	if typedPhones {
		typed := *contact
		typed.Phones = slices.Clone(contact.Phones)
		for i, p := range typed.Phones {
			if p.Typed != "" {
				typed.Phones[i].Value = p.Typed
			}
		}
		contact = &typed
	}
	return ContactToVCard(contact, photoDir)
}

// ContactToVCard converts a Contact to a vCard 3.0 card.
func ContactToVCard(contact *models.Contact, photoDir string) vcard.Card {
	card := make(vcard.Card)

	// Required: VERSION - use 3.0 for iOS compatibility
	card.SetValue(vcard.FieldVersion, "3.0")

	// UID - use VCardUID if set, otherwise generate a new one
	uid := contact.VCardUID
	if uid == "" {
		uid = generateUID()
	}
	card.SetValue(vcard.FieldUID, uid)

	// REV - when this contact was last modified, per Meerkat. Always derived
	// from UpdatedAt rather than preserved from the incoming card: a REV that
	// arrived with an import describes some other client's edit, and re-emitting
	// it would understate every local change made since, letting peers discard
	// our edits as older. Contacts that have never been persisted have no
	// meaningful revision, so REV is omitted rather than invented.
	//
	// VCard v3 compliant since Apple is still relying on that
	if !contact.UpdatedAt.IsZero() {
		card.SetValue(vcard.FieldRevision, contact.UpdatedAt.UTC().Format(time.RFC3339))
	}

	stored := storedExtra(contact)
	originals := newOriginals(stored.Originals)

	// Apple-style custom labels (X-ABLabel) are emitted in their own property
	// group (item1, item2, ...). Allocate group names lazily as needed, passing
	// over those of the properties restored from VCardExtra below, the unmapped
	// ones and the repeated ones: a label in one of their groups would name
	// their property too.
	usedGroups := map[string]bool{}
	for _, kept := range []map[string][]vcard.Field{stored.Properties, stored.Further} {
		for _, fields := range kept {
			for _, f := range fields {
				usedGroups[strings.ToLower(f.Group)] = true
			}
		}
	}
	groupCounter := 0
	nextGroup := func() string {
		for {
			groupCounter++
			if group := fmt.Sprintf("item%d", groupCounter); !usedGroups[group] {
				return group
			}
		}
	}
	// further writes the card's other instances of a property behind the column's.
	further := func(name string) {
		for _, f := range stored.Further[name] {
			card.Add(name, &f)
		}
	}

	// FN (formatted name, required) and N (structured name):
	// FamilyName;GivenName;AdditionalName;HonorificPrefix;HonorificSuffix
	addNames(card, contact, stored, originals)

	// NICKNAME
	if contact.Nickname != "" {
		card.SetValue(vcard.FieldNickname, contact.Nickname)
		further(vcard.FieldNickname)
	}

	// EMAIL - emit every entry; fall back to the legacy scalar if the array is empty
	emails := contact.Emails
	if len(emails) == 0 && contact.Email != "" {
		emails = []models.ContactEmail{{Type: "home", Value: contact.Email}}
	}
	for _, e := range emails {
		if e.Value == "" {
			continue
		}
		// EMAIL always carries INTERNET (vCard 3.0) regardless of label.
		addValueField(card, vcard.FieldEmail, e.Value, e.Type, nextGroup, originals, "INTERNET")
	}

	// TEL (phone) - emit every entry; fall back to the legacy scalar if the array is empty
	phones := contact.Phones
	if len(phones) == 0 && contact.Phone != "" {
		phones = []models.ContactPhone{{Type: "cell", Value: contact.Phone}}
	}
	for _, p := range phones {
		if p.Value == "" {
			continue
		}
		// The card the number was read from may hold the text it was derived from.
		original := originals.take(vcard.FieldTelephone, func(f vcard.Field) bool {
			return (f.Value == p.Value || f.Value == p.Typed) && sameType(typeFromField(&f), p.Type)
		})
		addWithOriginal(card, vcard.FieldTelephone, &vcard.Field{Value: p.Value}, p.Type, nextGroup, original)
	}

	// ADR (address) - structured: POBox;Extended;Street;Locality;Region;Postal;Country
	addresses := contact.Addresses
	if len(addresses) == 0 && contact.Address != "" {
		addresses = []models.ContactAddress{{Type: "home", Street: contact.Address}}
	}
	for _, a := range addresses {
		if isEmptyAddress(a) {
			continue
		}
		// ADR components: POBox;Extended;Street;Locality;Region;Postal;Country
		comps := []string{"", "", a.Street, a.City, a.Region, a.Postal, a.Country}
		// The card this address was read from may have had a post office box and
		// an extended address, which the street column holds joined or not at all.
		original := originals.take(vcard.FieldAddress, func(o vcard.Field) bool {
			return sameType(typeFromField(&o), a.Type) && sameAddress(addressFromField(&o, ""), a)
		})
		if original != nil {
			comps = splitComponents(original.Value)
		}
		for i := range comps {
			comps[i] = escapeComponent(comps[i])
		}
		field := &vcard.Field{Value: strings.Join(comps, ";")}
		addWithOriginal(card, vcard.FieldAddress, field, a.Type, nextGroup, original)
	}

	// URL (websites)
	for _, u := range contact.URLs {
		if u.Value == "" {
			continue
		}
		addValueField(card, vcard.FieldURL, u.Value, u.Type, nextGroup, originals)
	}

	// IMPP (instant messaging handles): a URI, with the service in X-SERVICE-TYPE
	addIMPPs(card, contact.IMPPs, originals)

	// X-SOCIALPROFILE (social network profiles)
	addSocialProfiles(card, contact.SocialProfiles, originals)

	// BDAY. vCard 3.0 has no yearless date, and iOS misreads the 4.0 form
	// "--MM-DD" in a 3.0 card as a date in year 2 and writes that back. A yearless
	// birthday is therefore served the way Apple writes it, in the placeholder year
	// 1604 with X-APPLE-OMIT-YEAR. That is a valid 3.0 date for every client, and
	// one that ignores the parameter still round-trips: 1604 is read back as "no
	// year" (see normalizeBirthday).
	// A stored date on a day that does not exist is left out: clients refuse or misread it.
	switch md, yearless := strings.CutPrefix(contact.Birthday, "--"); {
	case contact.Birthday == "":
		// A birthday the card gave as a year, or a year and month, has no column.
		// It goes back as it came until the contact gets a birthday of its own.
		if original := originals.take(vcard.FieldBirthday, func(vcard.Field) bool { return true }); original != nil {
			card.Set(vcard.FieldBirthday, original)
		}
	case !models.IsBirthday(contact.Birthday):
	case yearless:
		card.Set(vcard.FieldBirthday, &vcard.Field{
			Value:  appleOmitYear + "-" + md,
			Params: vcard.Params{"X-APPLE-OMIT-YEAR": {appleOmitYear}},
		})
	default:
		card.SetValue(vcard.FieldBirthday, contact.Birthday)
	}

	// DEATHDATE (RFC 6474). Export only: the common clients have no field for it and
	// drop it on save, so a card without it says nothing about the contact.
	// As for BDAY, not one on a day that does not exist.
	if contact.IsDeceased && models.IsBirthday(contact.DeceasedDate) {
		card.SetValue(fieldDeathDate, contact.DeceasedDate)
	}

	// GENDER is vCard 4.0; 3.0 clients ignore it. Without
	// it a two-way sync would strip the value from the remote on the next push.
	if contact.Gender != "" {
		card.SetGender(mapGenderToVCard(contact.Gender))
	}

	// PRONOUNS (RFC 9554), carried for the same reason.
	if contact.Pronouns != "" {
		card.SetValue(fieldPronouns, contact.Pronouns)
	}

	// NOTE. One property: clients show a single notes box.
	if contact.Note != "" {
		card.SetValue(vcard.FieldNote, contact.Note)
	}

	// The go-vcard encoder escapes commas in a field value. Emitting a
	// comma-joined list as one field therefore turns several categories into
	// one literal category. One property per category keeps the list intact.
	for _, circle := range contact.Circles {
		if circle = strings.TrimSpace(circle); circle != "" {
			card.AddValue(vcard.FieldCategories, circle)
		}
	}

	// ORG (organization;department). Prefer the dedicated field; fall back to the
	// legacy WorkInformation so already-synced data is unaffected.
	org := contact.Organization
	if org == "" {
		org = contact.WorkInformation
	}
	if org != "" || contact.Department != "" {
		comps := []string{escapeComponent(org)}
		if contact.Department != "" {
			comps = append(comps, escapeComponent(contact.Department))
		}
		// Units below the department have no column: they are written back for as
		// long as the organization and department are still the card's.
		if original := originals.take(vcard.FieldOrganization, func(o vcard.Field) bool {
			units := splitComponents(o.Value)
			return strings.TrimSpace(component(units, 0)) == org && strings.TrimSpace(component(units, 1)) == contact.Department
		}); original != nil {
			for _, unit := range splitComponents(original.Value)[2:] {
				comps = append(comps, escapeComponent(unit))
			}
		}
		card.SetValue(vcard.FieldOrganization, strings.Join(comps, ";"))
		further(vcard.FieldOrganization)
	}

	// TITLE / ROLE
	if contact.JobTitle != "" {
		card.SetValue(vcard.FieldTitle, contact.JobTitle)
		further(vcard.FieldTitle)
	}
	if contact.Role != "" {
		card.SetValue(vcard.FieldRole, contact.Role)
		further(vcard.FieldRole)
	}

	// PHOTO - read from disk, fall back to thumbnail
	// Include both vCard 3.0 and 4.0 parameters for maximum compatibility:
	// - ENCODING=b and TYPE=JPEG for vCard 3.0 (required by iOS)
	// - MEDIATYPE=image/jpeg for vCard 4.0
	photoData, mediaType := readContactPhoto(contact, photoDir)
	if photoData != "" {
		// Extract just the image type (e.g., "JPEG" from "image/jpeg")
		imageType := "JPEG"
		if strings.Contains(mediaType, "png") {
			imageType = "PNG"
		}
		card.Set(vcard.FieldPhoto, &vcard.Field{
			Value: photoData,
			Params: vcard.Params{
				"ENCODING": {"b"},       // vCard 3.0: base64 encoding
				"TYPE":     {imageType}, // vCard 3.0: image type
			},
		})
	}

	// Restore unmapped properties from VCardExtra. Skip any property that is now
	// mapped to a real column: legacy data may still carry it in vcard_extra (until
	// migration 000021 strips it), and emitting it here as well would duplicate the
	// value alongside the one written from the column above.
	mapped := mappedVCardFields()
	for name, fields := range stored.Properties {
		if mapped[name] {
			continue
		}
		for _, field := range fields {
			card.Add(name, &field)
		}
	}

	QuoteParams(card)
	return card
}

// revisionLayouts lists the encodings the REV property is seen with in the
// wild. go-vcard's Card.Revision accepts only the vCard 4.0 basic form, which
// rejects almost everything real clients send
//
// Covered, in order: RFC 3339 (Apple writes 2023-10-04T12:07:13Z on every
// platform, and Go accepts fractional seconds here too, Nextcloud's web UI
// emits via JavaScript toISOString); the same without a zone; basic form with a
// numeric offset or Z; basic without a zone; and the date-only forms RFC 2426
// permits
var revisionLayouts = []string{
	time.RFC3339,
	"2006-01-02T15:04:05",
	"20060102T150405Z0700",
	"20060102T150405",
	"2006-01-02",
	"20060102",
}

// reads the REV timestamp from a card. Callers use this to decide whether a remote card
// carries a revision worth comparing; a card without a usable REV yields ok=false rather than a misleading zero time.
func ParseRevision(card vcard.Card) (time.Time, bool) {
	raw := strings.TrimSpace(card.Value(vcard.FieldRevision))
	if raw == "" {
		return time.Time{}, false
	}
	for _, layout := range revisionLayouts {
		ts, err := time.Parse(layout, raw)
		if err == nil && !ts.IsZero() {
			return ts.UTC(), true
		}
	}
	return time.Time{}, false
}

// VCardToContact converts a vCard to a Contact, updating existing fields
// Returns the updated contact, photo data if embedded, media type, and photo URL if remote
func VCardToContact(card vcard.Card, existing *models.Contact) (*models.Contact, []byte, string, string) {
	contact := existing
	var storedAnniversary []vcard.Field
	var href string
	var servedFN string // the FN that stood in for the name of a contact without one
	if contact == nil {
		contact = &models.Contact{}
	} else {
		stored := storedExtra(contact)
		storedAnniversary, href = stored.Properties[vcard.FieldAnniversary], stored.Href
		if namesOfContact(contact) == (cardNames{}) {
			_, servedFN = writtenNames(contact)
		}
		clearVCardOwnedFields(contact)
	}
	// A new contact's anniversary also becomes a life event, created with it.
	if date := normalizeBirthday(card.Get(vcard.FieldAnniversary)); contact.ID == 0 && date != "" {
		contact.LifeEvents = []models.LifeEvent{{Type: models.LifeEventAnniversary, Date: date}}
	}

	// UID
	if uid := card.Value(vcard.FieldUID); uid != "" {
		contact.VCardUID = uid
	}

	// N (structured name), else FN and what else can name the card. A card that
	// names nothing leaves an existing contact its name. So does a card that comes
	// back with the FN Meerkat itself wrote for a contact without a name (its
	// nickname, its organization, "Unknown"): that is no name the client gave.
	nameless := servedFN != "" && strings.TrimSpace(card.Value(vcard.FieldFormattedName)) == servedFN &&
		namesOf(vcard.Card{vcard.FieldName: card[vcard.FieldName]}) == (cardNames{})
	if names := namesOf(card); names != (cardNames{}) && !nameless {
		contact.Firstname, contact.Lastname, contact.MiddleName = names.first, names.last, names.middle
		contact.Prefix, contact.Suffix = names.prefix, names.suffix
	}

	// NICKNAME
	if nickname := card.Value(vcard.FieldNickname); nickname != "" {
		contact.Nickname = nickname
	}

	// EMAIL - import every entry with its type
	if fields := card[vcard.FieldEmail]; len(fields) > 0 {
		contact.Emails = contact.Emails[:0]
		for _, f := range fields {
			if f.Value == "" {
				continue
			}
			contact.Emails = append(contact.Emails, models.ContactEmail{
				Type:  typeForField(card, f),
				Value: f.Value,
			})
		}
		if len(contact.Emails) > 0 {
			contact.Email = contact.Emails[0].Value
		}
	}

	// TEL - import every entry with its type
	if fields := card[vcard.FieldTelephone]; len(fields) > 0 {
		contact.Phones = contact.Phones[:0]
		for _, f := range fields {
			if phoneValue(f) == "" {
				continue
			}
			contact.Phones = append(contact.Phones, models.ContactPhone{
				Type:  typeForField(card, f),
				Value: phoneValue(f),
			})
		}
		if len(contact.Phones) > 0 {
			contact.Phone = contact.Phones[0].Value
		}
	}

	// ADR - import every structured address. Parsed manually (rather than via
	// card.Addresses()) so our "\;" escaping of embedded semicolons round-trips;
	// go-vcard's helper splits naively on every ";".
	if fields := card[vcard.FieldAddress]; len(fields) > 0 {
		contact.Addresses = contact.Addresses[:0]
		for _, f := range fields {
			ca := addressFromField(f, typeForField(card, f))
			if !isEmptyAddress(ca) {
				contact.Addresses = append(contact.Addresses, ca)
			}
		}
		if len(contact.Addresses) > 0 {
			contact.Address = models.FormatAddress(contact.Addresses[0])
		}
	}

	// URL - import every entry
	if fields := card[vcard.FieldURL]; len(fields) > 0 {
		contact.URLs = contact.URLs[:0]
		for _, f := range fields {
			if f.Value == "" {
				continue
			}
			contact.URLs = append(contact.URLs, models.ContactURL{
				Type:  typeForField(card, f),
				Value: f.Value,
			})
		}
	}

	// IMPP - import every entry; see imppOf for the service and the handle
	if fields := card[vcard.FieldIMPP]; len(fields) > 0 {
		contact.IMPPs = contact.IMPPs[:0]
		for _, f := range fields {
			if im := imppOf(f); im.Value != "" {
				contact.IMPPs = append(contact.IMPPs, im)
			}
		}
	}

	// X-SOCIALPROFILE / SOCIALPROFILE
	if profiles := socialProfilesOf(card); len(profiles) > 0 {
		contact.SocialProfiles = profiles
	}

	// BDAY
	if bday := card.Get(vcard.FieldBirthday); bday != nil {
		contact.Birthday = normalizeBirthday(bday)
	}

	// GENDER
	if gender := mapGenderFromVCard(card.Gender()); gender != "" {
		contact.Gender = gender
	}
	if pronouns := models.ShortText(card.PreferredValue(fieldPronouns)); pronouns != "" {
		contact.Pronouns = pronouns
	}

	// CATEGORIES -> Circles
	// A card may list them in one property or spread over several.
	if circles := categoriesOf(card); len(circles) > 0 {
		contact.Circles = circles
	}

	// ORG -> Organization (+ Department after the ';' separator)
	if org := card.Value(vcard.FieldOrganization); org != "" {
		comps := splitComponents(org)
		contact.Organization = strings.TrimSpace(component(comps, 0))
		if d := strings.TrimSpace(component(comps, 1)); d != "" {
			contact.Department = d
		}
	}

	// TITLE / ROLE
	if title := card.Value(vcard.FieldTitle); title != "" {
		contact.JobTitle = title
	}
	if role := card.Value(vcard.FieldRole); role != "" {
		contact.Role = role
	}

	// NOTE
	contact.Note = noteFromCard(card)

	// Extract photo data for separate processing
	var photoData []byte
	var photoMediaType string
	var photoURL string
	if photoField := card.Get(vcard.FieldPhoto); photoField != nil {
		photoData, photoMediaType, photoURL = extractPhotoData(photoField)
	}

	// Store unmapped properties in VCardExtra
	extra := extractUnmappedProperties(card)
	// Common clients (iOS, Android) have no field for ANNIVERSARY and may drop it on
	// save, so a card without one keeps the stored one.
	if len(storedAnniversary) > 0 && card.Get(vcard.FieldAnniversary) == nil {
		extra.Properties[vcard.FieldAnniversary] = storedAnniversary
	}
	extra.Originals = keepOriginals(card)
	extra.Further = furtherOf(card)
	extra.Href = href
	if len(extra.Properties) > 0 || len(extra.Originals) > 0 || len(extra.Further) > 0 || extra.Href != "" {
		extraJSON, _ := json.Marshal(extra)
		contact.VCardExtra = string(extraJSON)
	}

	return contact, photoData, photoMediaType, photoURL
}

// clearVCardOwnedFields blanks the fields a card fully describes before an
// existing contact is updated from it. A PUT replaces the card: a phone number
// or birthday the client removed is simply absent, and keeping the stored value
// would serve it straight back (and, with two-way sync, push it to the server).
//
// Left alone on purpose: circles, gender and pronouns. Common clients (iOS,
// Android) have no field for CATEGORIES, GENDER or PRONOUNS and may drop them
// on save, which must not empty what is core Meerkat data. Names are always
// present (N or FN) and are overwritten below.
func clearVCardOwnedFields(contact *models.Contact) {
	contact.Nickname = ""
	contact.Emails, contact.Email = nil, ""
	contact.Phones, contact.Phone = nil, ""
	contact.Addresses, contact.Address = nil, ""
	contact.URLs = nil
	contact.IMPPs = nil
	contact.SocialProfiles = nil
	// A birthday on a day that does not exist is not in the card Meerkat serves (see
	// ContactToVCard), so a card without BDAY does not say that it was removed.
	if models.IsBirthday(contact.Birthday) {
		contact.Birthday = ""
	}
	// Blanking all four never ends a job: Contact.AfterSave re-derives them from
	// the employment history when the card carries no ORG, TITLE or ROLE.
	contact.Organization, contact.Department = "", ""
	contact.JobTitle, contact.Role = "", ""
	contact.Note = ""
	contact.VCardExtra = ""
}

// RemoveContactPhotoFile deletes photo files (a photo and its thumbnail) from disk, after
// the database no longer points at them. Empty names, legacy base64 data URLs and names
// that would leave photoDir are skipped. A missing file is not an error.
func RemoveContactPhotoFile(photoDir string, names ...string) {
	for _, name := range names {
		if photoDir == "" || name == "" || strings.HasPrefix(name, "data:") || strings.Contains(name, "..") ||
			filepath.IsAbs(name) || strings.ContainsAny(name, `/\`) {
			continue
		}
		if err := os.Remove(filepath.Join(photoDir, name)); err != nil && !os.IsNotExist(err) {
			logger.Warn().Err(err).Str("photo", name).Msg("Failed to delete photo file")
		}
	}
}

// PhotoSwap tracks a contact's photo being replaced: the files it had (Old...) and the files
// just written (New...). Commit after the database change succeeded, Rollback when it failed,
// so neither the old nor the new files are left behind.
type PhotoSwap struct {
	OldPhoto, OldThumbnail, OldLegacy string
	NewPhoto, NewThumbnail            string
}

// NewPhotoSwap starts a swap from the photo files the contact has now.
func NewPhotoSwap(c *models.Contact) PhotoSwap {
	return PhotoSwap{OldPhoto: c.Photo, OldThumbnail: c.PhotoThumbnailFile, OldLegacy: c.LegacyThumbnail}
}

// Replaced reports whether new files were written.
func (s PhotoSwap) Replaced() bool { return s.NewPhoto != "" }

// Apply points the contact at the new files and drops the legacy copy of the old picture.
func (s *PhotoSwap) Apply(c *models.Contact, photo, thumbnail string) {
	s.NewPhoto, s.NewThumbnail = photo, thumbnail
	c.Photo, c.PhotoThumbnailFile, c.LegacyThumbnail = photo, thumbnail, ""
}

// Commit deletes the old files.
func (s PhotoSwap) Commit(dir string) {
	if s.Replaced() {
		RemoveContactPhotoFile(dir, s.OldPhoto, s.OldThumbnail)
	}
}

// Rollback deletes the new files and restores the old values on the contact.
func (s PhotoSwap) Rollback(dir string, c *models.Contact) {
	if !s.Replaced() {
		return
	}
	RemoveContactPhotoFile(dir, s.NewPhoto, s.NewThumbnail)
	c.Photo, c.PhotoThumbnailFile, c.LegacyThumbnail = s.OldPhoto, s.OldThumbnail, s.OldLegacy
}

// RemoveContactPhotoFiles deletes the photo and thumbnail files of a contact.
func RemoveContactPhotoFiles(photoDir string, contact models.Contact) {
	RemoveContactPhotoFile(photoDir, contact.Photo, contact.PhotoThumbnailFile)
}

// SaveContactPhoto saves photo data to disk and generates a 48px thumbnail next to it.
// Returns the photo and thumbnail file names.
func SaveContactPhoto(photoData []byte, mediaType string, photoDir string) (string, string, error) {
	if len(photoData) == 0 {
		return "", "", nil
	}

	defer httputil.AcquireImageDecode()()
	img, err := decodePhoto(photoData, mediaType)
	if err != nil {
		return "", "", err
	}

	// Crop to centered square if rectangular
	img = cropToSquare(img)

	// Generate unique filename
	baseFilename := uuid.New().String()
	photoPath := baseFilename + "_photo.jpg"

	// Ensure directory exists
	if err := os.MkdirAll(photoDir, os.ModePerm); err != nil {
		return "", "", err
	}

	// Save photo (max 400x400, only downscale - smaller images keep their size)
	const maxPhotoSize = 400
	bounds := img.Bounds()
	photoImg := img
	if bounds.Dx() > maxPhotoSize || bounds.Dy() > maxPhotoSize {
		photoImg = resize.Resize(maxPhotoSize, maxPhotoSize, img, resize.Lanczos3)
	}
	fullPhotoPath := filepath.Join(photoDir, photoPath)
	outFile, err := os.Create(fullPhotoPath)
	if err != nil {
		return "", "", err
	}
	defer outFile.Close()

	if err := jpeg.Encode(outFile, photoImg, &jpeg.Options{Quality: 85}); err != nil {
		return "", "", err
	}

	// Thumbnail (48x48) as a file next to the photo
	thumbnailPath := baseFilename + "_thumb.jpg"
	if err := writeJPEG(filepath.Join(photoDir, thumbnailPath), resize.Resize(48, 48, img, resize.Lanczos3)); err != nil {
		RemoveContactPhotoFile(photoDir, photoPath)
		return "", "", err
	}

	return photoPath, thumbnailPath, nil
}

// decodePhoto decodes a photo from a client or a remote server. The media type may be
// missing or wrong; every decoder is tried then.
func decodePhoto(photoData []byte, mediaType string) (image.Image, error) {
	// Detect content type if not provided
	if mediaType == "" {
		mediaType = http.DetectContentType(photoData)
	}

	// Photos arrive from clients and remote servers: check the declared size
	// before decoding allocates memory for it.
	if err := httputil.CheckImageDimensions(bytes.NewReader(photoData)); err != nil {
		return nil, err
	}

	// Decode the image
	var img image.Image
	var err error

	reader := bytes.NewReader(photoData)
	switch {
	case strings.Contains(mediaType, "jpeg") || strings.Contains(mediaType, "jpg"):
		img, err = jpeg.Decode(reader)
	case strings.Contains(mediaType, "png"):
		img, err = png.Decode(reader)
	case strings.Contains(mediaType, "gif"):
		img, err = gif.Decode(reader)
	case strings.Contains(mediaType, "webp"):
		img, err = webp.Decode(reader)
	case strings.Contains(mediaType, "heic") || strings.Contains(mediaType, "heif"):
		img, err = httputil.DecodeHEIC(reader)
	default:
		// Check for HEIC magic bytes if media type is unknown
		// HEIC files have "ftyp" followed by "heic", "heix", "hevc", "hevx", or "mif1" at byte 4
		if len(photoData) >= 12 && string(photoData[4:8]) == "ftyp" {
			brand := string(photoData[8:12])
			if brand == "heic" || brand == "heix" || brand == "hevc" || brand == "hevx" || brand == "mif1" {
				img, err = httputil.DecodeHEIC(reader)
			}
		}
		// Media type missing or unrecognized: try each decoder in turn.
		if img == nil {
			for _, decode := range []func(io.Reader) (image.Image, error){
				jpeg.Decode, png.Decode, gif.Decode, webp.Decode, httputil.DecodeHEIC,
			} {
				reader.Seek(0, io.SeekStart)
				if img, err = decode(reader); err == nil {
					break
				}
			}
			if img == nil {
				start := photoData
				if len(start) > 24 {
					start = start[:24]
				}
				err = fmt.Errorf("no decoder accepted the data: %d bytes, media type %q, sniffed as %q, starting with %q",
					len(photoData), mediaType, http.DetectContentType(photoData), start)
			}
		}
	}
	if err != nil {
		return nil, err
	}
	return img, nil
}

// ReencodePhoto decodes a photo and encodes it again as JPEG, so no byte of the input is passed on.
func ReencodePhoto(photoData []byte, mediaType string) ([]byte, error) {
	defer httputil.AcquireImageDecode()()
	img, err := decodePhoto(photoData, mediaType)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// writeJPEG encodes img into a new file, removing the partial file when any step fails
// (including Close).
func writeJPEG(path string, img image.Image) (err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644) //nolint:gosec // path built from the configured photo directory
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = os.Remove(path)
		}
	}()
	return jpeg.Encode(f, img, &jpeg.Options{Quality: 85})
}

// cropToSquare crops an image to a centered square
// If the image is already square, it returns the original image unchanged
func cropToSquare(img image.Image) image.Image {
	bounds := img.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()

	// Already square, return as-is
	if width == height {
		return img
	}

	// Calculate the size of the square (use the smaller dimension)
	size := width
	if height < width {
		size = height
	}

	// Calculate crop offset to center the square
	offsetX := (width - size) / 2
	offsetY := (height - size) / 2

	// Create a new RGBA image for the cropped result
	cropped := image.NewRGBA(image.Rect(0, 0, size, size))

	// Copy the centered square region
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			cropped.Set(x, y, img.At(bounds.Min.X+offsetX+x, bounds.Min.Y+offsetY+y))
		}
	}

	return cropped
}

// FetchPhotoFromURL fetches a photo from a user-supplied URL with SSRF protection
// (docs/deployment.md, "Outgoing requests"). Returns the photo data, media type, and any error.
func FetchPhotoFromURL(ctx context.Context, photoURL string) ([]byte, string, error) {
	return httputil.FetchImageFromURL(ctx, photoURL)
}

// readContactPhoto reads photo from disk or falls back to thumbnail
func readContactPhoto(contact *models.Contact, photoDir string) (string, string) {
	// Try to read full photo from disk
	if contact.Photo != "" && photoDir != "" {
		photoPath := filepath.Join(photoDir, contact.Photo)
		data, err := os.ReadFile(photoPath)
		if err == nil {
			mediaType := http.DetectContentType(data)
			return base64.StdEncoding.EncodeToString(data), mediaType
		}
	}

	// Fall back to the thumbnail file
	if contact.PhotoThumbnailFile != "" && photoDir != "" && !strings.ContainsAny(contact.PhotoThumbnailFile, `/\`) {
		if data, err := os.ReadFile(filepath.Join(photoDir, contact.PhotoThumbnailFile)); err == nil {
			return base64.StdEncoding.EncodeToString(data), "image/jpeg"
		}
	}

	// Fall back to a legacy thumbnail still in the database (base64)
	if contact.LegacyThumbnail != "" && strings.HasPrefix(contact.LegacyThumbnail, "data:") {
		// Parse data URL: data:image/jpeg;base64,<data>
		parts := strings.SplitN(contact.LegacyThumbnail, ",", 2)
		if len(parts) == 2 {
			// Extract media type from first part
			mediaType := "image/jpeg"
			if strings.Contains(parts[0], "image/png") {
				mediaType = "image/png"
			}
			return parts[1], mediaType
		}
	}

	return "", ""
}

// extractPhotoData extracts binary photo data from a vCard PHOTO field
// Returns: photoData (bytes), mediaType (string), photoURL (string if URL-based photo)
func extractPhotoData(field *vcard.Field) ([]byte, string, string) {
	if field == nil || field.Value == "" {
		return nil, "", ""
	}

	value := field.Value
	mediaType := ""

	// Check for MEDIATYPE or TYPE parameter
	if mt := field.Params.Get("MEDIATYPE"); mt != "" {
		mediaType = mt
	} else if t := field.Params.Get("TYPE"); t != "" {
		mediaType = "image/" + strings.ToLower(t)
	}

	// Check if it's a URL (http/https)
	// Google VCF format may have spaces in URLs that need to be removed
	cleanValue := strings.ReplaceAll(value, " ", "")
	cleanValue = strings.ReplaceAll(cleanValue, "\n", "")
	cleanValue = strings.ReplaceAll(cleanValue, "\r", "")

	if strings.HasPrefix(cleanValue, "http://") || strings.HasPrefix(cleanValue, "https://") {
		// It's a URL-based photo, return the URL for later fetching
		return nil, mediaType, cleanValue
	}

	// Check if it's a data URI
	if strings.HasPrefix(value, "data:") {
		parts := strings.SplitN(value, ",", 2)
		if len(parts) == 2 {
			if mediaType == "" && strings.Contains(parts[0], "image/") {
				// Extract media type from data URI
				start := strings.Index(parts[0], "image/")
				end := strings.Index(parts[0][start:], ";")
				if end == -1 {
					mediaType = parts[0][start:]
				} else {
					mediaType = parts[0][start : start+end]
				}
			}
			value = parts[1]
		}
	}

	// Decode base64
	data, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return nil, "", ""
	}

	return data, mediaType, ""
}

// generateUID creates a UID for a contact
func generateUID() string {
	return uuid.New().String()
}

// typeTokens maps our internal lowercase type token to vCard TYPE param tokens.
func typeTokens(t string) []string {
	up := strings.ToUpper(strings.TrimSpace(t))
	if up == "" {
		return nil
	}
	switch up {
	case "CELL", "MOBILE":
		return []string{"CELL", "VOICE"}
	default:
		return []string{up}
	}
}

// fieldABLabel is the (non-standard but ubiquitous) property Apple Contacts and
// most CardDAV clients use to carry a human-readable custom label for a value,
// linked to that value via a shared property group (e.g. item1.X-ABLabel).
const fieldABLabel = "X-ABLabel"

// fieldPronouns is the RFC 9554 property, which go-vcard has no constant for.
const fieldPronouns = "PRONOUNS"

// fieldDeathDate is the date of death, from RFC 6474.
const fieldDeathDate = "DEATHDATE"

// standardTypeTokens are the type values we round-trip as a vCard TYPE parameter.
// Any other (user-defined) label is emitted as a grouped X-ABLabel instead, which
// is how most CardDAV clients represent custom labels (RFC 2426).
var standardTypeTokens = map[string]bool{
	"home":   true,
	"work":   true,
	"cell":   true,
	"mobile": true,
	"fax":    true,
	"voice":  true,
	"pager":  true,
	"other":  true,
}

// reports whether t is a user-defined label rather than one of the standard vCard TYPE tokens.
func isCustomType(t string) bool {
	t = strings.ToLower(strings.TrimSpace(t))
	return t != "" && !standardTypeTokens[t]
}

// originalLabelParam holds, on a stored original only, the label the card gave
// the property in its group where that is one of Apple's own ("_$!<HomePage>!$_").
// It is never written to a card.
const originalLabelParam = "X-MEERKAT-LABEL"

// addValueField writes an EMAIL, TEL or URL, with the parameters of the card it
// was read from if its value and type are still the card's.
func addValueField(card vcard.Card, fieldName, value, t string, nextGroup func() string, originals originals, baseTypeTokens ...string) {
	original := originals.take(fieldName, func(f vcard.Field) bool {
		return f.Value == value && sameType(typeFromField(&f), t)
	})
	addWithOriginal(card, fieldName, &vcard.Field{Value: value}, t, nextGroup, original, baseTypeTokens...)
}

// addWithOriginal adds field to the card under fieldName, encoding the internal
// type token. Standard tokens become a vCard TYPE parameter; a custom label is
// emitted as a grouped X-ABLabel (Apple convention) so it survives round-trips
// and renders as a named label. baseTypeTokens are TYPE values always present
// regardless of the label (e.g. INTERNET for EMAIL).
//
// original is the property the value was read from, if the card said more than
// the columns hold: its parameters are written again. Where the custom type was
// one of its TYPE values (TEL;TYPE=MAIN), no label is added: the card had none.
// Where it was one of Apple's own labels, the label is written as Apple did.
func addWithOriginal(card vcard.Card, fieldName string, field *vcard.Field, t string, nextGroup func() string, original *vcard.Field, baseTypeTokens ...string) {
	label := strings.TrimSpace(t)
	var params vcard.Params
	if original != nil {
		params = vcard.Params{}
		for name, values := range original.Params {
			if name != originalLabelParam {
				params[name] = values
			}
		}
		if l := original.Params.Get(originalLabelParam); normalizeLabel(l) == t {
			label = l
		} else if l == "" && isCustomType(t) && slices.ContainsFunc(typeParamTokens(original), func(token string) bool { return strings.EqualFold(token, label) }) {
			field.Params = params
			card.Add(fieldName, field)
			return
		}
	}

	if isCustomType(t) {
		group := nextGroup()
		field.Group = group
		if len(baseTypeTokens) > 0 {
			field.Params = vcard.Params{vcard.ParamType: append([]string(nil), baseTypeTokens...)}
		}
		if params != nil {
			field.Params = params
		}
		card.Add(fieldName, field)
		card.Add(fieldABLabel, &vcard.Field{Group: group, Value: label})
		return
	}
	tokens := append(append([]string(nil), baseTypeTokens...), typeTokens(t)...)
	if len(tokens) > 0 {
		field.Params = vcard.Params{vcard.ParamType: tokens}
	}
	if params != nil {
		field.Params = params
	}
	card.Add(fieldName, field)
}

// typeForField resolves the internal type token for an imported field, preferring
// a grouped X-ABLabel (custom or Apple pseudo-label) over the TYPE parameter.
func typeForField(card vcard.Card, field *vcard.Field) string {
	if label := labelFromGroup(card, field); label != "" {
		return normalizeLabel(label)
	}
	return typeFromField(field)
}

// labelFromGroup returns the X-ABLabel value attached to the field's property group.
func labelFromGroup(card vcard.Card, field *vcard.Field) string {
	if field.Group == "" {
		return ""
	}
	// A card built here has the property under the name Apple writes; a decoded
	// one has it in upper case, as go-vcard stores every property name.
	for _, name := range []string{fieldABLabel, strings.ToUpper(fieldABLabel)} {
		for _, lf := range card[name] {
			if strings.EqualFold(lf.Group, field.Group) {
				return strings.TrimSpace(lf.Value)
			}
		}
	}
	return ""
}

// categoriesOf returns the card's categories: the comma-separated values of every
// CATEGORIES property, without blanks and repeats.
func categoriesOf(card vcard.Card) []string {
	var out []string
	for _, f := range card[vcard.FieldCategories] {
		for _, c := range strings.Split(f.Value, ",") {
			c = strings.TrimSpace(c)
			if c != "" && !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}
	return out
}

// addressFromField reads an ADR value: POBox;Extended;Street;Locality;Region;Postal;Country.
func addressFromField(f *vcard.Field, addressType string) models.ContactAddress {
	comps := splitComponents(f.Value)
	return models.ContactAddress{
		Type:    addressType,
		Street:  strings.TrimSpace(strings.Join(nonEmpty(component(comps, 2), component(comps, 1)), " ")),
		City:    component(comps, 3),
		Region:  component(comps, 4),
		Postal:  component(comps, 5),
		Country: component(comps, 6),
	}
}

func sameAddress(a, b models.ContactAddress) bool {
	return a.Street == b.Street && a.City == b.City && a.Region == b.Region && a.Postal == b.Postal && a.Country == b.Country
}

// sameType reports whether a value whose card says cardType still has that type.
// A custom label lives in the property's group, not in TYPE, so it matches any.
func sameType(cardType, contactType string) bool {
	if isCustomType(contactType) {
		// Unless the card had a type of its own in TYPE, which is then the one to match.
		return !isCustomType(cardType) || strings.EqualFold(strings.TrimSpace(cardType), strings.TrimSpace(contactType))
	}
	normal := func(t string) string {
		if t = strings.ToLower(strings.TrimSpace(t)); t == "mobile" {
			return "cell"
		}
		return t
	}
	return normal(cardType) == normal(contactType)
}

// typeParamTokens returns the field's TYPE values, one per token, in upper case.
func typeParamTokens(f *vcard.Field) []string {
	var out []string
	for _, raw := range f.Params[vcard.ParamType] {
		for _, t := range strings.Split(raw, ",") {
			if t = strings.ToUpper(strings.TrimSpace(t)); t != "" {
				out = append(out, t)
			}
		}
	}
	return out
}

// keepOriginals returns the card's properties that ContactToVCard could not write
// again from the contact's columns alone (see VCardExtra.Originals). Only TYPE and
// PREF are kept of the parameters: the others describe how the value was encoded.
func keepOriginals(card vcard.Card) map[string][]vcard.Field {
	out := map[string][]vcard.Field{}
	keep := func(name string, f *vcard.Field) {
		params := vcard.Params{}
		if tokens := typeParamTokens(f); len(tokens) > 0 {
			params[vcard.ParamType] = tokens
		}
		if pref := f.Params[vcard.ParamPreferred]; len(pref) > 0 {
			params[vcard.ParamPreferred] = pref
		}
		out[name] = append(out[name], vcard.Field{Value: f.Value, Params: params})
	}
	for name, base := range map[string][]string{vcard.FieldEmail: {"INTERNET"}, vcard.FieldTelephone: nil, vcard.FieldAddress: nil, vcard.FieldURL: nil} {
		for _, f := range card[name] {
			if name == vcard.FieldTelephone {
				// The number as the contact holds it (see phoneValue).
				f = &vcard.Field{Value: phoneValue(f), Params: f.Params}
			}
			if f.Value == "" {
				continue
			}
			// VOICE is what a number is unless it says otherwise, and INTERNET what
			// an email address is: with or without them a property says the same.
			said := func(tokens []string) []string {
				tokens = slices.DeleteFunc(slices.Clone(tokens), func(t string) bool { return t == "VOICE" || t == "INTERNET" })
				slices.Sort(tokens)
				return slices.Compact(tokens)
			}
			written := said(append(slices.Clone(base), typeTokens(typeFromField(f))...))
			more := !slices.Equal(written, said(typeParamTokens(f))) || len(f.Params[vcard.ParamPreferred]) > 0
			if name == vcard.FieldAddress {
				comps := splitComponents(f.Value)
				more = more || strings.TrimSpace(component(comps, 0)) != "" || strings.TrimSpace(component(comps, 1)) != ""
			}
			// A type of the client's own (TEL;TYPE=MAIN) would come back as a label
			// in a group; one of Apple's own labels would come back in plain words.
			label := labelFromGroup(card, f)
			apple := label != normalizeLabel(label) && isCustomType(normalizeLabel(label))
			more = more || apple || (label == "" && isCustomType(typeFromField(f)))
			if more {
				keep(name, f)
				if apple {
					out[name][len(out[name])-1].Params[originalLabelParam] = []string{label}
				}
			}
		}
	}
	if org := card.Get(vcard.FieldOrganization); org != nil && len(splitComponents(org.Value)) > 2 {
		keep(vcard.FieldOrganization, org)
	}
	keepSocialProfileOriginals(card, out)
	keepIMPPOriginals(card, out)
	keepNameOriginals(card, out)
	// A birthday that is no full date (1985, 1985-04) has no column.
	if bday := card.Get(vcard.FieldBirthday); bday != nil && strings.TrimSpace(bday.Value) != "" && normalizeBirthday(bday) == "" {
		out[vcard.FieldBirthday] = []vcard.Field{{Value: bday.Value, Params: bday.Params}}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// originals hands out the stored original properties while a card is written, each one once.
type originals map[string][]vcard.Field

func newOriginals(stored map[string][]vcard.Field) originals {
	out := make(originals, len(stored))
	for name, fields := range stored {
		out[name] = slices.Clone(fields)
	}
	return out
}

// take removes and returns the first original of the property that matches.
func (o originals) take(name string, matches func(vcard.Field) bool) *vcard.Field {
	for i, f := range o[name] {
		if matches(f) {
			o[name] = slices.Delete(o[name], i, i+1)
			return &f
		}
	}
	return nil
}

// normalizeLabel maps Apple's pseudo-labels (e.g. "_$!<Home>!$_") back to our
// standard tokens; any other label is returned unchanged.
func normalizeLabel(label string) string {
	if strings.HasPrefix(label, "_$!<") && strings.HasSuffix(label, ">!$_") {
		inner := strings.ToLower(label[len("_$!<") : len(label)-len(">!$_")])
		if inner == "mobile" {
			return "cell"
		}
		return inner
	}
	return label
}

// typeFromField extracts our internal lowercase type token from a vCard field's
// TYPE params, ignoring transport/preference markers.
func typeFromField(field *vcard.Field) string {
	if field == nil {
		return ""
	}
	// A standard type wins over one of the client's own: Apple marks an iPhone's
	// number TYPE=IPHONE,CELL,VOICE, which is a mobile number.
	first := ""
	for _, u := range typeParamTokens(field) {
		switch u {
		case "INTERNET", "VOICE", "PREF":
			continue
		case "CELL", "MOBILE":
			return "cell"
		}
		if t := strings.ToLower(u); standardTypeTokens[t] {
			return t
		} else if first == "" {
			first = t
		}
	}
	return first
}

// isEmptyAddress reports whether a structured address has no content.
func isEmptyAddress(a models.ContactAddress) bool {
	return strings.TrimSpace(a.Street+a.City+a.Region+a.Postal+a.Country) == ""
}

// escapeComponent escapes a single value before it is joined into a vCard
// structured value (e.g. ORG or ADR) with ";" separators. go-vcard's encoder only
// escapes "\", "\n" and "," (not the structured ";" separator, per its formatValue),
// so we escape "\" and ";" ourselves; splitComponents reverses it on the way back.
// "\" must be escaped first so the backslash we add for ";" is not doubled.
func escapeComponent(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, ";", `\;`)
	return s
}

// splitComponents splits a vCard structured value on its unescaped ";" separators
// and unescapes each component, reversing escapeComponent. By the time it runs,
// go-vcard's decoder has already applied its own value-level unescaping (\\, \n, \,),
// so the only escape left to honor here is the "\;" we emit for embedded semicolons.
func splitComponents(s string) []string {
	var parts []string
	var cur strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			cur.WriteByte(s[i+1])
			i++
			continue
		}
		if s[i] == ';' {
			parts = append(parts, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteByte(s[i])
	}
	return append(parts, cur.String())
}

// component returns the i-th element of a structured value, or "" when absent.
func component(comps []string, i int) string {
	if i < len(comps) {
		return comps[i]
	}
	return ""
}

// nonEmpty returns the non-empty strings from the provided values, preserving order.
func nonEmpty(values ...string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return out
}

// mapGenderFromVCard converts a vCard GENDER (sex code and free-text identity) to the
// stored value. The identity wins: it is the more specific of the two, and the only
// place a gender outside the built-in ones can live.
func mapGenderFromVCard(sex vcard.Sex, identity string) string {
	if identity = models.ShortText(identity); identity != "" {
		return identity
	}
	switch sex {
	case vcard.SexMale:
		return "male"
	case vcard.SexFemale:
		return "female"
	case vcard.SexOther:
		return "other"
	case vcard.SexNone, vcard.SexUnknown:
		return "prefer_not_to_say"
	default:
		return ""
	}
}

// mapGenderToVCard is the reverse. A gender in the user's own wording is sent as the
// identity with sex "O", so a client that only reads the code still shows "other".
func mapGenderToVCard(gender string) (vcard.Sex, string) {
	switch gender {
	case "male":
		return vcard.SexMale, ""
	case "female":
		return vcard.SexFemale, ""
	case "other":
		return vcard.SexOther, ""
	case "prefer_not_to_say":
		return vcard.SexNone, ""
	default:
		return vcard.SexOther, gender
	}
}

// appleOmitYear is the placeholder year Apple clients put on a date that has
// none, flagged with the X-APPLE-OMIT-YEAR parameter.
const appleOmitYear = "1604"

// vcardDateRe matches a vCard date with or without separators and with or
// without a year: YYYY-MM-DD, YYYYMMDD, --MM-DD, --MMDD. A time part is ignored.
var vcardDateRe = regexp.MustCompile(`^(\d{4}|--)-?(0[1-9]|1[0-2])-?(0[1-9]|[12]\d|3[01])(T|$)`)

// normalizeBirthday converts a BDAY or ANNIVERSARY field to the stored format,
// YYYY-MM-DD or --MM-DD. A value that is not a date yields "" rather than being
// stored as is. The year is dropped when the client flags it with
// X-APPLE-OMIT-YEAR, and for 1604 even without the flag, as Apple clients do,
// so that a client which drops the parameter cannot turn "no year" into 1604.
func normalizeBirthday(f *vcard.Field) string {
	if f == nil {
		return ""
	}
	m := vcardDateRe.FindStringSubmatch(strings.TrimSpace(f.Value))
	if m == nil {
		return ""
	}
	year := m[1] + "-"
	if m[1] == "--" || m[1] == appleOmitYear || f.Params.Get("X-APPLE-OMIT-YEAR") != "" {
		year = "--"
	}
	if date := year + m[2] + "-" + m[3]; models.IsBirthday(date) {
		return date
	}
	return ""
}

// mappedVCardFields lists the vCard property names that map to dedicated Contact
// columns. Such properties must not also be stored in / restored from vcard_extra,
// otherwise they would be emitted twice on export.
func mappedVCardFields() map[string]bool {
	return map[string]bool{
		vcard.FieldVersion:  true,
		vcard.FieldUID:      true,
		vcard.FieldRevision: true, // derived from UpdatedAt on export
		// Names the product that wrote the card, which on export is Meerkat. Carrying
		// the remote's over accumulates them, and Cyrus (Fastmail) refuses a card with two.
		vcard.FieldProductID:     true,
		vcard.FieldFormattedName: true,
		vcard.FieldName:          true,
		vcard.FieldNickname:      true,
		vcard.FieldEmail:         true,
		vcard.FieldTelephone:     true,
		vcard.FieldAddress:       true,
		vcard.FieldBirthday:      true,
		vcard.FieldGender:        true,
		fieldPronouns:            true,
		vcard.FieldCategories:    true,
		vcard.FieldOrganization:  true,
		vcard.FieldPhoto:         true,
		vcard.FieldURL:           true,
		vcard.FieldIMPP:          true,
		fieldXSocialProfile:      true,
		fieldSocialProfile:       true,
		vcard.FieldTitle:         true,
		vcard.FieldRole:          true,
		fieldDeathDate:           true,
		vcard.FieldNote:          true,
		fieldABLabel:             true,
	}
}

// extractUnmappedProperties extracts vCard properties not mapped to Contact fields
func extractUnmappedProperties(card vcard.Card) VCardExtra {
	mappedFields := mappedVCardFields()

	extra := VCardExtra{
		Properties: make(map[string][]vcard.Field),
	}

	// A decoded card has the label property in upper case. Legacy rows that stored it
	// as an unmapped property keep writing it out (ContactToVCard), so that fixing
	// the name here does not change their cards.
	label := strings.ToUpper(fieldABLabel)
	mappedFields[label] = true
	for name, fields := range card {
		if !mappedFields[name] {
			for _, field := range fields {
				extra.Properties[name] = append(extra.Properties[name], *field)
			}
		}
	}

	// A label names the property of its group. Where that is one with a column
	// (item1.EMAIL), the label became its type; where it is one kept above
	// (item1.X-ABRELATEDNAMES), the label is kept with it.
	typed := map[string]bool{}
	for _, name := range []string{vcard.FieldEmail, vcard.FieldTelephone, vcard.FieldAddress, vcard.FieldURL} {
		for _, field := range card[name] {
			typed[field.Group] = true
		}
	}
	for _, field := range card[label] {
		if !typed[field.Group] {
			extra.Properties[label] = append(extra.Properties[label], *field)
		}
	}

	return extra
}

// noteEscapes undoes the "\;" escape that go-vcard leaves in place (it decodes
// "\n", "\," and "\\" itself). RFC 2426 requires it for a semicolon in a text value.
// It runs on already-decoded text, so it stays limited to this one sequence.
//
// Known limit: go-vcard decodes both "\\;" (a literal backslash before a semicolon)
// and "\;" to the same text, so a note containing a literal backslash-semicolon
// comes back as a plain semicolon. The distinction is lost before this code sees
// the value, and go-vcard's encoder never escapes ';', so nothing here can restore it.
//
// Also known: only the text of a NOTE is kept. A grouped or labelled NOTE (item1.NOTE
// with an X-ABLabel, say) loses its group and parameters; common clients write neither.
var noteEscapes = strings.NewReplacer(`\;`, ";")

// noteFromCard reads the NOTE properties into one string. vCard allows several but
// every common client writes, and shows, a single one, so they are joined with a
// blank line rather than losing all but the first. Longer text is cut at the
// column limit: rejecting the card instead would fail the whole sync or import.
func noteFromCard(card vcard.Card) string {
	var notes []string
	for _, f := range card[vcard.FieldNote] {
		if v := strings.TrimSpace(noteEscapes.Replace(f.Value)); v != "" {
			notes = append(notes, v)
		}
	}
	note := strings.Join(notes, "\n\n")
	if r := []rune(note); len(r) > models.MaxNoteLength {
		note = strings.TrimSpace(string(r[:models.MaxNoteLength]))
	}
	return note
}
