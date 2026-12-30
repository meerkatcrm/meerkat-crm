package models

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ContactEmail is a single typed email address (vCard EMAIL).
type ContactEmail struct {
	Type  string `json:"type" required:"false" validate:"max=30"`
	Value string `json:"value" validate:"required,email"`
}

// ContactPhone is a single typed phone number (vCard TEL). Value is the number in use:
// E.164 once converted, else what was typed. The rest is kept by the server.
type ContactPhone struct {
	Type   string `json:"type" required:"false" validate:"max=30"`
	Value  string `json:"value" validate:"required,phone"`
	Typed  string `json:"typed,omitempty" required:"false" readOnly:"true"`
	Region string `json:"region,omitempty" required:"false" readOnly:"true"` // set exactly when converted
	Issue  string `json:"issue,omitempty" required:"false" readOnly:"true" enum:"invalid,no_country"`
	// The countries whose proposals were rejected (comma-separated), and "keep both" for a duplicate.
	Rejected string `json:"rejected,omitempty" required:"false" readOnly:"true"`
	Kept     bool   `json:"kept,omitempty" required:"false" readOnly:"true"`
}

// ContactURL is a single typed website URL (vCard URL).
type ContactURL struct {
	Type  string `json:"type" required:"false" validate:"max=30"`
	Value string `json:"value" validate:"required,max=500,safeurl"`
}

// ContactIMPP is a single instant-messaging / social handle (vCard IMPP).
// Type holds the service (e.g. "telegram", "signal"); Value holds the handle.
type ContactIMPP struct {
	Type  string `json:"type" required:"false" validate:"max=30"`
	Value string `json:"value" validate:"required,max=200,safeurl"`
}

// ContactSocialProfile is a single social network profile (vCard X-SOCIALPROFILE).
// Type holds the service in lower case (e.g. "linkedin"); Value holds the profile,
// usually its web address.
type ContactSocialProfile struct {
	Type  string `json:"type" required:"false" validate:"max=30"`
	Value string `json:"value" validate:"required,max=500,safeurl"`
}

// SocialService is the stored form of a social network's name: trimmed, in lower
// case and cut to the validation limit, so that "LinkedIn" and the "LINKEDIN" of a
// vCard are one service.
func SocialService(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if r := []rune(s); len(r) > 30 {
		s = strings.TrimSpace(string(r[:30]))
	}
	return s
}

// ContactAddress is a single structured postal address (vCard ADR).
type ContactAddress struct {
	Type    string `json:"type" required:"false" validate:"max=30"`
	Street  string `json:"street" required:"false" validate:"max=500"`
	City    string `json:"city" required:"false" validate:"max=200"`
	Region  string `json:"region" required:"false" validate:"max=200"`
	Postal  string `json:"postal" required:"false" validate:"max=30"`
	Country string `json:"country" required:"false" validate:"max=100"`
}

// MaxNoteLength is the validation limit on Contact.Note. Text arriving from a vCard
// or CSV import is cut to it, since rejecting it would fail the whole sync or import.
const MaxNoteLength = 5000

// ShortText trims s and cuts it to the validation limit of Contact.Gender and
// Contact.Pronouns, for text arriving from a vCard or an import.
func ShortText(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 50 {
		s = strings.TrimSpace(string(r[:50]))
	}
	return s
}

// ThumbnailURL is where a contact's thumbnail is served ("" when there is none). The
// version in the query is the file's unique name, so the URL changes with the picture and
// can be cached for good.
func ThumbnailURL(contactID uint, file string) string {
	if file == "" {
		return ""
	}
	version := strings.TrimSuffix(file, "_thumb.jpg")
	return fmt.Sprintf("/api/v1/contacts/%d/profile_picture?thumbnail=true&v=%s", contactID, url.QueryEscape(version))
}

type Contact struct {
	gorm.Model
	UserID              uint                `gorm:"not null;index" json:"-"`
	Firstname           string              `gorm:"type:text not null COLLATE NOCASE" json:"firstname" validate:"required,min=1,max=100"`
	Lastname            string              `gorm:"type:text COLLATE NOCASE" json:"lastname" validate:"max=100"`
	Nickname            string              `gorm:"type:text COLLATE NOCASE" json:"nickname" validate:"max=50"`
	Gender              string              `json:"gender" validate:"max=50"`   // male, female, other, prefer_not_to_say, or the user's own wording
	Pronouns            string              `json:"pronouns" validate:"max=50"` // Free text, e.g. "she/her"
	Email               string              `gorm:"type:text COLLATE NOCASE" json:"email" validate:"omitempty,email"`
	Phone               string              `json:"phone" validate:"omitempty,phone"`
	Birthday            string              `json:"birthday" validate:"omitempty,birthday"`
	Photo               string              `json:"photo"`                                                    // Path to the profile photo
	PhotoThumbnailFile  string              `gorm:"column:photo_thumbnail_file;not null;default:''" json:"-"` // Name of the 48px thumbnail in the photo directory ("" = none)
	LegacyThumbnail     string              `gorm:"column:photo_thumbnail" json:"-"`                          // Old base64 data URL column; nothing writes it, ExportLegacyThumbnails moves it into files at startup and it stays until a later migration drops it
	Relationships       []Relationship      `gorm:"foreignKey:ContactID" json:"relationships"`                // Has many relationships
	Address             string              `json:"address" validate:"max=500"`                               // Full address as a string
	HowWeMet            string              `json:"how_we_met" validate:"max=1000"`                           // Text field
	FoodPreference      string              `json:"food_preference" validate:"max=500"`                       // Text field
	WorkInformation     string              `json:"work_information" validate:"max=1000"`                     // Text field
	ContactInformation  string              `json:"contact_information" validate:"max=1000"`                  // Additional contact information
	Note                string              `json:"note" validate:"max=5000"`                                 // Free text, mapped to vCard NOTE
	Circles             []string            `gorm:"type:text;serializer:json" json:"circles"`                 // Serialize Circles properly
	Activities          []Activity          `gorm:"many2many:activity_contacts;foreignKey:ID;joinForeignKey:ContactID;References:ID;joinReferences:ActivityID" json:"activities,omitempty"`
	Notes               []Note              `json:"notes,omitempty"`                // One-to-many relationship with notes
	Reminders           []Reminder          `json:"reminders,omitempty"`            // One-to-many relationship with reminders
	EmploymentHistories []EmploymentHistory `json:"employment_histories,omitempty"` // One-to-many relationship with employment history entries
	// Set only on a new contact read from a vCard, so that its ANNIVERSARY is created
	// with it as a life event; never loaded. The API has its own life event routes.
	LifeEvents []LifeEvent `json:"-"`

	// Multi-valued vCard fields (stored as JSON arrays). The legacy Email/Phone/Address
	// scalars above are kept in sync (see BeforeSave) as the denormalized "primary" value
	// used for search and list views.
	Emails    []ContactEmail   `gorm:"column:emails;type:text;serializer:json" json:"emails"`
	Phones    []ContactPhone   `gorm:"column:phones;type:text;serializer:json" json:"phones"`
	Addresses []ContactAddress `gorm:"column:addresses;type:text;serializer:json" json:"addresses"`
	URLs      []ContactURL     `gorm:"column:urls;type:text;serializer:json" json:"urls"`
	IMPPs     []ContactIMPP    `gorm:"column:impps;type:text;serializer:json" json:"impps"`
	// Social network profiles (vCard X-SOCIALPROFILE)
	SocialProfiles []ContactSocialProfile `gorm:"column:social_profiles;type:text;serializer:json" json:"social_profiles"`

	// Structured name parts (vCard N)
	Prefix     string `gorm:"type:text" json:"prefix" validate:"max=50"`
	MiddleName string `gorm:"type:text" json:"middle_name" validate:"max=100"`
	Suffix     string `gorm:"type:text" json:"suffix" validate:"max=50"`

	// Organizational fields (vCard ORG / TITLE / ROLE)
	Organization string `gorm:"type:text" json:"organization" validate:"max=200"`
	Department   string `gorm:"type:text" json:"department" validate:"max=200"`
	JobTitle     string `gorm:"type:text" json:"job_title" validate:"max=200"`
	Role         string `gorm:"type:text" json:"role" validate:"max=200"`

	// Deceased status. DeceasedDate is a full YYYY-MM-DD date only (unlike
	// Birthday, no --MM-DD year-unknown variant is supported).
	IsDeceased   bool   `gorm:"default:false" json:"is_deceased"`
	DeceasedDate string `json:"deceased_date" validate:"omitempty,deceased_date"`

	// CardDAV fields
	VCardUID   string `gorm:"column:vcard_uid;index" json:"-"` // Permanent RFC 6350 UID
	VCardExtra string `gorm:"column:vcard_extra" json:"-"`     // JSON for unmapped vCard properties
	ETag       string `gorm:"column:etag" json:"-"`            // Sync conflict detection

	// The Immich person this contact is linked to ("" = none). Set through the Immich
	// operations only: a save of the whole contact omits it (OmitImmichLink), as it
	// may have read the contact before a sync linked it.
	ImmichPersonID string `gorm:"column:immich_person_id;not null;default:''" json:"immich_person_id"`
	// Set when the user removed the link by hand: a sync does not link by name again.
	ImmichUnlinked bool `gorm:"column:immich_unlinked;not null;default:false" json:"-"`

	// Custom fields (user-defined string fields)
	CustomFields map[string]string `gorm:"type:text;serializer:json" json:"custom_fields"`

	Archived bool `gorm:"default:false" json:"archived"`

	// RevertStaleEmployment is set by CardDAV, remote address book pulls and PUT /contacts/:id so a
	// re-push of the job the user just ended doesn't resurrect it. Not persisted. Imports leave
	// it unset on purpose: they are deliberate writes (e.g. rehired at the same
	// company) and reopen the job.
	RevertStaleEmployment bool `gorm:"-" json:"-"`
}

// renders a structured address as a single human-readable line, used to keep the legacy Address scalar in sync for search/list views.
func FormatAddress(a ContactAddress) string {
	parts := []string{}
	for _, p := range []string{a.Street, a.City, a.Region, a.Postal, a.Country} {
		if strings.TrimSpace(p) != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ", ")
}

// BeforeSave keeps the denormalized primary scalars (Email/Phone/Address) in sync
// with the first entry of their respective JSON arrays. Runs on both create and update
func (c *Contact) BeforeSave(tx *gorm.DB) error {
	if len(c.Emails) > 0 {
		c.Email = c.Emails[0].Value
	}
	if len(c.Phones) > 0 {
		if err := c.settlePhones(tx); err != nil {
			return err
		}
		c.Phone = c.Phones[0].Value
	}
	if len(c.Addresses) > 0 {
		c.Address = FormatAddress(c.Addresses[0])
	}
	return nil
}

// generates VCardUID for new contacts
func (c *Contact) BeforeCreate(tx *gorm.DB) error {
	// Generate VCardUID if not set (required for unique constraint)
	if c.VCardUID == "" {
		c.VCardUID = uuid.New().String()
	}
	// Whoever built them did not know the owner yet.
	for i := range c.LifeEvents {
		c.LifeEvents[i].UserID = c.UserID
	}
	return nil
}

func (c *Contact) AfterCreate(tx *gorm.DB) error {
	// Now we have the ID, generate proper ETag
	c.ETag = fmt.Sprintf("e-%d-%d", c.ID, c.UpdatedAt.UnixNano())
	return tx.Model(c).UpdateColumn("etag", c.ETag).Error
}

func (c *Contact) AfterSave(tx *gorm.DB) error {
	if c.ID == 0 {
		return nil
	}

	newETag := fmt.Sprintf("e-%d-%d", c.ID, c.UpdatedAt.UnixNano())
	if newETag != c.ETag {
		c.ETag = newETag
		if err := tx.Model(c).UpdateColumn("etag", c.ETag).Error; err != nil {
			return err
		}
	}
	return c.syncCurrentEmploymentHistory(tx)
}

// syncCurrentEmploymentHistory keeps the "current" (open-ended) EmploymentHistory
// entry in step with the denormalized Organization/Department/JobTitle/Role
// scalars whenever a Contact is saved directly (CSV/Monica import, CardDAV
// sync, PUT /contacts/:id). Editing history
// through its own CRUD endpoints is the other half of the sync: those
// recompute the scalars and save the Contact (services.RecomputeContactEmploymentScalars),
// which lands back here as a no-op because the values already match.
//
// Cost: one extra SELECT per saved contact, including bulk imports and CardDAV
// syncs. Accepted at current scale; batch it if import volume grows.
func (c *Contact) syncCurrentEmploymentHistory(tx *gorm.DB) error {
	var openEntries []EmploymentHistory
	if err := tx.Where("user_id = ? AND contact_id = ? AND end_date = ''", c.UserID, c.ID).Order("id").Find(&openEntries).Error; err != nil {
		return err
	}
	current := MostRecentOpenEntry(openEntries)

	// A save that blanks all four scalars can't express "this contact has no
	// employer": that goes through the EmploymentHistory endpoints (ending or
	// deleting the entry). Re-derive them so the contact keeps matching its history.
	if c.Organization == "" && c.Department == "" && c.JobTitle == "" && c.Role == "" {
		if current == nil {
			return nil
		}
		return c.resetEmploymentScalars(tx, current)
	}

	if current != nil && c.employmentMatches(current) {
		return nil
	}

	// A stale CardDAV client or remote address book re-pushing the job the user
	// just ended must neither resurrect it nor overwrite a newer current job.
	if c.RevertStaleEmployment {
		last, err := c.latestClosedEntry(tx)
		if err != nil {
			return err
		}
		if last != nil && c.employmentMatches(last) {
			return c.resetEmploymentScalars(tx, current)
		}
	}

	if current == nil {
		return tx.Create(&EmploymentHistory{
			UserID:       c.UserID,
			ContactID:    c.ID,
			Organization: c.Organization,
			Department:   c.Department,
			JobTitle:     c.JobTitle,
			Role:         c.Role,
		}).Error
	}

	return tx.Model(current).Updates(map[string]interface{}{
		"organization": c.Organization,
		"department":   c.Department,
		"job_title":    c.JobTitle,
		"role":         c.Role,
	}).Error
}

func (c *Contact) employmentMatches(e *EmploymentHistory) bool {
	return e.Organization == c.Organization && e.Department == c.Department &&
		e.JobTitle == c.JobTitle && e.Role == c.Role
}

// EndedEmploymentMatches reports whether the values are exactly those of the most
// recently ended entry. All-blank values never match, and need no query.
func (c *Contact) EndedEmploymentMatches(tx *gorm.DB, organization, department, jobTitle, role string) (bool, error) {
	if organization == "" && department == "" && jobTitle == "" && role == "" {
		return false, nil
	}
	last, err := c.latestClosedEntry(tx)
	if err != nil || last == nil {
		return false, err
	}
	return last.Organization == organization && last.Department == department &&
		last.JobTitle == jobTitle && last.Role == role, nil
}

// resetEmploymentScalars writes the scalars of the given entry to the contact,
// or blanks them when entry is nil (no current job).
func (c *Contact) resetEmploymentScalars(tx *gorm.DB, entry *EmploymentHistory) error {
	if entry == nil {
		entry = &EmploymentHistory{}
	}
	c.Organization, c.Department, c.JobTitle, c.Role = entry.Organization, entry.Department, entry.JobTitle, entry.Role
	return tx.Model(c).UpdateColumns(map[string]interface{}{
		"organization": c.Organization, "department": c.Department, "job_title": c.JobTitle, "role": c.Role,
	}).Error
}

// latestClosedEntry returns the entry with the latest end date, or nil if there
// is none. Compares parsed dates: end dates may be partial, so string order is wrong.
func (c *Contact) latestClosedEntry(tx *gorm.DB) (*EmploymentHistory, error) {
	var closed []EmploymentHistory
	if err := tx.Where("user_id = ? AND contact_id = ? AND end_date != ''", c.UserID, c.ID).Find(&closed).Error; err != nil {
		return nil, err
	}
	var last *EmploymentHistory
	var lastEnd time.Time
	for i := range closed {
		if end, ok := PartialDateEnd(closed[i].EndDate); ok && (last == nil || end.After(lastEnd)) {
			last, lastEnd = &closed[i], end
		}
	}
	return last, nil
}

// MostRecentOpenEntry picks the open entry whose StartDate is latest. An
// entry with no parseable StartDate loses to any entry that has one; if none
// have a parseable StartDate, the first entry is returned as a deterministic
// fallback. Ties go to the first entry, so callers
// load entries ordered by id (the oldest wins, e.g. the target after a merge).
func MostRecentOpenEntry(entries []EmploymentHistory) *EmploymentHistory {
	var best *EmploymentHistory
	var bestTime time.Time
	for i := range entries {
		e := &entries[i]
		t, ok := PartialDateStart(e.StartDate)
		if !ok {
			continue
		}
		if best == nil || t.After(bestTime) {
			best = e
			bestTime = t
		}
	}
	if best == nil && len(entries) > 0 {
		return &entries[0]
	}
	return best
}

// OmitImmichLink keeps a save of a whole contact from writing its Immich link.
func OmitImmichLink(db *gorm.DB) *gorm.DB { return db.Omit("immich_person_id", "immich_unlinked") }
