package services

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
	"io"
	"meerkat/carddav"
	"meerkat/middleware"
	"meerkat/models"
	"meerkat/phone"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/emersion/go-vcard"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Import limits
const (
	MaxCSVSize     = 5 * 1024 * 1024  // 5MB
	MaxVCFSize     = 10 * 1024 * 1024 // 10MB (VCF files can include embedded photos)
	MaxCSVRows     = 1000
	MaxVCFContacts = 1000
	SampleRows     = 3 // Number of sample rows to return
)

// VCFContactData holds parsed VCF contact data with photo for import
type VCFContactData struct {
	Contact        *models.Contact
	PhotoData      []byte
	PhotoMediaType string
	PhotoURL       string // URL to fetch photo from (if not embedded)
}

// csvAsUTF8 returns the file's text as UTF-8. Spreadsheet programs still save CSV in
// the system's legacy encoding (Excel's "CSV" on Windows) or as UTF-16 ("Unicode
// text"); stored as it is, every name with an umlaut or accent would hold bytes
// that are no text. Text that is not valid UTF-8 is read as Windows-1252, which
// covers the Western European files this happens with and never fails.
//
// UTF-16 is known by its byte order mark or, without one, by the zero byte that
// every second byte of its first characters is: a header line is plain letters.
func csvAsUTF8(data []byte) ([]byte, error) {
	order, isUTF16 := unicode.LittleEndian, bytes.HasPrefix(data, []byte{0xFF, 0xFE}) || bytes.HasPrefix(data, []byte{0xFE, 0xFF})
	if !isUTF16 && len(data) >= 4 {
		switch {
		case data[0] != 0 && data[1] == 0 && data[2] != 0 && data[3] == 0:
			isUTF16 = true
		case data[0] == 0 && data[1] != 0 && data[2] == 0 && data[3] != 0:
			order, isUTF16 = unicode.BigEndian, true
		}
	}
	if isUTF16 {
		decoded, err := unicode.UTF16(order, unicode.UseBOM).NewDecoder().Bytes(data)
		if err != nil {
			return nil, fmt.Errorf("the file looks like UTF-16 text but could not be read as such: %w", err)
		}
		return decoded, nil
	}
	if utf8.Valid(data) {
		return data, nil
	}
	if decoded, err := charmap.Windows1252.NewDecoder().Bytes(data); err == nil {
		return decoded, nil
	}
	return bytes.ToValidUTF8(data, []byte("\uFFFD")), nil
}

// csvSeparator returns the sign that separates the columns of a CSV file, and the file
// without what precedes its header line. Excel writes semicolons where the comma is the
// decimal sign (German, French, Italian, Spanish among others) and can write tabs; it
// names the sign in a first line "sep=;" when asked to. Otherwise it is the candidate
// that splits the header line, outside quotes, into the most columns.
func csvSeparator(data []byte) (rune, []byte) {
	// The reader skips empty lines, so the header is the first line that is not one.
	data = bytes.TrimLeft(bytes.TrimPrefix(data, []byte("\ufeff")), "\r\n")
	line, rest, _ := bytes.Cut(data, []byte("\n"))
	line = bytes.TrimRight(line, "\r")
	if named, ok := bytes.CutPrefix(line, []byte("sep=")); ok && len(named) == 1 && bytes.ContainsAny(named, ",;\t") {
		return rune(named[0]), rest
	}

	separator, most := ',', 0
	for _, candidate := range ",;\t" {
		count, quoted := 0, false
		for _, c := range string(line) {
			switch {
			case c == '"':
				quoted = !quoted
			case c == candidate && !quoted:
				count++
			}
		}
		if count > most {
			separator, most = candidate, count
		}
	}
	return separator, data
}

// ParseCSV reads and parses a CSV file, returning headers and data rows
func ParseCSV(reader io.Reader) (headers []string, rows [][]string, err error) {
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read CSV file: %w", err)
	}
	data, err = csvAsUTF8(data)
	if err != nil {
		return nil, nil, err
	}
	separator, data := csvSeparator(data)
	csvReader := csv.NewReader(bytes.NewReader(data))
	csvReader.Comma = separator
	csvReader.FieldsPerRecord = -1 // Allow variable number of fields
	csvReader.LazyQuotes = true    // Be lenient with quotes

	records, err := csvReader.ReadAll()
	if err != nil {
		return nil, nil, fmt.Errorf("invalid CSV format: %w", err)
	}

	if len(records) == 0 {
		return nil, nil, fmt.Errorf("CSV file is empty")
	}

	headers = records[0]
	if len(headers) == 0 {
		return nil, nil, fmt.Errorf("CSV file has no headers")
	}

	rows = records[1:]
	if len(rows) == 0 {
		return nil, nil, fmt.Errorf("CSV file has no data rows")
	}

	if len(rows) > MaxCSVRows {
		return nil, nil, fmt.Errorf("too many rows: maximum is %d rows", MaxCSVRows)
	}

	return headers, rows, nil
}

// ParseVCF reads and parses a VCF file, returning contact data and previews
func ParseVCF(reader io.Reader, db *gorm.DB, userID uint) (contacts []VCFContactData, previews []models.ImportRowPreview, stats ImportStats, err error) {
	region, err := models.DefaultRegion(db, userID)
	if err != nil {
		return nil, nil, stats, err
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, nil, stats, fmt.Errorf("failed to read VCF file: %w", err)
	}
	decoder := vcard.NewDecoder(bytes.NewReader(carddav.NormalizeLegacyVCF(data)))

	for rowIdx := 0; ; rowIdx++ {
		card, decodeErr := decoder.Decode()
		if decodeErr == io.EOF {
			break
		}
		// Checked before the error branch: malformed entries count too, or a file
		// of junk lines would produce an unbounded preview.
		if rowIdx >= MaxVCFContacts {
			return nil, nil, stats, fmt.Errorf("too many contacts: maximum is %d contacts", MaxVCFContacts)
		}
		if decodeErr != nil {
			// Skip malformed vCards but continue parsing. The empty contact keeps both
			// slices aligned, because confirming looks contacts up by RowIndex.
			contacts = append(contacts, VCFContactData{Contact: &models.Contact{}})
			previews = append(previews, models.ImportRowPreview{
				RowIndex:         rowIdx,
				ParsedContact:    make(map[string]interface{}),
				ValidationErrors: []string{fmt.Sprintf("Failed to parse vCard: %v", decodeErr)},
				SuggestedAction:  "skip",
			})
			stats.ErrorCount++
			continue
		}

		// Convert vCard to Contact using existing carddav mapper
		contact, photoData, photoMediaType, photoURL := carddav.VCardToContact(card, nil)

		// Generate UUID for contacts without one to avoid unique constraint violation
		if contact.VCardUID == "" {
			contact.VCardUID = uuid.New().String()
		}

		contacts = append(contacts, VCFContactData{
			Contact:        contact,
			PhotoData:      photoData,
			PhotoMediaType: photoMediaType,
			PhotoURL:       photoURL,
		})

		// Build preview
		preview := models.ImportRowPreview{
			RowIndex:         rowIdx,
			ParsedContact:    ContactToPreviewMap(contact),
			ValidationErrors: make([]string, 0),
			SuggestedAction:  "add",
		}

		// Validate contact
		validationErrors := ValidateImportedContact(contact)
		if carddav.IsGroupCard(card) {
			validationErrors = append(validationErrors, "This card is a group of contacts, not a contact")
		}
		preview.ValidationErrors = validationErrors

		if len(validationErrors) > 0 {
			stats.ErrorCount++
			preview.SuggestedAction = "skip"
		} else {
			stats.ValidCount++

			// Detect duplicates. A vcard_uid match (including soft-deleted contacts)
			// takes priority: same UID means the same vCard object, so a previously
			// deleted contact must be restored rather than re-created, which would
			// collide with the unique (user_id, vcard_uid) index.
			var duplicate *models.DuplicateMatch
			if contact.VCardUID != "" {
				var existingByUID models.Contact
				if err := db.Unscoped().Where("user_id = ? AND vcard_uid = ?", userID, contact.VCardUID).
					First(&existingByUID).Error; err == nil {
					duplicate = &models.DuplicateMatch{
						ExistingContactID: existingByUID.ID,
						ExistingFirstname: existingByUID.Firstname,
						ExistingLastname:  existingByUID.Lastname,
						ExistingEmail:     existingByUID.Email,
						ExistingPhone:     existingByUID.Phone,
						MatchReason:       "vcard_uid",
						ExistingDeleted:   existingByUID.DeletedAt.Valid,
					}
				}
			}
			if duplicate == nil {
				duplicate = DetectDuplicate(db, userID, contact.Firstname, contact.Lastname, contact.Email, contact.Phone, region)
			}
			if duplicate != nil {
				preview.DuplicateMatch = duplicate
				preview.SuggestedAction = "update"
				stats.DuplicateCount++
			}
		}

		previews = append(previews, preview)
	}

	if len(contacts) == 0 {
		return nil, nil, stats, fmt.Errorf("VCF file contains no valid contacts")
	}

	return contacts, previews, stats, nil
}

// ImportStats holds statistics about an import operation
type ImportStats struct {
	ValidCount     int
	DuplicateCount int
	ErrorCount     int
}

// headerToField holds case-insensitive rules for non-indexed headers.
var headerToField = map[string]string{
	// English
	"firstname": "firstname", "first name": "firstname", "first": "firstname", "given name": "firstname",
	"lastname": "lastname", "last name": "lastname", "last": "lastname", "surname": "lastname", "family name": "lastname",
	"middle name": "middle_name", "middle": "middle_name", "additional name": "middle_name",
	"name prefix": "prefix", "prefix": "prefix", "title prefix": "prefix",
	"name suffix": "suffix", "suffix": "suffix",
	"nickname": "nickname", "nick": "nickname", "alias": "nickname",
	"email": "email", "e-mail": "email", "mail": "email", "email address": "email",
	"phone": "phone", "telephone": "phone", "tel": "phone", "mobile": "phone", "cell": "phone", "phone number": "phone",
	"website": "url", "web site": "url", "url": "url", "homepage": "url",
	"birthday": "birthday", "birth date": "birthday", "birthdate": "birthday", "dob": "birthday", "date of birth": "birthday",
	"address": "address_street", "street address": "address_street", "home address": "address_street", "street": "address_street",
	"city": "address_city", "town": "address_city",
	"region": "address_region", "state": "address_region", "province": "address_region",
	"postal code": "address_postal", "zip": "address_postal", "zip code": "address_postal", "postcode": "address_postal",
	"country": "address_country",
	"gender":  "gender", "sex": "gender",
	"pronouns": "pronouns", "pronoun": "pronouns",
	"organization": "organization", "organization name": "organization", "company": "organization", "employer": "organization",
	"department": "department", "organization department": "department",
	"job title": "job_title", "title": "job_title", "organization title": "job_title", "position": "job_title",
	"role": "role", "organization role": "role",
	"how we met": "how_we_met", "how_we_met": "how_we_met", "how i met": "how_we_met",
	"food": "food_preference", "food preference": "food_preference", "food_preference": "food_preference", "dietary": "food_preference", "diet": "food_preference",
	"work": "work_information", "work_information": "work_information", "job": "work_information", "occupation": "work_information",
	"contact information": "contact_information", "contact_information": "contact_information", "other contact": "contact_information",
	// Google and Outlook CSV exports call the vCard NOTE column "Notes"
	"note": "note", "notes": "note", "about": "note",
	"circles": "circles", "groups": "circles", "tags": "circles", "category": "circles", "categories": "circles", "labels": "circles",
	// German
	"vorname":  "firstname",
	"nachname": "lastname", "familienname": "lastname",
	"zweiter vorname": "middle_name",
	"spitzname":       "nickname",
	"telefon":         "phone", "handy": "phone", "mobiltelefon": "phone",
	"webseite": "url", "website (de)": "url",
	"geburtstag": "birthday", "geburtsdatum": "birthday",
	"adresse": "address_street", "anschrift": "address_street", "straße": "address_street", "strasse": "address_street",
	"stadt": "address_city", "ort": "address_city",
	"bundesland": "address_region",
	"plz":        "address_postal", "postleitzahl": "address_postal",
	"land":       "address_country",
	"geschlecht": "gender",
	"firma":      "organization", "unternehmen": "organization",
	"abteilung": "department",
	"beruf":     "work_information", "arbeit": "work_information",
	"kreise": "circles", "gruppen": "circles",
	"notizen": "note", "notiz": "note",
}

// indexedHeaderRe matches Google-style grouped columns, e.g. "E-mail 1 - Value",
// "Phone 2 - Label", "Address 1 - Postal Code".
var indexedHeaderRe = regexp.MustCompile(`^(.+?)\s+(\d+)\s*-\s*(.+)$`)

func suggestGroupedMapping(header string) (field string, group int, ok bool) {
	m := indexedHeaderRe.FindStringSubmatch(strings.TrimSpace(header))
	if m == nil {
		return "", 0, false
	}
	base := strings.ToLower(strings.TrimSpace(m[1]))
	idx, err := strconv.Atoi(m[2])
	if err != nil || idx < 1 {
		return "", 0, false
	}
	attr := strings.ToLower(strings.TrimSpace(m[3]))

	// Identify the value family.
	var family string
	switch {
	case base == "e-mail" || base == "email":
		family = "email"
	case base == "phone" || base == "telephone" || base == "tel":
		family = "phone"
	case base == "website" || base == "web site" || base == "url":
		family = "url"
	case base == "im" || base == "instant message" || base == "instant messaging":
		family = "impp"
	case base == "address":
		family = "address"
	default:
		return "", 0, false
	}

	switch family {
	case "address":
		switch attr {
		case "street", "formatted", "po box", "extended address", "address":
			field = "address_street"
		case "city", "locality":
			field = "address_city"
		case "region", "state", "province":
			field = "address_region"
		case "postal code", "zip", "zip code", "postcode":
			field = "address_postal"
		case "country":
			field = "address_country"
		case "label", "type":
			field = "address_label"
		default:
			return "", 0, false
		}
	default:
		switch attr {
		case "value", "address", "uri":
			field = family
		case "label", "type":
			field = family + "_label"
		default:
			return "", 0, false
		}
	}

	return field, idx - 1, true
}

// SuggestColumnMappings guesses mappings based on CSV header names
func SuggestColumnMappings(headers []string) []models.ColumnMapping {
	mappings := make([]models.ColumnMapping, len(headers))

	for i, header := range headers {
		// indexed columns (e.g. "E-mail 1 - Value") take priority
		if field, group, ok := suggestGroupedMapping(header); ok {
			mappings[i] = models.ColumnMapping{CSVColumn: header, ContactField: field, Group: group}
			continue
		}

		normalized := strings.ToLower(strings.TrimSpace(header))
		if field, ok := headerToField[normalized]; ok {
			mappings[i] = models.ColumnMapping{CSVColumn: header, ContactField: field}
		} else {
			mappings[i] = models.ColumnMapping{CSVColumn: header, ContactField: ""} // Unmapped
		}
	}

	return mappings
}

// GenerateCSVPreview applies mappings to CSV rows
func GenerateCSVPreview(db *gorm.DB, userID uint, rows [][]string, headers []string, mappings []models.ColumnMapping) ([]models.Contact, []models.ImportRowPreview, ImportStats, error) {
	region, err := models.DefaultRegion(db, userID)
	if err != nil {
		return nil, nil, ImportStats{}, err
	}
	contacts := make([]models.Contact, len(rows))
	var previews []models.ImportRowPreview
	var stats ImportStats

	for rowIdx, row := range rows {
		contact := BuildContactFromRow(userID, headers, row, mappings)
		contacts[rowIdx] = contact

		preview := models.ImportRowPreview{
			RowIndex:         rowIdx,
			ParsedContact:    ContactToPreviewMap(&contact),
			ValidationErrors: ValidateImportedContact(&contact),
			SuggestedAction:  "add",
		}

		if len(preview.ValidationErrors) > 0 {
			stats.ErrorCount++
			preview.SuggestedAction = "skip"
		} else {
			stats.ValidCount++

			// Detect duplicates using the denormalized primary scalars.
			duplicate := DetectDuplicate(db, userID, contact.Firstname, contact.Lastname, contact.Email, contact.Phone, region)
			if duplicate != nil {
				preview.DuplicateMatch = duplicate
				preview.SuggestedAction = "update"
				stats.DuplicateCount++
			}
		}

		previews = append(previews, preview)
	}

	return contacts, previews, stats, nil
}

// ContactToPreviewMap converts a Contact to a preview map used for display in the
// wizard and for diffing in merge notes. It carries the denormalized primary scalars
// plus the new structured fields; multi-value arrays are summarized by their primary.
func ContactToPreviewMap(contact *models.Contact) map[string]interface{} {
	preview := make(map[string]interface{})
	set := func(key, value string) {
		if value != "" {
			preview[key] = value
		}
	}
	set("firstname", contact.Firstname)
	set("lastname", contact.Lastname)
	set("middle_name", contact.MiddleName)
	set("prefix", contact.Prefix)
	set("suffix", contact.Suffix)
	set("nickname", contact.Nickname)
	set("email", contact.Email)
	set("phone", contact.Phone)
	set("birthday", contact.Birthday)
	set("address", contact.Address)
	set("gender", contact.Gender)
	set("pronouns", contact.Pronouns)
	set("organization", contact.Organization)
	set("department", contact.Department)
	set("job_title", contact.JobTitle)
	set("role", contact.Role)
	set("work_information", contact.WorkInformation)
	set("note", contact.Note)
	if len(contact.Circles) > 0 {
		preview["circles"] = strings.Join(contact.Circles, ", ")
	}
	return preview
}

// ValidateImportedContact validates a contact built from either CSV or VCF and returns
// human-readable errors. Used by both import preview paths.
func ValidateImportedContact(contact *models.Contact) []string {
	errors := make([]string, 0)

	if contact.Firstname == "" {
		errors = append(errors, "First name is required")
	}

	for _, e := range contact.Emails {
		if e.Value != "" && !middleware.ValidateEmail(e.Value) {
			errors = append(errors, "Invalid email format")
			break
		}
	}

	for _, p := range contact.Phones {
		if p.Value != "" && !middleware.IsValidPhone(p.Value) {
			errors = append(errors, "Invalid phone format")
			break
		}
	}

	if contact.Birthday != "" && !IsValidBirthdayFormat(contact.Birthday) {
		errors = append(errors, "Invalid birthday format (expected YYYY-MM-DD or --MM-DD)")
	}

	return errors
}

// GetStringField safely gets a string field from parsed contact
func GetStringField(parsed map[string]interface{}, field string) string {
	if val, ok := parsed[field]; ok {
		if str, ok := val.(string); ok {
			return str
		}
	}
	return ""
}

// IsValidBirthdayFormat checks birthday format (YYYY-MM-DD or --MM-DD) and that the day exists
func IsValidBirthdayFormat(birthday string) bool {
	return models.IsBirthday(birthday)
}

// NormalizeBirthday converts various birthday formats to the app's ISO format (YYYY-MM-DD or --MM-DD)
// Supported input formats:
// - YYYY-MM-DD (ISO format with year, e.g., "1958-06-29") - native format
// - --MM-DD (ISO format without year, e.g., "--04-20") - native format
// - DD.MM.YYYY (legacy format with year, e.g., "29.06.1958")
// - DD.MM. (legacy format without year, e.g., "29.06.")
func NormalizeBirthday(input string) string {
	input = strings.TrimSpace(input)
	if input == "" {
		return ""
	}

	// Already in ISO format with year: YYYY-MM-DD - return as-is
	if match, _ := regexp.MatchString(`^\d{4}-\d{2}-\d{2}$`, input); match {
		return input
	}

	// Already in ISO format without year: --MM-DD - return as-is
	if match, _ := regexp.MatchString(`^--\d{2}-\d{2}$`, input); match {
		return input
	}

	// Legacy format with year: DD.MM.YYYY -> YYYY-MM-DD
	if match, _ := regexp.MatchString(`^\d{2}\.\d{2}\.\d{4}$`, input); match {
		day := input[0:2]
		month := input[3:5]
		year := input[6:10]
		return year + "-" + month + "-" + day
	}

	// Legacy format without year: DD.MM. -> --MM-DD
	if match, _ := regexp.MatchString(`^\d{2}\.\d{2}\.$`, input); match {
		day := input[0:2]
		month := input[3:5]
		return "--" + month + "-" + day
	}

	// Unknown format - return as-is (will fail validation)
	return input
}

// NormalizeGender maps the spellings of the built-in genders to their stored key and
// keeps any other value as the user's own wording, cut to the field's limit.
func NormalizeGender(input string) string {
	input = strings.TrimSpace(input)
	switch strings.ToLower(input) {
	case "m", "male", "mann", "maennlich", "männlich", "masculin":
		return "male"
	case "f", "female", "frau", "weiblich", "feminin", "w":
		return "female"
	case "o", "other", "andere", "divers", "d":
		return "other"
	case "prefer not to say", "prefer_not_to_say", "rather not say", "keine angabe":
		return "prefer_not_to_say"
	default:
		return models.ShortText(input)
	}
}

// DetectDuplicate checks for existing contacts matching the given fields
func DetectDuplicate(db *gorm.DB, userID uint, firstname, lastname, email, number, region string) *models.DuplicateMatch {
	var existing models.Contact

	// Priority 1: Email match (if email provided)
	if email != "" {
		if err := db.Where("user_id = ? AND LOWER(email) = LOWER(?)", userID, email).First(&existing).Error; err == nil {
			return &models.DuplicateMatch{
				ExistingContactID: existing.ID,
				ExistingFirstname: existing.Firstname,
				ExistingLastname:  existing.Lastname,
				ExistingEmail:     existing.Email,
				ExistingPhone:     existing.Phone,
				MatchReason:       "email",
			}
		}
	}

	// Priority 2: Name match (firstname + lastname)
	if firstname != "" && lastname != "" {
		if err := db.Where("user_id = ? AND LOWER(firstname) = LOWER(?) AND LOWER(lastname) = LOWER(?)",
			userID, firstname, lastname).First(&existing).Error; err == nil {
			return &models.DuplicateMatch{
				ExistingContactID: existing.ID,
				ExistingFirstname: existing.Firstname,
				ExistingLastname:  existing.Lastname,
				ExistingEmail:     existing.Email,
				ExistingPhone:     existing.Phone,
				MatchReason:       "name",
			}
		}
	}

	// Priority 3: Phone match (if phone provided)
	// Numbers are compared by their key, so national and international spellings match.
	if number != "" {
		if len(phone.Digits(number)) >= 5 { // Only match if we have enough digits
			key := phone.Key(number, region)
			var contacts []models.Contact
			if err := db.Where("user_id = ? AND phone != ''", userID).Find(&contacts).Error; err == nil {
				for _, c := range contacts {
					if phone.Key(c.Phone, region) == key {
						return &models.DuplicateMatch{
							ExistingContactID: c.ID,
							ExistingFirstname: c.Firstname,
							ExistingLastname:  c.Lastname,
							ExistingEmail:     c.Email,
							ExistingPhone:     c.Phone,
							MatchReason:       "phone",
						}
					}
				}
			}
		}
	}

	return nil
}

func newDuplicateMatch(c *models.Contact, reason string) *models.DuplicateMatch {
	return &models.DuplicateMatch{
		ExistingContactID: c.ID,
		ExistingFirstname: c.Firstname,
		ExistingLastname:  c.Lastname,
		ExistingEmail:     c.Email,
		ExistingPhone:     c.Phone,
		MatchReason:       reason,
	}
}

// DuplicateIndex answers the same question as DetectDuplicate, but from a
// single preloaded snapshot of the user's contacts. DetectDuplicate issues
// queries per call — including a full-table scan in its phone branch — which
// is O(n*m) for a bulk import. Match priority (email, then name, then phone) and first-match-wins
// ordering are identical.
type DuplicateIndex struct {
	contacts []models.Contact
	region   string
	byEmail  map[string]*models.Contact
	byName   map[string]*models.Contact
	byPhone  map[string]*models.Contact
}

func nameKey(firstname, lastname string) string {
	return strings.ToLower(firstname) + "\x1f" + strings.ToLower(lastname)
}

// NewDuplicateIndex loads every contact of the user and indexes them.
func NewDuplicateIndex(db *gorm.DB, userID uint) (*DuplicateIndex, error) {
	idx := &DuplicateIndex{
		byEmail: map[string]*models.Contact{},
		byName:  map[string]*models.Contact{},
		byPhone: map[string]*models.Contact{},
	}
	region, err := models.DefaultRegion(db, userID)
	if err != nil {
		return nil, err
	}
	idx.region = region
	// Ordered by id so the lowest-id contact wins a key, matching the
	// ORDER BY id that GORM's First() applies in DetectDuplicate.
	if err := db.Where("user_id = ?", userID).Order("id").Find(&idx.contacts).Error; err != nil {
		return nil, err
	}
	put := func(m map[string]*models.Contact, key string, c *models.Contact) {
		if _, taken := m[key]; !taken {
			m[key] = c
		}
	}
	for i := range idx.contacts {
		c := &idx.contacts[i]
		if c.Email != "" {
			put(idx.byEmail, strings.ToLower(c.Email), c)
		}
		if c.Firstname != "" && c.Lastname != "" {
			put(idx.byName, nameKey(c.Firstname, c.Lastname), c)
		}
		if c.Phone != "" {
			if len(phone.Digits(c.Phone)) >= 5 {
				put(idx.byPhone, phone.Key(c.Phone, region), c)
			}
		}
	}
	return idx, nil
}

// Detect returns the best duplicate match for the given fields, or nil.
func (idx *DuplicateIndex) Detect(firstname, lastname, email, number string) *models.DuplicateMatch {
	if email != "" {
		if c, found := idx.byEmail[strings.ToLower(email)]; found {
			return newDuplicateMatch(c, "email")
		}
	}
	if firstname != "" && lastname != "" {
		if c, found := idx.byName[nameKey(firstname, lastname)]; found {
			return newDuplicateMatch(c, "name")
		}
	}
	if number != "" {
		if len(phone.Digits(number)) >= 5 {
			if c, found := idx.byPhone[phone.Key(number, idx.region)]; found {
				return newDuplicateMatch(c, "phone")
			}
		}
	}
	return nil
}

// ParseCircles parses circles from a separated string
func ParseCircles(input string) []string {
	if input == "" {
		return nil
	}

	// Normalize ":::" separator to a comma so the splitter below handles it.
	normalized := strings.ReplaceAll(input, ":::", ",")

	var circles []string
	parts := strings.FieldsFunc(normalized, func(r rune) bool {
		return r == ',' || r == ';'
	})

	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" || strings.HasPrefix(trimmed, "*") {
			continue
		}
		circles = append(circles, trimmed)
	}

	return circles
}

// CleanCircles trims circle names and drops blanks and repeats. Names that differ only
// in case are the same circle, as the unique_circles validator treats them.
func CleanCircles(circles []string) []string {
	return AddCircles(nil, circles)
}

// AddCircles returns circles with each of add appended that it doesn't already have,
// keeping the existing order. It never modifies circles' backing array.
func AddCircles(circles, add []string) []string {
	if len(add) == 0 {
		return circles
	}
	out := make([]string, 0, len(circles)+len(add))
	out = append(out, circles...)
	for _, circle := range add {
		circle = strings.TrimSpace(circle)
		if circle == "" || slices.ContainsFunc(out, func(c string) bool { return strings.EqualFold(c, circle) }) {
			continue
		}
		out = append(out, circle)
	}
	return out
}

// addrEntry accumulates the components of one structured address while building a row.
type addrEntry struct {
	label   string
	street  string
	city    string
	region  string
	postal  string
	country string
}

func (a addrEntry) isEmpty() bool {
	return strings.TrimSpace(a.street+a.city+a.region+a.postal+a.country) == ""
}

// BuildContactFromRow assembles a full multi-value Contact from a single CSV row using
// the column mappings. Scalars are set directly; value/label/part columns sharing a
// (family, Group) assemble into one ContactEmail/Phone/Address/URL/IMPP entry.
func BuildContactFromRow(userID uint, headers []string, row []string, mappings []models.ColumnMapping) models.Contact {
	contact, _ := buildContactFromRow(userID, headers, row, mappings)
	return contact
}

// csvRowLabels says what a built contact no longer shows about its row: which of its
// e-mails, phones and websites had a label (one without gets a default type), and for
// each address its csvAddressSlot.
type csvRowLabels struct {
	emails, phones, urls []bool
	addresses            []csvAddressSlot
}

// csvAddressSlot says where an address sits among the address groups the mappings
// name, and whether the row gave it a label. A group whose cells are empty builds no
// address, so the second address of the file can be the row's only one.
type csvAddressSlot struct {
	index   int
	labeled bool
}

func buildContactFromRow(userID uint, headers []string, row []string, mappings []models.ColumnMapping) (models.Contact, csvRowLabels) {
	var labels csvRowLabels
	labeled := func(label string) bool { return normalizeImportType(label, "") != "" }
	columnIndex := make(map[string]int, len(headers))
	for i, header := range headers {
		columnIndex[header] = i
	}

	// cellValue returns the trimmed value for a mapped column, or "" when out of range.
	cellValue := func(m models.ColumnMapping) string {
		idx, ok := columnIndex[m.CSVColumn]
		if !ok || idx >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[idx])
	}

	contact := models.Contact{UserID: userID}

	// Multi-value accumulators keyed by group index. Ordered slices preserve appearance.
	emailVals := map[int]string{}
	emailLabels := map[int]string{}
	phoneVals := map[int]string{}
	phoneLabels := map[int]string{}
	urlVals := map[int]string{}
	urlLabels := map[int]string{}
	imppVals := map[int]string{}
	imppLabels := map[int]string{}
	addrs := map[int]*addrEntry{}
	var emailGroups, phoneGroups, urlGroups, imppGroups, addrGroups []int

	addrFor := func(g int) *addrEntry {
		if a, ok := addrs[g]; ok {
			return a
		}
		a := &addrEntry{}
		addrs[g] = a
		addrGroups = append(addrGroups, g)
		return a
	}
	// if two columns manually mapped to same value like "Email", it bumps to the
	// next free group so both values survive rather than overwriting
	putValue := func(vals map[int]string, order *[]int, g int, v string) {
		if v == "" {
			return
		}
		if cur, ok := vals[g]; ok && cur != "" {
			for {
				g++
				if _, taken := vals[g]; !taken {
					break
				}
			}
		}
		if _, seen := vals[g]; !seen {
			*order = append(*order, g)
		}
		vals[g] = v
	}

	for _, m := range mappings {
		if m.ContactField == "" {
			continue
		}
		v := cellValue(m)
		switch m.ContactField {
		case "firstname":
			contact.Firstname = v
		case "lastname":
			contact.Lastname = v
		case "middle_name":
			contact.MiddleName = v
		case "prefix":
			contact.Prefix = v
		case "suffix":
			contact.Suffix = v
		case "nickname":
			contact.Nickname = v
		case "gender":
			if v != "" {
				contact.Gender = NormalizeGender(v)
			}
		case "pronouns":
			contact.Pronouns = models.ShortText(v)
		case "birthday":
			if v != "" {
				contact.Birthday = NormalizeBirthday(v)
			}
		case "organization":
			contact.Organization = v
		case "department":
			contact.Department = v
		case "job_title":
			contact.JobTitle = v
		case "role":
			contact.Role = v
		case "how_we_met":
			contact.HowWeMet = v
		case "food_preference":
			contact.FoodPreference = v
		case "work_information":
			contact.WorkInformation = v
		case "contact_information":
			contact.ContactInformation = v
		case "note":
			contact.Note = strings.TrimSpace(truncateRunes(v, models.MaxNoteLength))
		case "circles":
			if v != "" {
				contact.Circles = ParseCircles(v)
			}
		case "email":
			putValue(emailVals, &emailGroups, m.Group, v)
		case "email_label":
			emailLabels[m.Group] = v
		case "phone":
			putValue(phoneVals, &phoneGroups, m.Group, v)
		case "phone_label":
			phoneLabels[m.Group] = v
		case "url":
			putValue(urlVals, &urlGroups, m.Group, v)
		case "url_label":
			urlLabels[m.Group] = v
		case "impp":
			putValue(imppVals, &imppGroups, m.Group, v)
		case "impp_label":
			imppLabels[m.Group] = v
		case "address_street":
			addrFor(m.Group).street = v
		case "address_city":
			addrFor(m.Group).city = v
		case "address_region":
			addrFor(m.Group).region = v
		case "address_postal":
			addrFor(m.Group).postal = v
		case "address_country":
			addrFor(m.Group).country = v
		case "address_label":
			addrFor(m.Group).label = v
		}
	}

	for _, g := range emailGroups {
		if v := emailVals[g]; v != "" {
			contact.Emails = append(contact.Emails, models.ContactEmail{Type: normalizeImportType(emailLabels[g], "home"), Value: v})
			labels.emails = append(labels.emails, labeled(emailLabels[g]))
		}
	}
	for _, g := range phoneGroups {
		if v := phoneVals[g]; v != "" {
			contact.Phones = append(contact.Phones, models.ContactPhone{Type: normalizeImportType(phoneLabels[g], "cell"), Value: v})
			labels.phones = append(labels.phones, labeled(phoneLabels[g]))
		}
	}
	for _, g := range urlGroups {
		if v := urlVals[g]; v != "" {
			contact.URLs = append(contact.URLs, models.ContactURL{Type: normalizeImportType(urlLabels[g], "home"), Value: v})
			labels.urls = append(labels.urls, labeled(urlLabels[g]))
		}
	}
	for _, g := range imppGroups {
		if v := imppVals[g]; v != "" {
			contact.IMPPs = append(contact.IMPPs, models.ContactIMPP{Type: normalizeImportType(imppLabels[g], ""), Value: v})
		}
	}
	for index, g := range addrGroups {
		a := addrs[g]
		if a.isEmpty() {
			continue
		}
		labels.addresses = append(labels.addresses, csvAddressSlot{index: index, labeled: labeled(a.label)})
		contact.Addresses = append(contact.Addresses, models.ContactAddress{
			Type:    normalizeImportType(a.label, "home"),
			Street:  a.street,
			City:    a.city,
			Region:  a.region,
			Postal:  a.postal,
			Country: a.country,
		})
	}

	// Mirror the primary entries into the denormalized scalars so duplicate detection works
	if len(contact.Emails) > 0 {
		contact.Email = contact.Emails[0].Value
	}
	if len(contact.Phones) > 0 {
		contact.Phone = contact.Phones[0].Value
	}
	if len(contact.Addresses) > 0 {
		contact.Address = models.FormatAddress(contact.Addresses[0])
	}

	return contact, labels
}

// clean up a type/label token (e.g. Google's "* Home")
func normalizeImportType(label, def string) string {
	t := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(label), "*")))
	switch t {
	case "":
		return def
	case "mobile":
		return "cell"
	default:
		return t
	}
}

// merges fields from an imported contact into an existing one, overwriting only non-empty incoming values
func MergeImportedContact(existing *models.Contact, incoming *models.Contact) {
	if incoming.Firstname != "" {
		existing.Firstname = incoming.Firstname
	}
	if incoming.Lastname != "" {
		existing.Lastname = incoming.Lastname
	}
	if incoming.Nickname != "" {
		existing.Nickname = incoming.Nickname
	}
	if incoming.Email != "" {
		existing.Email = incoming.Email
	}
	if incoming.Phone != "" {
		existing.Phone = incoming.Phone
	}
	if incoming.Birthday != "" {
		existing.Birthday = incoming.Birthday
	}
	if incoming.Address != "" {
		existing.Address = incoming.Address
	}
	if incoming.Gender != "" {
		existing.Gender = incoming.Gender
	}
	if incoming.Pronouns != "" {
		existing.Pronouns = incoming.Pronouns
	}
	if incoming.WorkInformation != "" {
		existing.WorkInformation = incoming.WorkInformation
	}
	if incoming.HowWeMet != "" {
		existing.HowWeMet = incoming.HowWeMet
	}
	if incoming.FoodPreference != "" {
		existing.FoodPreference = incoming.FoodPreference
	}
	if incoming.ContactInformation != "" {
		existing.ContactInformation = incoming.ContactInformation
	}
	if incoming.Note != "" {
		existing.Note = incoming.Note
	}
	if len(incoming.Circles) > 0 {
		existing.Circles = incoming.Circles
	}
	// Multi-valued and structured vCard fields
	if len(incoming.Emails) > 0 {
		existing.Emails = incoming.Emails
	}
	if len(incoming.Phones) > 0 {
		existing.Phones = incoming.Phones
	}
	if len(incoming.Addresses) > 0 {
		existing.Addresses = incoming.Addresses
	}
	if len(incoming.URLs) > 0 {
		existing.URLs = incoming.URLs
	}
	if len(incoming.IMPPs) > 0 {
		existing.IMPPs = incoming.IMPPs
	}
	if len(incoming.SocialProfiles) > 0 {
		existing.SocialProfiles = incoming.SocialProfiles
	}
	if incoming.MiddleName != "" {
		existing.MiddleName = incoming.MiddleName
	}
	if incoming.Prefix != "" {
		existing.Prefix = incoming.Prefix
	}
	if incoming.Suffix != "" {
		existing.Suffix = incoming.Suffix
	}
	if incoming.Organization != "" {
		existing.Organization = incoming.Organization
	}
	if incoming.Department != "" {
		existing.Department = incoming.Department
	}
	if incoming.JobTitle != "" {
		existing.JobTitle = incoming.JobTitle
	}
	if incoming.Role != "" {
		existing.Role = incoming.Role
	}
	// Like every field here, an import only adds: it never brings a contact back to life.
	if incoming.IsDeceased {
		existing.IsDeceased = true
		if incoming.DeceasedDate != "" {
			existing.DeceasedDate = incoming.DeceasedDate
		}
	}
	if incoming.VCardExtra != "" {
		existing.VCardExtra = incoming.VCardExtra
	}
	// The UID is the contact's identity for every synced device: replacing it
	// makes the contact vanish there and come back as a new one.
	if existing.VCardUID == "" && incoming.VCardUID != "" {
		existing.VCardUID = incoming.VCardUID
	}
}

// KeepUnlistedValues completes the multi-valued fields and the circles of an incoming
// record with what the contact already has, so that MergeImportedContact, which
// replaces each list, loses nothing. It is for a source that holds its own view of
// a person (Monica), where a value missing from the record does not mean that the
// user removed it. The record's values come first and stay the primary ones.
func KeepUnlistedValues(existing, incoming *models.Contact, region string) {
	lower := func(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
	if len(incoming.Emails) > 0 {
		incoming.Emails = unionBy(incoming.Emails, contactEmails(existing), func(e models.ContactEmail) string { return lower(e.Value) })
	}
	if len(incoming.Phones) > 0 {
		incoming.Phones = keepLabelledPhones(unionBy(incoming.Phones, contactPhones(existing), func(p models.ContactPhone) string { return phone.Key(p.Value, region) }),
			contactPhones(existing), region)
	}
	if len(incoming.Addresses) > 0 {
		incoming.Addresses = unionBy(incoming.Addresses, contactAddresses(existing), func(a models.ContactAddress) string { return lower(models.FormatAddress(a)) })
	}
	if len(incoming.URLs) > 0 {
		incoming.URLs = unionBy(incoming.URLs, existing.URLs, func(u models.ContactURL) string { return strings.TrimSpace(u.Value) })
	}
	if len(incoming.IMPPs) > 0 {
		incoming.IMPPs = unionBy(incoming.IMPPs, existing.IMPPs, func(i models.ContactIMPP) string { return lower(i.Type + ":" + i.Value) })
	}
	if len(incoming.SocialProfiles) > 0 {
		incoming.SocialProfiles = unionBy(incoming.SocialProfiles, existing.SocialProfiles, socialProfileKey)
	}
	if len(incoming.Circles) > 0 {
		incoming.Circles = AddCircles(incoming.Circles, existing.Circles)
	}
}

// KeepCSVUnlistedValues completes the multi-valued fields of a CSV row with what the
// contact already has, so that MergeImportedContact, which replaces each list, loses
// nothing. A CSV row holds only the columns the file has; a vCard is complete, and
// its lists replace the contact's as they are. labels come from building incoming.
func KeepCSVUnlistedValues(existing, incoming *models.Contact, labels csvRowLabels, region string) {
	value := strings.TrimSpace
	lower := func(s string) string { return strings.ToLower(value(s)) }
	incoming.Emails = withUnlisted(incoming.Emails, existing.Emails, func(e models.ContactEmail) string { return lower(e.Value) },
		labels.emails, keepType[models.ContactEmail](func(v *models.ContactEmail) *string { return &v.Type }))
	incoming.Phones = withUnlisted(incoming.Phones, existing.Phones, func(p models.ContactPhone) string { return phone.Key(p.Value, region) },
		labels.phones, keepType[models.ContactPhone](func(v *models.ContactPhone) *string { return &v.Type }))
	if len(incoming.Phones) > 0 {
		incoming.Phones = keepLabelledPhones(incoming.Phones, existing.Phones, region)
	}
	// A URL's path is case-sensitive, and a handle is another one on another service (its type).
	incoming.URLs = withUnlisted(incoming.URLs, existing.URLs, func(u models.ContactURL) string { return value(u.Value) },
		labels.urls, keepType[models.ContactURL](func(v *models.ContactURL) *string { return &v.Type }))
	incoming.IMPPs = withUnlisted(incoming.IMPPs, existing.IMPPs, func(i models.ContactIMPP) string { return lower(i.Type + ":" + i.Value) }, nil, nil)
	if len(incoming.Addresses) > 0 && len(labels.addresses) == len(incoming.Addresses) {
		incoming.Addresses = mergeCSVAddresses(existing.Addresses, incoming.Addresses, labels.addresses)
		incoming.Address = models.FormatAddress(incoming.Addresses[0])
	}
}

// keepLabelledPhones puts back what matching by number alone dropped: the other entries
// of a number the contact holds under several labels.
func keepLabelledPhones(merged, existing []models.ContactPhone, region string) []models.ContactPhone {
	id := func(p models.ContactPhone) [2]string {
		return [2]string{phone.Key(p.Value, region), strings.ToLower(p.Type)}
	}
	labels := map[string]map[string]bool{}
	for _, p := range existing {
		if k := id(p); k[1] != "" {
			if labels[k[0]] == nil {
				labels[k[0]] = map[string]bool{}
			}
			labels[k[0]][k[1]] = true
		}
	}
	have := map[[2]string]bool{}
	for _, p := range merged {
		have[id(p)] = true
	}
	for _, p := range existing {
		k := id(p)
		if k[1] == "" || len(labels[k[0]]) < 2 || have[k] {
			continue
		}
		have[k] = true
		// An entry without a label takes it before another entry is added.
		if i := slices.IndexFunc(merged, func(m models.ContactPhone) bool { return id(m) == [2]string{k[0], ""} }); i >= 0 {
			merged[i].Type = p.Type
		} else {
			merged = append(merged, p)
		}
	}
	return merged
}

// keepType gives a row value the type of the contact's equal one, if that one has a type.
func keepType[T any](typeOf func(*T) *string) func(row *T, old T) {
	return func(row *T, old T) {
		if t := *typeOf(&old); t != "" {
			*typeOf(row) = t
		}
	}
}

// withUnlisted returns the row's values followed by the contact's values the row does
// not have. The row's come first, so its first value becomes the primary one, as a
// CSV value replaces any single-valued field. A row without values changes nothing.
// A row value the contact already has, and that has no label (labeled is per row
// value), gets the contact's type through keepType in place of its default one.
func withUnlisted[T any](row, existing []T, key func(T) string, labeled []bool, keepType func(row *T, old T)) []T {
	if len(row) == 0 {
		return row
	}
	merged := slices.Clone(row)
	listed := make(map[string]int, len(row))
	for i, v := range row {
		listed[key(v)] = i
	}
	for _, v := range existing {
		if i, ok := listed[key(v)]; !ok {
			merged = append(merged, v)
		} else if i < len(labeled) && !labeled[i] {
			keepType(&merged[i], v)
		}
	}
	return merged
}

// mergeCSVAddresses lays the addresses of a CSV row over the contact's own. A row's
// address belongs to the contact's address with the same street, else to the one at
// its slot. A part the row leaves empty keeps the contact's value, unless the row
// names another street: that is another address, and mixing the two would invent a
// third. The contact's other addresses stay, and importing a file again changes nothing.
func mergeCSVAddresses(existing, incoming []models.ContactAddress, slots []csvAddressSlot) []models.ContactAddress {
	merged := slices.Clone(existing)
	same := func(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }
	taken := map[int]bool{} // each of the contact's addresses takes one address of the row at most
	find := func(match func(models.ContactAddress) bool) int {
		for j, a := range merged {
			if !taken[j] && match(a) {
				return j
			}
		}
		return -1
	}
	for i, in := range incoming {
		street := strings.TrimSpace(in.Street)
		target := -1
		if street != "" {
			target = find(func(a models.ContactAddress) bool { return same(a.Street, street) })
		}
		if target < 0 && slots[i].index < len(existing) && !taken[slots[i].index] {
			target = slots[i].index
		}
		if target < 0 { // beyond the contact's addresses: one that already holds all the row has, else a new one
			target = find(func(a models.ContactAddress) bool {
				return (in.Street == "" || same(a.Street, in.Street)) && (in.City == "" || same(a.City, in.City)) &&
					(in.Region == "" || same(a.Region, in.Region)) && (in.Postal == "" || same(a.Postal, in.Postal)) &&
					(in.Country == "" || same(a.Country, in.Country))
			})
		}
		if target < 0 {
			taken[len(merged)] = true
			merged = append(merged, in)
			continue
		}
		taken[target] = true
		old := merged[target]
		if street == "" || same(street, old.Street) {
			for _, part := range []struct{ in, old *string }{
				{&in.Street, &old.Street}, {&in.City, &old.City}, {&in.Region, &old.Region},
				{&in.Postal, &old.Postal}, {&in.Country, &old.Country},
			} {
				if strings.TrimSpace(*part.in) == "" {
					*part.in = *part.old
				}
			}
			if !slots[i].labeled && old.Type != "" {
				in.Type = old.Type
			}
		}
		merged[target] = in
	}
	return merged
}

// creates a note documenting what was changed during import
func CreateMergeNote(db *gorm.DB, userID uint, contactID uint, original *models.Contact, newValues map[string]interface{}, importType string) error {
	var changes []string

	fieldLabels := map[string]struct {
		label    string
		original string
	}{
		"firstname":           {"First Name", original.Firstname},
		"lastname":            {"Last Name", original.Lastname},
		"middle_name":         {"Middle Name", original.MiddleName},
		"prefix":              {"Prefix", original.Prefix},
		"suffix":              {"Suffix", original.Suffix},
		"nickname":            {"Nickname", original.Nickname},
		"email":               {"Email", original.Email},
		"phone":               {"Phone", original.Phone},
		"birthday":            {"Birthday", original.Birthday},
		"address":             {"Address", original.Address},
		"gender":              {"Gender", original.Gender},
		"pronouns":            {"Pronouns", original.Pronouns},
		"organization":        {"Organization", original.Organization},
		"department":          {"Department", original.Department},
		"job_title":           {"Job Title", original.JobTitle},
		"role":                {"Role", original.Role},
		"how_we_met":          {"How We Met", original.HowWeMet},
		"food_preference":     {"Food Preferences", original.FoodPreference},
		"work_information":    {"Work Information", original.WorkInformation},
		"contact_information": {"Contact Information", original.ContactInformation},
		"note":                {"Note", original.Note},
	}

	for field, info := range fieldLabels {
		newVal := GetStringField(newValues, field)
		if newVal != "" && info.original != newVal {
			if info.original != "" {
				changes = append(changes, fmt.Sprintf("- %s: %s → %s", info.label, info.original, newVal))
			} else {
				changes = append(changes, fmt.Sprintf("- %s: (empty) → %s", info.label, newVal))
			}
		}
	}

	if newCirclesStr := GetStringField(newValues, "circles"); newCirclesStr != "" {
		oldCircles := strings.Join(original.Circles, ", ")
		if oldCircles != newCirclesStr {
			if oldCircles != "" {
				changes = append(changes, fmt.Sprintf("- Circles: %s → %s", oldCircles, newCirclesStr))
			} else {
				changes = append(changes, fmt.Sprintf("- Circles: (empty) → %s", newCirclesStr))
			}
		}
	}

	if len(changes) == 0 {
		return nil
	}

	content := fmt.Sprintf("%s Import updated this contact.\n\nChanges made:\n%s", importType, strings.Join(changes, "\n"))

	note := models.Note{
		UserID:    userID,
		ContactID: &contactID,
		Content:   content,
	}

	return db.Create(&note).Error
}
