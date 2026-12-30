package controllers

import (
	"bytes"
	"cmp"
	"context"
	"encoding/csv"
	"fmt"
	"meerkat/api"
	"meerkat/carddav"
	apperrors "meerkat/errors"
	"meerkat/logger"
	"meerkat/middleware"
	"meerkat/models"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"
	"gorm.io/gorm"
)

// RegisterDataExportOperations adds the export of a whole account as one CSV file,
// and the import that reads such a file back.
func RegisterDataExportOperations(a huma.API) {
	tags := []string{"data export"}
	api.Register(a, huma.Operation{
		OperationID: "export-data", Method: http.MethodGet, Path: "/export",
		Summary: "Download all of the account's data as one CSV file", Tags: tags,
		Description: "The file holds one section each for contacts, relationships, activities, notes, life events, employment history, gifts and reminders " +
			"(`=== CONTACTS ===` and so on). `POST /import` reads it back.",
		Responses: map[string]*huma.Response{"200": {
			Description: "The CSV file, as an attachment",
			Content:     map[string]*huma.MediaType{"text/csv": {Schema: &huma.Schema{Type: "string"}}},
		}},
	}, exportData)
	api.Register(a, huma.Operation{
		OperationID: "import-data", Method: http.MethodPost, Path: "/import",
		Summary: "Import a data export into the account", Tags: tags,
		Description: "Takes a CSV file of at most 10 MB that `GET /export` produced. What the account already holds " +
			"is counted as existing and not added again, so the same file can be imported twice.",
	}, importData)
	// huma documents a decoded multipart body as optional; this one needs its file.
	a.OpenAPI().Paths["/import"].Post.RequestBody.Required = true
}

// exportData writes all of the caller's data as CSV sections in one file.
func exportData(ctx context.Context, _ *struct{}) (*huma.StreamResponse, error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	db, userID := r.db, r.userID
	log := logger.FromContext(r.c)

	// Fetch user to get custom field names
	var user models.User
	if err := db.First(&user, userID).Error; err != nil {
		log.Error().Err(err).Msg("Failed to fetch user for export")
		return nil, apperrors.ErrInternal("Failed to fetch user")
	}
	customFieldNames := user.CustomFieldNames
	if customFieldNames == nil {
		customFieldNames = []string{}
	}

	// Fetch all user data
	var contacts []models.Contact
	if err := db.Where("user_id = ?", userID).
		Preload("Relationships", "relationships.user_id = ?", userID).
		Preload("Relationships.RelatedContact", func(db *gorm.DB) *gorm.DB {
			return db.Select("id", "firstname", "lastname").Where("user_id = ?", userID)
		}).
		Order("firstname ASC, lastname ASC").
		Find(&contacts).Error; err != nil {
		log.Error().Err(err).Msg("Failed to fetch contacts for export")
		return nil, apperrors.ErrInternal("Failed to fetch contacts")
	}

	var activities []models.Activity
	if err := db.Where("user_id = ?", userID).
		Preload("Contacts").
		Order("date DESC").
		Find(&activities).Error; err != nil {
		log.Error().Err(err).Msg("Failed to fetch activities for export")
		return nil, apperrors.ErrInternal("Failed to fetch activities")
	}

	var notes []models.Note
	if err := db.Where("user_id = ?", userID).
		Preload("Contact").
		Order("date DESC").
		Find(&notes).Error; err != nil {
		log.Error().Err(err).Msg("Failed to fetch notes for export")
		return nil, apperrors.ErrInternal("Failed to fetch notes")
	}

	var reminders []models.Reminder
	if err := db.Where("user_id = ?", userID).
		Preload("Contact").
		Order("remind_at ASC").
		Find(&reminders).Error; err != nil {
		log.Error().Err(err).Msg("Failed to fetch reminders for export")
		return nil, apperrors.ErrInternal("Failed to fetch reminders")
	}

	var lifeEvents []models.LifeEvent
	if err := db.Where("user_id = ?", userID).Order("contact_id ASC, date ASC, id ASC").Find(&lifeEvents).Error; err != nil {
		log.Error().Err(err).Msg("Failed to fetch life events for export")
		return nil, apperrors.ErrInternal("Failed to fetch life events")
	}

	// Jobs and gifts of a contact in the trash are left out with it.
	var jobs []models.EmploymentHistory
	if err := db.Where("user_id = ? AND contact_id IN (SELECT id FROM contacts WHERE user_id = ? AND deleted_at IS NULL)", userID, userID).
		Order("contact_id ASC, id ASC").Find(&jobs).Error; err != nil {
		log.Error().Err(err).Msg("Failed to fetch employment history for export")
		return nil, apperrors.ErrInternal("Failed to fetch employment history")
	}

	var gifts []models.Gift
	if err := db.Where("user_id = ?", userID).
		Preload("Contacts", "contacts.user_id = ?", userID).
		Order("date DESC, id DESC").
		Find(&gifts).Error; err != nil {
		log.Error().Err(err).Msg("Failed to fetch gifts for export")
		return nil, apperrors.ErrInternal("Failed to fetch gifts")
	}

	// Generate combined CSV content
	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)

	// Write contacts section
	buf.WriteString("=== CONTACTS ===\n")
	writer.Flush()

	// One list shared with the importer (services.ImportDataExport), so a column added
	// here is read back as that field, not mistaken for a custom field.
	contactHeaders := slices.Clone(models.ContactExportHeaders)
	// Add custom field names as additional headers
	contactHeaders = append(contactHeaders, customFieldNames...)
	if err := writer.Write(contactHeaders); err != nil {
		log.Error().Err(err).Msg("Failed to write contact headers")
		return nil, apperrors.ErrInternal("Failed to generate export")
	}

	for _, contact := range contacts {
		record := []string{
			fmt.Sprintf("%d", contact.ID),
			contact.Firstname,
			contact.Lastname,
			contact.Nickname,
			contact.Gender,
			contact.Pronouns,
			contact.Email,
			contact.Phone,
			contact.Birthday,
			contact.Address,
			contact.HowWeMet,
			contact.FoodPreference,
			contact.WorkInformation,
			contact.ContactInformation,
			contact.Note,
			strings.Join(contact.Circles, "; "),
			contact.Prefix,
			contact.MiddleName,
			contact.Suffix,
			contact.Organization,
			contact.Department,
			contact.JobTitle,
			contact.Role,
			strconv.FormatBool(contact.IsDeceased),
			contact.DeceasedDate,
			strconv.FormatBool(contact.Archived),
			joinTyped(contact.Emails, func(e models.ContactEmail) (string, string) { return e.Type, e.Value }),
			joinTyped(contact.Phones, func(p models.ContactPhone) (string, string) { return p.Type, p.Value }),
			joinTyped(contact.Phones, func(p models.ContactPhone) (string, string) { return p.Type, cmp.Or(p.Typed, p.Value) }),
			joinTyped(contact.Addresses, func(a models.ContactAddress) (string, string) { return a.Type, models.FormatAddress(a) }),
			joinTyped(contact.URLs, func(u models.ContactURL) (string, string) { return u.Type, u.Value }),
			joinTyped(contact.IMPPs, func(i models.ContactIMPP) (string, string) { return i.Type, i.Value }),
			joinTyped(contact.SocialProfiles, func(p models.ContactSocialProfile) (string, string) { return p.Type, p.Value }),
			contact.CreatedAt.Format(time.RFC3339),
			contact.UpdatedAt.Format(time.RFC3339),
		}
		// Add custom field values
		for _, fieldName := range customFieldNames {
			value := ""
			if contact.CustomFields != nil {
				value = contact.CustomFields[fieldName]
			}
			record = append(record, value)
		}
		if err := writer.Write(record); err != nil {
			log.Error().Err(err).Msg("Failed to write contact record")
			return nil, apperrors.ErrInternal("Failed to generate export")
		}
	}
	writer.Flush()

	// Write relationships section
	buf.WriteString("\n=== RELATIONSHIPS ===\n")

	relationshipHeaders := []string{
		"ID", "Contact ID", "Contact Name", "Name", "Type", "Gender", "Birthday",
		"Related Contact ID", "Related Contact Name", "Created At", "Updated At",
		// Appended last so existing column positions stay stable for consumers.
		"Start Date", "End Date",
	}
	if err := writer.Write(relationshipHeaders); err != nil {
		log.Error().Err(err).Msg("Failed to write relationship headers")
		return nil, apperrors.ErrInternal("Failed to generate export")
	}

	for _, contact := range contacts {
		for _, rel := range contact.Relationships {
			relatedContactName := ""
			if rel.RelatedContact != nil {
				relatedContactName = fmt.Sprintf("%s %s", rel.RelatedContact.Firstname, rel.RelatedContact.Lastname)
			}
			relatedContactID := ""
			if rel.RelatedContactID != nil {
				relatedContactID = fmt.Sprintf("%d", *rel.RelatedContactID)
			}

			record := []string{
				fmt.Sprintf("%d", rel.ID),
				fmt.Sprintf("%d", contact.ID),
				fmt.Sprintf("%s %s", contact.Firstname, contact.Lastname),
				rel.Name,
				rel.Type,
				rel.Gender,
				rel.Birthday,
				relatedContactID,
				relatedContactName,
				rel.CreatedAt.Format(time.RFC3339),
				rel.UpdatedAt.Format(time.RFC3339),
				rel.StartDate,
				rel.EndDate,
			}
			if err := writer.Write(record); err != nil {
				log.Error().Err(err).Msg("Failed to write relationship record")
				return nil, apperrors.ErrInternal("Failed to generate export")
			}
		}
	}
	writer.Flush()

	// Write activities section
	buf.WriteString("\n=== ACTIVITIES ===\n")

	activityHeaders := []string{
		"ID", "Title", "Description", "Location", "Date", "Contact Names", "Created At", "Updated At",
		// Appended last so existing column positions stay stable for consumers. Lets a
		// re-import link activities to the right contacts when two share a name.
		"Contact IDs",
		"End Date",
	}
	if err := writer.Write(activityHeaders); err != nil {
		log.Error().Err(err).Msg("Failed to write activity headers")
		return nil, apperrors.ErrInternal("Failed to generate export")
	}

	for _, activity := range activities {
		contactNames := make([]string, len(activity.Contacts))
		contactIDs := make([]string, len(activity.Contacts))
		for i, contact := range activity.Contacts {
			contactNames[i] = fmt.Sprintf("%s %s", contact.Firstname, contact.Lastname)
			contactIDs[i] = strconv.FormatUint(uint64(contact.ID), 10)
		}
		endDate := ""
		if activity.EndDate != nil {
			endDate = activity.EndDate.Format(time.RFC3339)
		}
		record := []string{
			fmt.Sprintf("%d", activity.ID),
			activity.Title,
			activity.Description,
			activity.Location,
			activity.Date.Format(time.RFC3339),
			strings.Join(contactNames, "; "),
			activity.CreatedAt.Format(time.RFC3339),
			activity.UpdatedAt.Format(time.RFC3339),
			strings.Join(contactIDs, "; "),
			endDate,
		}
		if err := writer.Write(record); err != nil {
			log.Error().Err(err).Msg("Failed to write activity record")
			return nil, apperrors.ErrInternal("Failed to generate export")
		}
	}
	writer.Flush()

	// Write notes section
	buf.WriteString("\n=== NOTES ===\n")

	noteHeaders := []string{
		"ID", "Contact ID", "Contact Name", "Content", "Date", "Created At", "Updated At",
	}
	if err := writer.Write(noteHeaders); err != nil {
		log.Error().Err(err).Msg("Failed to write note headers")
		return nil, apperrors.ErrInternal("Failed to generate export")
	}

	for _, note := range notes {
		contactID := ""
		contactName := ""
		if note.ContactID != nil {
			contactID = fmt.Sprintf("%d", *note.ContactID)
			contactName = fmt.Sprintf("%s %s", note.Contact.Firstname, note.Contact.Lastname)
		}
		record := []string{
			fmt.Sprintf("%d", note.ID),
			contactID,
			contactName,
			note.Content,
			note.Date.Format(time.RFC3339),
			note.CreatedAt.Format(time.RFC3339),
			note.UpdatedAt.Format(time.RFC3339),
		}
		if err := writer.Write(record); err != nil {
			log.Error().Err(err).Msg("Failed to write note record")
			return nil, apperrors.ErrInternal("Failed to generate export")
		}
	}
	writer.Flush()

	// Write life events section
	buf.WriteString("\n=== LIFE EVENTS ===\n")
	if err := writer.Write([]string{"ID", "Contact ID", "Contact Name", "Type", "Date", "Note"}); err != nil {
		log.Error().Err(err).Msg("Failed to write life event headers")
		return nil, apperrors.ErrInternal("Failed to generate export")
	}
	contactNames := make(map[uint]string, len(contacts))
	for _, contact := range contacts {
		contactNames[contact.ID] = fmt.Sprintf("%s %s", contact.Firstname, contact.Lastname)
	}
	for _, event := range lifeEvents {
		record := []string{
			fmt.Sprintf("%d", event.ID), fmt.Sprintf("%d", event.ContactID), contactNames[event.ContactID],
			event.Type, event.Date, event.Note,
		}
		if err := writer.Write(record); err != nil {
			log.Error().Err(err).Msg("Failed to write life event record")
			return nil, apperrors.ErrInternal("Failed to generate export")
		}
	}
	writer.Flush()

	// Write employment history section
	buf.WriteString("\n=== EMPLOYMENT HISTORY ===\n")
	if err := writer.Write([]string{
		"ID", "Contact ID", "Contact Name", "Organization", "Department", "Job Title", "Role",
		"Start Date", "End Date", "Notes", "Created At", "Updated At",
	}); err != nil {
		log.Error().Err(err).Msg("Failed to write employment history headers")
		return nil, apperrors.ErrInternal("Failed to generate export")
	}
	for _, job := range jobs {
		record := []string{
			fmt.Sprintf("%d", job.ID), fmt.Sprintf("%d", job.ContactID), contactNames[job.ContactID],
			job.Organization, job.Department, job.JobTitle, job.Role,
			job.StartDate, job.EndDate, job.Notes,
			job.CreatedAt.Format(time.RFC3339), job.UpdatedAt.Format(time.RFC3339),
		}
		if err := writer.Write(record); err != nil {
			log.Error().Err(err).Msg("Failed to write employment history record")
			return nil, apperrors.ErrInternal("Failed to generate export")
		}
	}
	writer.Flush()

	// Write gifts section
	buf.WriteString("\n=== GIFTS ===\n")
	if err := writer.Write([]string{
		"ID", "Title", "Description", "URL", "Status", "Date", "Contact Names", "Contact IDs", "Created At", "Updated At",
	}); err != nil {
		log.Error().Err(err).Msg("Failed to write gift headers")
		return nil, apperrors.ErrInternal("Failed to generate export")
	}
	exportedGifts := 0
	for _, gift := range gifts {
		// A gift is only reached through a contact: one whose contacts are all in the
		// trash is left out with them.
		if len(gift.Contacts) == 0 {
			continue
		}
		names := make([]string, len(gift.Contacts))
		ids := make([]string, len(gift.Contacts))
		for i, contact := range gift.Contacts {
			names[i] = fmt.Sprintf("%s %s", contact.Firstname, contact.Lastname)
			ids[i] = strconv.FormatUint(uint64(contact.ID), 10)
		}
		record := []string{
			fmt.Sprintf("%d", gift.ID), gift.Title, gift.Description, gift.URL, gift.Status, gift.Date,
			strings.Join(names, "; "), strings.Join(ids, "; "),
			gift.CreatedAt.Format(time.RFC3339), gift.UpdatedAt.Format(time.RFC3339),
		}
		if err := writer.Write(record); err != nil {
			log.Error().Err(err).Msg("Failed to write gift record")
			return nil, apperrors.ErrInternal("Failed to generate export")
		}
		exportedGifts++
	}
	writer.Flush()

	// Write reminders section
	buf.WriteString("\n=== REMINDERS ===\n")

	reminderHeaders := []string{
		"ID", "Contact ID", "Contact Name", "Message", "Remind At", "Recurrence",
		"By Mail", "Reoccur From Completion", "Completed", "Last Sent", "Created At", "Updated At",
		// Appended last so existing column positions stay stable. Whether the current
		// occurrence was emailed; Last Sent alone can't tell, since a recurring reminder
		// keeps it after moving on to its next date.
		"Email Sent",
		// The day of the month the reminder aims for, which its date alone does not show
		// while a shorter month has cut it short.
		"Anchor Day",
	}
	if err := writer.Write(reminderHeaders); err != nil {
		log.Error().Err(err).Msg("Failed to write reminder headers")
		return nil, apperrors.ErrInternal("Failed to generate export")
	}

	for _, reminder := range reminders {
		contactID := ""
		contactName := ""
		if reminder.ContactID != nil {
			contactID = fmt.Sprintf("%d", *reminder.ContactID)
			contactName = fmt.Sprintf("%s %s", reminder.Contact.Firstname, reminder.Contact.Lastname)
		}

		byMail := "false"
		if reminder.ByMail != nil && *reminder.ByMail {
			byMail = "true"
		}

		reoccurFromCompletion := "true"
		if reminder.ReoccurFromCompletion != nil && !*reminder.ReoccurFromCompletion {
			reoccurFromCompletion = "false"
		}

		lastSent := ""
		if reminder.LastSent != nil {
			lastSent = reminder.LastSent.Format(time.RFC3339)
		}

		record := []string{
			fmt.Sprintf("%d", reminder.ID),
			contactID,
			contactName,
			reminder.Message,
			reminder.RemindAt.Format(time.RFC3339),
			reminder.Recurrence,
			byMail,
			reoccurFromCompletion,
			fmt.Sprintf("%t", reminder.Completed),
			lastSent,
			reminder.CreatedAt.Format(time.RFC3339),
			reminder.UpdatedAt.Format(time.RFC3339),
			strconv.FormatBool(reminder.EmailSent),
			strconv.Itoa(reminder.AnchorDay),
		}
		if err := writer.Write(record); err != nil {
			log.Error().Err(err).Msg("Failed to write reminder record")
			return nil, apperrors.ErrInternal("Failed to generate export")
		}
	}
	writer.Flush()

	// Check for any CSV writer errors
	if err := writer.Error(); err != nil {
		log.Error().Err(err).Msg("CSV writer error")
		return nil, apperrors.ErrInternal("Failed to generate export")
	}

	log.Info().
		Int("contacts", len(contacts)).
		Int("activities", len(activities)).
		Int("notes", len(notes)).
		Int("reminders", len(reminders)).
		Int("employment_history", len(jobs)).
		Int("gifts", exportedGifts).
		Msg("Data export completed successfully")
	filename := fmt.Sprintf("meerkat-export-%s.csv", middleware.RequestNow(r.c).Format("2006-01-02"))
	return fileDownload(r, "text/csv; charset=utf-8", "attachment; filename="+filename, buf.Bytes()), nil
}

// registerVCardExportOperations adds the vCard downloads, of every contact and of one.
func registerVCardExportOperations(a huma.API, tags []string) {
	vcardFile := map[string]*huma.Response{"200": {
		Description: "The vCard file, as an attachment",
		Content:     map[string]*huma.MediaType{"text/vcard": {Schema: &huma.Schema{Type: "string"}}},
	}}
	api.Register(a, huma.Operation{
		OperationID: "export-contacts-vcard", Method: http.MethodGet, Path: "/export/vcf",
		Summary: "Download every contact as one vCard file", Tags: tags,
		Description: "Archived contacts included, each with its profile picture. " +
			"The file can be imported again, here or in another address book.",
		Responses: vcardFile,
	}, exportContactsAsVCF)
	api.Register(a, huma.Operation{
		OperationID: "export-contact-vcard", Method: http.MethodGet, Path: "/contacts/{id}/vcf",
		Summary: "Download one contact as a vCard file", Tags: tags,
		Description: "The file is named after the contact.",
		Responses:   vcardFile,
	}, exportContactAsVCF)
}

func exportContactsAsVCF(ctx context.Context, _ *struct{}) (*huma.StreamResponse, error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	log := logger.FromContext(r.c)

	var contacts []models.Contact
	if err := r.db.Where("user_id = ?", r.userID).
		Order("firstname ASC, lastname ASC").
		Find(&contacts).Error; err != nil {
		log.Error().Err(err).Msg("Failed to fetch contacts for VCF export")
		return nil, apperrors.ErrInternal("Failed to fetch contacts")
	}

	photoDir := r.cfg().ProfilePhotoDir
	var buf bytes.Buffer
	for _, contact := range contacts {
		// A contact that cannot be encoded is left out: the others are still exported.
		if err := carddav.EncodeCard(&buf, carddav.ContactToVCard(&contact, photoDir)); err != nil {
			log.Error().Err(err).Uint("contact_id", contact.ID).Msg("Failed to encode contact as vCard")
		}
	}

	log.Info().Int("contacts", len(contacts)).Msg("VCF export completed successfully")
	filename := fmt.Sprintf("meerkat-contacts-%s.vcf", middleware.RequestNow(r.c).Format("2006-01-02"))
	return fileDownload(r, "text/vcard; charset=utf-8", "attachment; filename="+filename, buf.Bytes()), nil
}

func exportContactAsVCF(ctx context.Context, in *idInput) (*huma.StreamResponse, error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	contact, appErr := loadOwned[models.Contact](r.db, r.userID, in.ID, "Contact")
	if appErr != nil {
		return nil, appErr
	}

	log := logger.FromContext(r.c)
	var buf bytes.Buffer
	card := carddav.ContactToVCard(&contact, r.cfg().ProfilePhotoDir)
	if err := carddav.EncodeCard(&buf, card); err != nil {
		log.Error().Err(err).Uint("contact_id", contact.ID).Msg("Failed to encode contact as vCard")
		return nil, apperrors.ErrInternal("Failed to generate vCard")
	}
	log.Info().Uint("contact_id", contact.ID).Msg("Single contact VCF export completed successfully")
	return fileDownload(r, "text/vcard; charset=utf-8", contactVCardDisposition(contact.Firstname, contact.Lastname), buf.Bytes()), nil
}

// fileDownload answers with a file that browsers save under the name in disposition.
func fileDownload(r request, contentType, disposition string, file []byte) *huma.StreamResponse {
	return &huma.StreamResponse{Body: func(huma.Context) {
		r.c.Header("Content-Description", "File Transfer")
		r.c.Header("Content-Disposition", disposition)
		r.c.Header("Content-Length", strconv.Itoa(len(file)))
		r.c.Data(http.StatusOK, contentType, file)
	}}
}

var filenameUnsafeChars = regexp.MustCompile(`[^a-z0-9]+`)

// contactVCardDisposition names the download of one contact's vCard. filename is the
// ASCII slug every client reads. The name as written (accents, other scripts) goes
// percent-encoded in filename* (RFC 6266), which clients that know it prefer.
func contactVCardDisposition(firstname, lastname string) string {
	header := "attachment; filename=" + contactFilenameSlug(firstname, lastname) + ".vcf"

	// Control characters and the characters a file system refuses (Windows is the
	// strictest) have no place in a file name, and a direction override would let it
	// display as another name. Joiners stay: Persian and Indic names need them.
	name := strings.Map(func(r rune) rune {
		switch {
		case unicode.Is(unicode.Bidi_Control, r):
			return -1
		case unicode.IsControl(r), strings.ContainsRune(`/\<>:"|?*`, r):
			return ' '
		}
		return r
	}, strings.ToValidUTF8(firstname+" "+lastname, ""))
	// Spaces are collapsed before the cut, so they do not use up the 200 bytes that fit
	// every file system.
	name = strings.Join(strings.Fields(name), " ")
	for len(name) > 200 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	if name = strings.TrimSpace(name); name == "" {
		return header
	}

	var encoded strings.Builder
	for _, b := range []byte(name + ".vcf") {
		if b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || strings.IndexByte("-._~", b) >= 0 {
			encoded.WriteByte(b)
		} else {
			fmt.Fprintf(&encoded, "%%%02X", b)
		}
	}
	return header + "; filename*=UTF-8''" + encoded.String()
}

// contactFilenameSlug builds a lowercase, hyphenated filename stem from a
// contact's name, falling back to "contact" if nothing usable remains.
func contactFilenameSlug(firstname, lastname string) string {
	slug := filenameUnsafeChars.ReplaceAllString(strings.ToLower(strings.TrimSpace(firstname+"-"+lastname)), "-")
	slug = strings.Trim(slug, "-")
	if slug == "" {
		return "contact"
	}
	return slug
}

// joinTyped renders a multi-value contact field as "type: value; type: value"
// for one CSV cell.
func joinTyped[T any](items []T, typeAndValue func(T) (string, string)) string {
	parts := make([]string, 0, len(items))
	for _, item := range items {
		kind, value := typeAndValue(item)
		if value == "" {
			continue
		}
		if kind != "" {
			value = kind + ": " + value
		}
		parts = append(parts, value)
	}
	return strings.Join(parts, "; ")
}
