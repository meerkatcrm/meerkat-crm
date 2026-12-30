package controllers

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/logger"
	"meerkat/middleware"
	"meerkat/models"
	"meerkat/phone"
	"meerkat/services"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/danielgtaylor/huma/v2"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// RegisterContactOperations adds the contact operations to a, the authenticated API.
func RegisterContactOperations(a huma.API) {
	tags := []string{"contacts"}
	api.Register(a, huma.Operation{
		OperationID: "list-contacts", Method: http.MethodGet, Path: "/contacts",
		Summary: "List contacts, with search, circle and archive filters, sorting and paging", Tags: tags,
	}, listContacts)
	api.Register(a, huma.Operation{
		OperationID: "create-contact", Method: http.MethodPost, Path: "/contacts", DefaultStatus: http.StatusCreated,
		Summary: "Add a contact", Tags: tags,
	}, createContact)
	api.Register(a, huma.Operation{
		OperationID: "list-circles", Method: http.MethodGet, Path: "/contacts/circles",
		Summary: "List the names of all circles contacts are in", Tags: tags,
	}, listCircles)
	api.Register(a, huma.Operation{
		OperationID: "list-phone-countries", Method: http.MethodGet, Path: "/contacts/phone-countries",
		Summary: "List the countries of the converted phone numbers of contacts that are not archived", Tags: tags,
	}, listPhoneCountries)
	api.Register(a, huma.Operation{
		OperationID: "list-random-contacts", Method: http.MethodGet, Path: "/contacts/random",
		Summary: "Pick up to five random contacts to get back in touch with", Tags: tags,
	}, listRandomContacts)
	api.Register(a, huma.Operation{
		OperationID: "list-upcoming-birthdays", Method: http.MethodGet, Path: "/contacts/birthdays",
		Summary: "List the birthdays of this month and the next", Tags: tags,
	}, listUpcomingBirthdays)
	api.Register(a, huma.Operation{
		OperationID: "get-contact", Method: http.MethodGet, Path: "/contacts/{id}",
		Summary: "Get a contact", Tags: tags,
		Description: "Without fields, the contact comes with its notes, activities, relationships, reminders and employment history.",
	}, getContact)
	api.Register(a, huma.Operation{
		OperationID: "update-contact", Method: http.MethodPut, Path: "/contacts/{id}",
		Summary: "Replace a contact's fields", Tags: tags,
		Description: "Every field left out is cleared, except organization, department, job_title and role: " +
			"a blank one keeps its value. Clear those through the employment history endpoints.",
	}, updateContact)
	api.Register(a, huma.Operation{
		OperationID: "delete-contact", Method: http.MethodDelete, Path: "/contacts/{id}",
		Summary: "Move a contact to the trash", Tags: tags,
	}, deleteContact)
	api.Register(a, huma.Operation{
		OperationID: "archive-contact", Method: http.MethodPost, Path: "/contacts/{id}/archive",
		Summary: "Archive a contact and delete its reminders", Tags: tags,
	}, archiveContact)
	api.Register(a, huma.Operation{
		OperationID: "unarchive-contact", Method: http.MethodPost, Path: "/contacts/{id}/unarchive",
		Summary: "Bring an archived contact back", Tags: tags,
	}, unarchiveContact)
	api.Register(a, huma.Operation{
		OperationID: "bulk-update-contacts", Method: http.MethodPost, Path: "/contacts/bulk-update",
		Summary: "Apply one change to many contacts, all or nothing", Tags: tags,
		Description: "Adds or removes circles, sets text fields, or archives and restores. At least one change is required.",
	}, bulkUpdateContacts)
	registerDuplicateOperations(a, tags)
	registerPhoneReviewOperations(a, tags)
	registerPhotoOperations(a, tags)
	registerVCardExportOperations(a, tags)
}

// ContactBody is the request body that creates or replaces a contact.
// It ignores properties it does not know, so a client may send back the contact it
// was given. The values in emails, phones, urls, impps, social_profiles and addresses do not: the
// server never returns anything in them that a request may not carry.
type ContactBody struct {
	api.AcceptUnknownFields
	models.ContactInput
}

func (b *ContactBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, &b.ContactInput)
}

// Contact is a contact as the API returns it. A field that was not asked for with
// ?fields= comes back empty, not left out.
type Contact struct {
	ID                 uint                          `json:"ID"`
	CreatedAt          time.Time                     `json:"CreatedAt"`
	UpdatedAt          time.Time                     `json:"UpdatedAt"`
	Firstname          string                        `json:"firstname"`
	Lastname           string                        `json:"lastname"`
	Nickname           string                        `json:"nickname"`
	Prefix             string                        `json:"prefix"`
	MiddleName         string                        `json:"middle_name"`
	Suffix             string                        `json:"suffix"`
	Gender             string                        `json:"gender" doc:"male, female, other, prefer_not_to_say, or the user's own wording"`
	Pronouns           string                        `json:"pronouns"`
	Email              string                        `json:"email" doc:"The first of emails"`
	Phone              string                        `json:"phone" doc:"The first of phones"`
	Address            string                        `json:"address" doc:"The first of addresses, on one line"`
	Emails             []models.ContactEmail         `json:"emails" nullable:"false"`
	Phones             []models.ContactPhone         `json:"phones" nullable:"false"`
	Addresses          []models.ContactAddress       `json:"addresses" nullable:"false"`
	URLs               []models.ContactURL           `json:"urls" nullable:"false"`
	IMPPs              []models.ContactIMPP          `json:"impps" nullable:"false"`
	SocialProfiles     []models.ContactSocialProfile `json:"social_profiles" nullable:"false" doc:"Social network profiles. type is the service in lower case, such as linkedin; value is the profile, usually its web address."`
	Birthday           string                        `json:"birthday" doc:"YYYY-MM-DD, or --MM-DD when the year is unknown"`
	IsDeceased         bool                          `json:"is_deceased"`
	DeceasedDate       string                        `json:"deceased_date" doc:"YYYY-MM-DD"`
	Photo              string                        `json:"photo" doc:"File name of the profile photo, empty when there is none. Served by GET /contacts/{id}/profile_picture."`
	PhotoThumbnail     string                        `json:"photo_thumbnail" doc:"URL of the photo's thumbnail, empty when there is none"`
	ImmichPersonID     string                        `json:"immich_person_id" doc:"The linked Immich person, empty when there is none. Set with PUT /contacts/{id}/immich-person."`
	HowWeMet           string                        `json:"how_we_met"`
	FoodPreference     string                        `json:"food_preference"`
	WorkInformation    string                        `json:"work_information"`
	ContactInformation string                        `json:"contact_information"`
	Note               string                        `json:"note"`
	Circles            []string                      `json:"circles" nullable:"false"`
	CustomFields       map[string]string             `json:"custom_fields"`
	Organization       string                        `json:"organization" doc:"Organization, department, job_title and role mirror the current employment history entry"`
	Department         string                        `json:"department"`
	JobTitle           string                        `json:"job_title"`
	Role               string                        `json:"role"`
	Archived           bool                          `json:"archived"`

	// The associations are left out when they were not loaded or are empty.
	Relationships       []Relationship      `json:"relationships,omitempty" nullable:"false"`
	Activities          []Activity          `json:"activities,omitempty" nullable:"false"`
	Notes               []Note              `json:"notes,omitempty" nullable:"false"`
	Reminders           []Reminder          `json:"reminders,omitempty" nullable:"false"`
	EmploymentHistories []EmploymentHistory `json:"employment_histories,omitempty" nullable:"false"`
}

// Relationship is a contact's relationship to a person, who may be a contact too.
type Relationship struct {
	ID               uint      `json:"ID"`
	CreatedAt        time.Time `json:"CreatedAt"`
	UpdatedAt        time.Time `json:"UpdatedAt"`
	Name             string    `json:"name"`
	Type             string    `json:"type"`
	Gender           string    `json:"gender"`
	Birthday         string    `json:"birthday"`
	StartDate        string    `json:"start_date" doc:"YYYY, YYYY-MM or YYYY-MM-DD"`
	EndDate          string    `json:"end_date" doc:"Empty while the relationship lasts"`
	ContactID        uint      `json:"contact_id"`
	RelatedContactID *uint     `json:"related_contact_id" nullable:"true"`
	// Only the relationship lists carry the contact at the other end.
	RelatedContact *RelatedContact `json:"related_contact,omitempty" doc:"The contact the relationship points to, in a contact's own relationships"`
	SourceContact  *SourceContact  `json:"source_contact,omitempty" doc:"The contact the relationship belongs to, in the incoming relationships"`
}

// RelatedContact is what a relationship says about the contact it points to.
type RelatedContact struct {
	ID        uint   `json:"ID"`
	Firstname string `json:"firstname"`
	Lastname  string `json:"lastname"`
	Gender    string `json:"gender"`
	Birthday  string `json:"birthday"`
}

// SourceContact names the contact an incoming relationship belongs to.
type SourceContact struct {
	ID        uint   `json:"ID"`
	Firstname string `json:"firstname"`
	Lastname  string `json:"lastname"`
}

func toRelationship(r models.Relationship) Relationship {
	out := Relationship{
		ID: r.ID, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		Name: r.Name, Type: r.Type, Gender: r.Gender, Birthday: r.Birthday,
		StartDate: r.StartDate, EndDate: r.EndDate, ContactID: r.ContactID, RelatedContactID: r.RelatedContactID,
	}
	if c := r.RelatedContact; c != nil {
		out.RelatedContact = &RelatedContact{ID: c.ID, Firstname: c.Firstname, Lastname: c.Lastname, Gender: c.Gender, Birthday: c.Birthday}
	}
	if c := r.SourceContact; c != nil {
		out.SourceContact = &SourceContact{ID: c.ID, Firstname: c.Firstname, Lastname: c.Lastname}
	}
	return out
}

func toEmploymentHistory(e models.EmploymentHistory) EmploymentHistory {
	return EmploymentHistory{
		ID: e.ID, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt, ContactID: e.ContactID,
		Organization: e.Organization, Department: e.Department, JobTitle: e.JobTitle, Role: e.Role,
		StartDate: e.StartDate, EndDate: e.EndDate, Notes: e.Notes,
	}
}

// EmploymentHistory is one job of a contact.
type EmploymentHistory struct {
	ID           uint      `json:"ID"`
	CreatedAt    time.Time `json:"CreatedAt"`
	UpdatedAt    time.Time `json:"UpdatedAt"`
	ContactID    uint      `json:"contact_id"`
	Organization string    `json:"organization"`
	Department   string    `json:"department"`
	JobTitle     string    `json:"job_title"`
	Role         string    `json:"role"`
	StartDate    string    `json:"start_date" doc:"YYYY, YYYY-MM or YYYY-MM-DD"`
	EndDate      string    `json:"end_date" doc:"Empty for the current job"`
	Notes        string    `json:"notes"`
}

// mapSlice converts rows one by one; the result is never nil, so it is [] in JSON.
func mapSlice[T, U any](rows []T, convert func(T) U) []U {
	out := make([]U, len(rows))
	for i, row := range rows {
		out[i] = convert(row)
	}
	return out
}

func same[T any](v T) T { return v }

func toContact(c models.Contact) Contact {
	customFields := c.CustomFields
	if customFields == nil {
		customFields = map[string]string{}
	}
	return Contact{
		ID: c.ID, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
		Firstname: c.Firstname, Lastname: c.Lastname, Nickname: c.Nickname,
		Prefix: c.Prefix, MiddleName: c.MiddleName, Suffix: c.Suffix,
		Gender: c.Gender, Pronouns: c.Pronouns,
		Email: c.Email, Phone: c.Phone, Address: c.Address,
		Emails: mapSlice(c.Emails, same), Phones: mapSlice(c.Phones, same), Addresses: mapSlice(c.Addresses, same),
		URLs: mapSlice(c.URLs, same), IMPPs: mapSlice(c.IMPPs, same), SocialProfiles: mapSlice(c.SocialProfiles, same),
		Birthday: c.Birthday, IsDeceased: c.IsDeceased, DeceasedDate: c.DeceasedDate,
		Photo: c.Photo, PhotoThumbnail: models.ThumbnailURL(c.ID, c.PhotoThumbnailFile), ImmichPersonID: c.ImmichPersonID,
		HowWeMet: c.HowWeMet, FoodPreference: c.FoodPreference, WorkInformation: c.WorkInformation,
		ContactInformation: c.ContactInformation, Note: c.Note,
		Circles: mapSlice(c.Circles, same), CustomFields: customFields,
		Organization: c.Organization, Department: c.Department, JobTitle: c.JobTitle, Role: c.Role,
		Archived: c.Archived,

		Relationships:       mapSlice(c.Relationships, toRelationship),
		Activities:          mapSlice(c.Activities, toActivity),
		Notes:               toNotes(c.Notes),
		Reminders:           mapSlice(c.Reminders, toReminder),
		EmploymentHistories: mapSlice(c.EmploymentHistories, toEmploymentHistory),
	}
}

// ContactSaved is the response to creating a contact.
type ContactSaved struct {
	Message string  `json:"message"`
	Contact Contact `json:"contact"`
}

// ContactPage is one page of contacts.
type ContactPage struct {
	Contacts []Contact `json:"contacts" nullable:"false"`
	Total    int64     `json:"total"`
	Page     int       `json:"page"`
	Limit    int       `json:"limit"`
}

// ContactList is a list of contacts that has no pages.
type ContactList struct {
	Contacts []Contact `json:"contacts" nullable:"false"`
}

// UpcomingBirthdays is the list of birthdays of this month and the next.
type UpcomingBirthdays struct {
	Birthdays []models.Birthday `json:"birthdays" nullable:"false"`
}

type contactBodyInput struct {
	Body ContactBody
}

type idContactBodyInput struct {
	ID   uint `path:"id" minimum:"1"`
	Body ContactBody
}

// contactSelectableFields lists the columns a client may request via ?fields=.
// CONTACT_DETAIL_COLUMNS in frontend/src/ContactDetailPage.tsx must stay in sync;
// frontend/src/contactColumns.test.ts fails when the two drift apart.
var contactSelectableFields = []string{
	"ID", "firstname", "lastname", "nickname", "gender", "pronouns",
	"email", "phone", "birthday", "address", "how_we_met",
	"food_preference", "work_information", "contact_information", "note",
	"circles", "photo", "photo_thumbnail", "custom_fields", "archived",
	"emails", "phones", "addresses", "urls", "impps", "social_profiles",
	"prefix", "middle_name", "suffix", "organization", "department",
	"job_title", "role", "is_deceased", "deceased_date", "immich_person_id",
}

// contactIncludes maps a value of ?includes= to the association it preloads and
// the table whose user_id scopes it.
var contactIncludes = map[string]struct{ association, table string }{
	"notes":              {"Notes", "notes"},
	"activities":         {"Activities", "activities"},
	"relationships":      {"Relationships", "relationships"},
	"reminders":          {"Reminders", "reminders"},
	"employment_history": {"EmploymentHistories", "employment_histories"},
}

// applyContactInput copies every client-writable field except the four employment
// scalars (Organization, Department, JobTitle, Role), which create and update
// treat differently. A new contact field is added here once, for both.
func applyContactInput(contact *models.Contact, in *models.ContactInput) {
	contact.Firstname = in.Firstname
	contact.Lastname = in.Lastname
	contact.Nickname = in.Nickname
	contact.Gender = strings.TrimSpace(in.Gender)
	contact.Pronouns = strings.TrimSpace(in.Pronouns)
	contact.Email = in.Email
	contact.Phone = in.Phone
	contact.Birthday = in.Birthday
	contact.Address = in.Address
	contact.HowWeMet = in.HowWeMet
	contact.FoodPreference = in.FoodPreference
	contact.WorkInformation = in.WorkInformation
	contact.ContactInformation = in.ContactInformation
	contact.Note = in.Note
	contact.Circles = in.Circles
	contact.CustomFields = in.CustomFields
	contact.Emails = in.Emails
	contact.Phones = in.Phones
	// The server's own, restored from the stored entries on save (models.ReconcilePhones).
	for i := range contact.Phones {
		p := &contact.Phones[i]
		p.Typed, p.Rejected, p.Kept = "", "", false
	}
	contact.Addresses = in.Addresses
	contact.URLs = in.URLs
	contact.IMPPs = in.IMPPs
	contact.SocialProfiles = nil
	for _, p := range in.SocialProfiles {
		contact.SocialProfiles = append(contact.SocialProfiles, models.ContactSocialProfile{Type: models.SocialService(p.Type), Value: strings.TrimSpace(p.Value)})
	}
	contact.Prefix = in.Prefix
	contact.MiddleName = in.MiddleName
	contact.Suffix = in.Suffix
	contact.IsDeceased = in.IsDeceased
	contact.DeceasedDate = in.DeceasedDate
}

// selectedContactFields returns the allowed columns named in a ?fields= value.
func selectedContactFields(fields string) []string {
	var selected []string
	for _, field := range strings.Split(fields, ",") {
		if slices.Contains(contactSelectableFields, field) {
			selected = append(selected, field)
		}
	}
	return selected
}

// checkContactDates refuses a new birthday on a day that does not exist.
// Only a value that differs from the stored one is
// checked: every edit sends the stored dates back, and an import or a phone may have
// stored one this would refuse, which must not block the contact's other fields.
func checkContactDates(in *models.ContactInput, stored models.Contact) error {
	if in.Birthday != stored.Birthday {
		if err := checkBirthday(in.Birthday); err != nil {
			return err
		}
	}
	return nil
}

// checkBirthday refuses a birthday on a day that does not exist.
func checkBirthday(birthday string) error {
	if birthday != "" && !models.IsBirthday(birthday) {
		return apperrors.ErrInvalidInput("birthday", "is not a date that exists")
	}
	return nil
}

func createContact(ctx context.Context, in *contactBodyInput) (*out[ContactSaved], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	input := &in.Body.ContactInput
	if err := checkContactDates(input, models.Contact{}); err != nil {
		return nil, err
	}
	contact := models.Contact{
		UserID:       r.userID,
		Organization: input.Organization,
		Department:   input.Department,
		JobTitle:     input.JobTitle,
		Role:         input.Role,
	}
	applyContactInput(&contact, input)
	if err := r.db.Create(&contact).Error; err != nil {
		logger.FromContext(r.c).Error().Err(err).Msg("Error saving contact to database")
		return nil, apperrors.ErrDatabase("Failed to save contact").WithError(err)
	}

	go services.TriggerWebhooks(r.db, r.cfg(), r.userID, "contact.created", contact, r.clock())
	return respond(ContactSaved{Message: "Contact created successfully", Contact: toContact(contact)}), nil
}

// contactListColumns limits a contacts_fts expression to what the contact list and the
// pickers search: names, e-mail addresses and phone numbers. The index also has every other
// text of a contact (migration 49), for the global search.
const contactListColumns = "{firstname lastname nickname email phone emails phones} : "

// filters a contacts query by a free-text term. With an ftsMatch expression, names, e-mail
// addresses and phone numbers are searched in contacts_fts and the matches are joined as
// "hits": hits.hit_rank orders by best match (NULL for a match through a relationship only).
// Without one ("") the search uses LIKE. allFields also searches every other text of the
// contact (organization, addresses, custom fields and so on).
func applyContactSearch(query *gorm.DB, userID uint, searchTerm, match string, allFields bool) *gorm.DB {
	// People without a contact of their own (e.g. a child stored only as
	// a relationship) are found through the contact they belong to.
	const unlinkedRelationship = "relationships.user_id = @user_id AND relationships.deleted_at IS NULL AND relationships.related_contact_id IS NULL AND "
	args := []any{searchArg(searchTerm), sql.Named("user_id", userID)}

	if match != "" {
		if !allFields {
			match = contactListColumns + "(" + match + ")"
		}
		// An inner join on a subquery that runs once: a LEFT JOIN or an OR would run the
		// MATCH again for every contact (2 s instead of 2 ms on 20,000 contacts).
		return query.Joins("JOIN (SELECT hit_id, MIN(hit_rank) AS hit_rank FROM ("+
			// bm25 with the three name columns weighted: a match in a name comes before one in an address or number
			"SELECT rowid AS hit_id, bm25(contacts_fts, 10.0, 10.0, 10.0) AS hit_rank FROM contacts_fts WHERE contacts_fts MATCH @match"+
			" UNION ALL SELECT contact_id, NULL FROM relationships WHERE "+unlinkedRelationship+likeAny("relationships.name")+
			") GROUP BY hit_id) AS hits ON hits.hit_id = contacts.id",
			append(args, sql.Named("match", match))...)
	}
	relationshipMatch := "EXISTS (SELECT 1 FROM relationships WHERE relationships.contact_id = contacts.id AND " + unlinkedRelationship + likeAny("relationships.name") + ")"
	const jsonValue = "json_extract(json_each.value, '$.value')"
	if allFields {
		// The other text is only in the index, in one column
		relationshipMatch += " OR contacts.id IN (SELECT rowid FROM contacts_fts WHERE " + likeAny("details") + ")"
	}
	phones := ""
	if phoneLike.MatchString(searchTerm) {
		phones, args = phoneDigitsMatch(query, userID, searchTerm, args)
	}
	return query.Where(
		likeAny("firstname", "lastname", "nickname",
			"(firstname || ' ' || lastname)", "(nickname || ' ' || lastname)",
			"email", "phone")+
			" OR (json_valid(emails) AND EXISTS (SELECT 1 FROM json_each(contacts.emails) WHERE "+likeAny(jsonValue)+"))"+
			" OR (json_valid(phones) AND EXISTS (SELECT 1 FROM json_each(contacts.phones) WHERE "+likeAny(jsonValue, "json_extract(json_each.value, '$.typed')")+"))"+
			phones+
			" OR "+relationshipMatch,
		args...,
	)
}

// phoneDigitsMatch finds a number however it is spaced or punctuated, and a complete
// national one also in the E.164 form it has in the user's default country. It returns the
// condition to add, starting with " OR", and args with what it binds.
func phoneDigitsMatch(query *gorm.DB, userID uint, term string, args []any) (string, []any) {
	const punctuation = " -./()"
	digits := strings.Map(func(r rune) rune {
		if strings.ContainsRune(punctuation, r) || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, term)
	// Fewer digits are in too many numbers for their spacing to mean nothing.
	if len(phone.Digits(digits)) < 4 {
		return "", args
	}
	compact := func(expr string) string {
		for _, c := range punctuation {
			expr = "replace(" + expr + ", '" + string(c) + "', '')"
		}
		// Tabs and no-break spaces, as pasted or imported numbers hold them.
		for _, c := range []string{"9", "160", "8239"} {
			expr = "replace(" + expr + ", char(" + c + "), '')"
		}
		return expr
	}
	conds := []string{compact("phone") + " LIKE @digits",
		"EXISTS (SELECT 1 FROM " + phoneRows + " WHERE " +
			compact("json_extract(json_each.value, '$.value')") + " LIKE @digits OR " +
			compact("json_extract(json_each.value, '$.typed')") + " LIKE @digits)"}
	args = append(args, sql.Named("digits", "%"+digits+"%"))
	region, err := models.DefaultRegion(query.Session(&gorm.Session{NewDB: true}), userID)
	if err != nil {
		_ = query.AddError(err)
		return "", args
	}
	if e164 := phone.Parse(term, region).E164; e164 != "" {
		conds = append(conds, "EXISTS (SELECT 1 FROM "+phoneRows+" WHERE json_extract(json_each.value, '$.value') = @e164)")
		args = append(args, sql.Named("e164", e164))
	}
	return " OR " + strings.Join(conds, " OR "), args
}

// orderContactHits orders a query filtered by applyContactSearch: contacts that are not
// archived first, then the best match (the index rank, or for a substring search, names
// that start with the term).
func orderContactHits(query *gorm.DB, searchTerm, match string) *gorm.DB {
	if match != "" {
		return query.Order("contacts.archived, hits.hit_rank IS NULL, hits.hit_rank, contacts.id DESC")
	}
	prefix := strings.TrimPrefix(searchArg(searchTerm).Value.(string), "%")
	return query.Order(clause.OrderBy{Expression: clause.Expr{
		SQL:                `contacts.archived, (firstname LIKE ? ESCAPE '\' OR lastname LIKE ? ESCAPE '\') DESC, contacts.id DESC`,
		Vars:               []any{prefix, prefix},
		WithoutParentheses: true,
	}})
}

type listContactsInput struct {
	// Strings, so a value that is not allowed falls back to its default instead of failing.
	Page            string `query:"page" doc:"Page number, from 1 (default 1)"`
	Limit           string `query:"limit" doc:"Page size, 1 to 100 (default 25)"`
	Search          string `query:"search" doc:"Text in a name, e-mail address or phone number, or the name of a related person who is not a contact. Best match first, unless sort is given"`
	Circle          string `query:"circle" doc:"Only contacts in this circle"`
	PhoneCountry    string `query:"phone_country" doc:"Only contacts with a converted number of this country, as a two-letter code such as FR"`
	Archived        string `query:"archived" doc:"true lists the archived contacts instead of the others"`
	IncludeArchived string `query:"include_archived" doc:"true lists archived contacts along with the others"`
	Sort            string `query:"sort" doc:"firstname, lastname, id (default) or random"`
	Order           string `query:"order" doc:"asc or desc (default)"`
	Fields          string `query:"fields" doc:"Comma-separated fields to return, such as ID,firstname,photo_thumbnail. The others come back empty. Default: all"`
	Includes        string `query:"includes" doc:"Comma-separated associations to load: notes, activities, relationships, reminders, employment_history"`
}

// phoneRows and phoneRegion read the region of each phone of a contact. A legacy
// row may hold something else than a list of objects, on which SQLite's JSON
// functions would fail the whole query.
const (
	phoneRows   = "json_each(CASE WHEN json_valid(contacts.phones) THEN contacts.phones ELSE '[]' END)"
	phoneRegion = "CASE WHEN json_each.type = 'object' THEN json_extract(json_each.value, '$.region') END"
)

func listContacts(ctx context.Context, in *listContactsInput) (*out[ContactPage], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	pagination := paginationOf(in.Page, in.Limit)

	selectedFields := slices.Clone(contactSelectableFields) // all allowed fields if none are named
	if in.Fields != "" {
		selectedFields = selectedContactFields(in.Fields)
	}

	sortField, sortOrder := in.Sort, in.Order
	if !slices.Contains([]string{"firstname", "lastname", "id", "random"}, sortField) {
		sortField = "id"
	}
	if sortOrder != "asc" && sortOrder != "desc" {
		sortOrder = "desc"
	}

	includeArchived := in.IncludeArchived == "true"
	archivedOnly := in.Archived == "true"
	match, _ := ftsMatch(in.Search)

	// The page query and the count query must apply exactly the same filters.
	filtered := func() *gorm.DB {
		query := r.db.Model(&models.Contact{}).Where("user_id = ?", r.userID)
		if !includeArchived {
			query = query.Where("archived = ?", archivedOnly)
		}
		if in.Search != "" {
			query = applyContactSearch(query, r.userID, in.Search, match, false)
		}
		if in.Circle != "" {
			query = query.Where("EXISTS (SELECT 1 FROM json_each(contacts.circles) WHERE json_each.value = ?)", in.Circle)
		}
		if in.PhoneCountry != "" {
			query = query.Where("EXISTS (SELECT 1 FROM "+phoneRows+" WHERE "+phoneRegion+" = ?)", in.PhoneCountry)
		}
		return query
	}

	query := filtered().Limit(pagination.Limit).Offset(pagination.Offset)

	// For search with include_archived, order non-archived first
	if includeArchived && in.Search != "" {
		query = query.Order("archived ASC")
	}
	// A search lists the best match first, unless the caller asked for an order: the index
	// rank, or for a substring search, names that start with the term
	if in.Search != "" && in.Sort == "" {
		query = orderContactHits(query, in.Search, match)
	} else if sortField == "random" {
		query = query.Order("RANDOM()")
	} else if sortField == "id" {
		query = query.Order("contacts.id " + sortOrder)
	} else {
		// Equal names are ordered by id, so a page of the list holds the same contacts
		// on every request: the detail page steps through the list one page at a time.
		query = query.Order(sortField + " " + sortOrder + ", contacts.id " + sortOrder)
	}

	if len(selectedFields) > 0 {
		query = query.Select(thumbnailColumns(selectedFields))
	}

	for _, rel := range strings.Split(in.Includes, ",") {
		if preload, ok := contactIncludes[rel]; ok {
			query = query.Preload(preload.association, preload.table+".user_id = ?", r.userID)
		}
	}

	var contacts []models.Contact
	if err := query.Find(&contacts).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve contacts").WithError(err)
	}

	var total int64
	if err := filtered().Count(&total).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to count contacts").WithError(err)
	}

	return respond(ContactPage{
		Contacts: mapSlice(contacts, toContact), Total: total, Page: pagination.Page, Limit: pagination.Limit,
	}), nil
}

func listRandomContacts(ctx context.Context, _ *struct{}) (*out[ContactList], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	var contacts []models.Contact
	err = r.db.Model(&models.Contact{}).Where("user_id = ?", r.userID).Where("archived = ? AND is_deceased = ?", false, false).
		// These are "get back in touch" suggestions, which never include the user themself.
		Scopes(models.ExcludeSelfContact(r.userID)).
		Select("ID", "firstname", "lastname", "nickname", "circles", "photo_thumbnail_file", "organization", "email").
		Order("RANDOM()").Limit(5).
		Find(&contacts).Error
	if err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve contacts").WithError(err)
	}
	return respond(ContactList{Contacts: mapSlice(contacts, toContact)}), nil
}

func listUpcomingBirthdays(ctx context.Context, _ *struct{}) (*out[UpcomingBirthdays], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	birthdays, err := services.GetUpcomingBirthdays(r.db, r.userID, middleware.RequestNow(r.c))
	if err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve upcoming birthdays").WithError(err)
	}
	return respond(UpcomingBirthdays{Birthdays: mapSlice(birthdays, same)}), nil
}

type getContactInput struct {
	ID     uint   `path:"id" minimum:"1"`
	Fields string `query:"fields" doc:"Comma-separated fields to return, such as ID,firstname,photo_thumbnail. The others come back empty, and no association is loaded. Default: all, with the associations"`
}

func getContact(ctx context.Context, in *getContactInput) (*out[Contact], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	query := r.db.Where("user_id = ?", r.userID)
	if selectedFields := selectedContactFields(in.Fields); len(selectedFields) > 0 {
		// Partial fetch: only select requested fields, skip preloading associations
		query = query.Select(thumbnailColumns(selectedFields))
	} else {
		// Full fetch: preload all associations
		for _, preload := range contactIncludes {
			query = query.Preload(preload.association, preload.table+".user_id = ?", r.userID)
		}
	}

	var contact models.Contact
	if err := query.First(&contact, "id = ?", in.ID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrNotFound("Contact").WithDetails("id", in.ID)
		}
		return nil, apperrors.ErrDatabase("Failed to retrieve contact").WithError(err)
	}
	return respond(toContact(contact)), nil
}

func updateContact(ctx context.Context, in *idContactBodyInput) (*out[Contact], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	contact, appErr := loadOwned[models.Contact](r.db, r.userID, in.ID, "Contact")
	if appErr != nil {
		return nil, appErr
	}
	input := &in.Body.ContactInput
	if err := checkContactDates(input, contact); err != nil {
		return nil, err
	}

	applyContactInput(&contact, input)
	// Organization, Department, JobTitle and Role mirror the current employment
	// history entry. Saving the contact applies a change to that entry, or creates
	// one if there is none (Contact.syncCurrentEmploymentHistory). The input can't
	// tell a missing field from a blank one, so blank keeps the stored value: a
	// partial PUT must not wipe the rest of the job. Clearing a field goes through
	// the employment history endpoints.
	organization := strings.TrimSpace(input.Organization)
	department := strings.TrimSpace(input.Department)
	jobTitle := strings.TrimSpace(input.JobTitle)
	role := strings.TrimSpace(input.Role)
	// A client holding an old copy of the contact must not bring back a job the
	// user has since ended, or overwrite a newer one. This compares what was sent:
	// merged with the current job's values, it would no longer match the ended job.
	stale, staleErr := contact.EndedEmploymentMatches(r.db, organization, department, jobTitle, role)
	if staleErr != nil {
		return nil, apperrors.ErrDatabase("Failed to update contact").WithError(staleErr)
	}
	if !stale {
		contact.Organization = cmp.Or(organization, contact.Organization)
		contact.Department = cmp.Or(department, contact.Department)
		contact.JobTitle = cmp.Or(jobTitle, contact.JobTitle)
		contact.Role = cmp.Or(role, contact.Role)
	}
	// Also covers a partial PUT whose merged values equal the ended job.
	contact.RevertStaleEmployment = true

	if err := updateLoaded(r.db.Scopes(models.OmitImmichLink), &contact); err != nil {
		return nil, saveError(err, "Contact", "Failed to update contact")
	}

	go services.TriggerWebhooks(r.db, r.cfg(), r.userID, "contact.updated", contact, r.clock())
	return respond(toContact(contact)), nil
}

func deleteContact(ctx context.Context, in *idInput) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	contact, appErr := loadOwned[models.Contact](r.db, r.userID, in.ID, "Contact")
	if appErr != nil {
		return nil, appErr
	}

	// The contact goes to the trash. Its photo and its notes' images stay on disk
	// until it is purged from there (services.PurgeTrashedContact).
	err = r.db.Transaction(func(tx *gorm.DB) error {
		return models.DeleteContactCascade(tx, r.userID, contact.ID)
	})
	if err != nil {
		return nil, apperrors.ErrDatabase("Failed to delete contact and associated data").WithError(err)
	}

	go services.TriggerWebhooks(r.db, r.cfg(), r.userID, "contact.deleted", gin.H{"id": contact.ID}, r.clock())
	return respond(MessageBody{Message: "Contact deleted"}), nil
}

// deleteContactPhotos removes the profile photo file for a contact
// Note: thumbnails are stored as base64 in the database, not as files
func deleteContactPhotos(c *gin.Context, contact models.Contact) {
	uploadDir := os.Getenv("PROFILE_PHOTO_DIR")
	if uploadDir == "" {
		return
	}

	log := logger.FromContext(c)

	// Delete main photo if it exists
	if contact.Photo != "" {
		photoPath := filepath.Join(uploadDir, contact.Photo)
		if err := os.Remove(photoPath); err != nil && !os.IsNotExist(err) {
			log.Warn().Err(err).Str("path", photoPath).Msg("Failed to delete contact photo")
		} else if err == nil {
			log.Debug().Str("path", photoPath).Msg("Deleted contact photo")
		}
	}

	// Delete the thumbnail file if it exists
	if contact.PhotoThumbnailFile != "" && !strings.ContainsAny(contact.PhotoThumbnailFile, `/\`) {
		thumbnailPath := filepath.Join(uploadDir, contact.PhotoThumbnailFile)
		if err := os.Remove(thumbnailPath); err != nil && !os.IsNotExist(err) {
			log.Warn().Err(err).Str("path", thumbnailPath).Msg("Failed to delete contact thumbnail")
		} else if err == nil {
			log.Debug().Str("path", thumbnailPath).Msg("Deleted contact thumbnail")
		}
	}
}

// thumbnailColumns maps the API field "photo_thumbnail" to the column that holds the
// thumbnail's file name; the legacy base64 column is never selected by list queries.
// The thumbnail URL needs the contact's ID, so ID is added when it was not requested.
func thumbnailColumns(fields []string) []string {
	out := make([]string, len(fields))
	hasThumbnail := false
	for i, f := range fields {
		if f == "photo_thumbnail" {
			f = "photo_thumbnail_file"
			hasThumbnail = true
		}
		out[i] = f
	}
	if hasThumbnail && !slices.Contains(out, "ID") {
		out = append(out, "ID")
	}
	return out
}

// NameList is a list of names. It describes itself, because huma would
// call a list that is the whole response body nullable.
type NameList []string

func (NameList) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{Type: huma.TypeArray, Items: &huma.Schema{Type: huma.TypeString}}
}

func listCircles(ctx context.Context, _ *struct{}) (*out[NameList], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	circles := NameList{}
	err = r.db.Raw(`SELECT DISTINCT json_each.value AS circle
	               FROM contacts, json_each(contacts.circles)
	               WHERE contacts.user_id = ?`, r.userID).Scan(&circles).Error
	if err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve circles").WithError(err)
	}
	return respond(circles), nil
}

// listPhoneCountries leaves archived contacts out, as the contact list does by default.
func listPhoneCountries(ctx context.Context, _ *struct{}) (*out[NameList], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	countries := NameList{}
	err = r.db.Raw("SELECT DISTINCT "+phoneRegion+" AS region FROM contacts, "+phoneRows+
		" WHERE contacts.user_id = ? AND contacts.deleted_at IS NULL AND contacts.archived = ?"+
		" AND "+phoneRegion+" <> '' ORDER BY region", r.userID, false).
		Scan(&countries).Error
	if err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve phone countries").WithError(err)
	}
	return respond(countries), nil
}

func archiveContact(ctx context.Context, in *idInput) (*out[Contact], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	contact, appErr := loadOwned[models.Contact](r.db, r.userID, in.ID, "Contact")
	if appErr != nil {
		return nil, appErr
	}

	err = r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("contact_id = ? AND user_id = ?", contact.ID, r.userID).Delete(&models.Reminder{}).Error; err != nil {
			return err
		}
		return tx.Model(&contact).Update("archived", true).Error
	})
	if err != nil {
		return nil, apperrors.ErrDatabase("Failed to archive contact").WithError(err)
	}

	contact.Archived = true
	return respond(toContact(contact)), nil
}

func unarchiveContact(ctx context.Context, in *idInput) (*out[Contact], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	contact, appErr := loadOwned[models.Contact](r.db, r.userID, in.ID, "Contact")
	if appErr != nil {
		return nil, appErr
	}
	if err := r.db.Model(&contact).Update("archived", false).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to unarchive contact").WithError(err)
	}

	contact.Archived = false
	return respond(toContact(contact)), nil
}
