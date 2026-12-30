package models

import (
	"fmt"
	"strings"
	"time"
)

// ImportableContactFields defines the valid target fields for import
var ImportableContactFields = []string{
	// Scalars
	"firstname", "lastname", "middle_name", "prefix", "suffix", "nickname", "gender", "pronouns",
	"birthday", "organization", "department", "job_title", "role",
	"how_we_met", "food_preference", "work_information", "contact_information", "note", "circles",
	// Multi-value values
	"email", "phone", "url", "impp",
	"address_street", "address_city", "address_region", "address_postal", "address_country",
	// Multi-value labels/types
	"email_label", "phone_label", "url_label", "impp_label", "address_label",
}

// ColumnMapping represents how a CSV column maps to a contact field
type ColumnMapping struct {
	CSVColumn    string `json:"csv_column" validate:"required"`
	ContactField string `json:"contact_field" required:"false" doc:"Empty ignores the column"`
	Group        int    `json:"group" required:"false" doc:"Index (from 0) of the multi-value entry, which ties a value to its label or parts"`
}

// ImportUploadResponse is returned after CSV upload
type ImportUploadResponse struct {
	SessionID         string          `json:"session_id"`
	Headers           []string        `json:"headers" nullable:"false"`
	SuggestedMappings []ColumnMapping `json:"suggested_mappings" nullable:"false"`
	RowCount          int             `json:"row_count"`
	SampleData        [][]string      `json:"sample_data" nullable:"false" doc:"The first few rows"`
}

// ImportPreviewRequest is sent to request a preview with mappings
type ImportPreviewRequest struct {
	SessionID string          `json:"session_id" validate:"required"`
	Mappings  []ColumnMapping `json:"mappings" nullable:"false" validate:"required,dive"`
}

// DuplicateMatch describes a potential duplicate contact
type DuplicateMatch struct {
	_                 struct{} `json:"-" nullable:"true"` // null in a row that repeats no contact
	ExistingContactID uint     `json:"existing_contact_id"`
	ExistingFirstname string   `json:"existing_firstname"`
	ExistingLastname  string   `json:"existing_lastname"`
	ExistingEmail     string   `json:"existing_email"`
	ExistingPhone     string   `json:"existing_phone"`
	MatchReason       string   `json:"match_reason" enum:"email,name,phone,vcard_uid"`
	ExistingDeleted   bool     `json:"existing_deleted"` // true if the matched contact is soft-deleted
}

// ImportRowPreview represents one row in the import preview
type ImportRowPreview struct {
	RowIndex         int                    `json:"row_index"`
	ParsedContact    map[string]interface{} `json:"parsed_contact" nullable:"false" doc:"The contact's fields as read from the row"`
	ValidationErrors []string               `json:"validation_errors" nullable:"false"`
	DuplicateMatch   *DuplicateMatch        `json:"duplicate_match" doc:"The existing contact the row probably repeats, or null"`
	SuggestedAction  string                 `json:"suggested_action" enum:"add,skip,update"`
}

// ImportPreviewResponse contains the full preview data
type ImportPreviewResponse struct {
	SessionID      string             `json:"session_id"`
	Rows           []ImportRowPreview `json:"rows" nullable:"false"`
	TotalRows      int                `json:"total_rows"`
	ValidRows      int                `json:"valid_rows"`
	DuplicateCount int                `json:"duplicate_count"`
	ErrorCount     int                `json:"error_count"`
}

// RowImportAction specifies what to do with each row
type RowImportAction struct {
	RowIndex int    `json:"row_index" minimum:"0" validate:"min=0" doc:"The row, as the preview numbers it (from 0)"`
	Action   string `json:"action" enum:"skip,add,update" validate:"required,oneof=skip add update"`
}

// ImportConfirmRequest is sent to execute the import
type ImportConfirmRequest struct {
	SessionID string            `json:"session_id" validate:"required"`
	Actions   []RowImportAction `json:"actions" nullable:"false" validate:"required,dive"`
	// Circles every added or updated contact joins, on top of any it brings from the file
	Circles []string `json:"circles,omitempty" maxItems:"50" validate:"omitempty,max=50,dive,min=1,max=100"`
}

// ImportResult summarizes what happened during import
type ImportResult struct {
	TotalProcessed int      `json:"total_processed"`
	Created        int      `json:"created"`
	Updated        int      `json:"updated"`
	Skipped        int      `json:"skipped"`
	Errors         []string `json:"errors" nullable:"false"`
	// SkippedRows lists every row counted in Skipped, so the result can say which.
	SkippedRows []SkippedRow `json:"skipped_rows,omitempty" nullable:"false"`
}

// The reasons a row was not imported.
const (
	SkipReasonSkipped = "skipped" // chosen in the preview
	SkipReasonInvalid = "invalid" // failed validation
	SkipReasonFailed  = "failed"  // could not be saved
)

// SkippedRow names a row that was not imported and why.
type SkippedRow struct {
	Row    int    `json:"row"` // 1-based, as the preview shows it
	Name   string `json:"name"`
	Reason string `json:"reason" enum:"skipped,invalid,failed"`
	Detail string `json:"detail,omitempty"`
	// Error is this row's entry in ImportResult.Errors, when it has one, so a client
	// can tell the errors of skipped rows from the others without parsing them.
	Error string `json:"error,omitempty"`
}

// SkipRow counts a row the import did not apply. A row that failed validation is
// invalid whatever action was chosen for it.
func (r *ImportResult) SkipRow(preview *ImportRowPreview) {
	if len(preview.ValidationErrors) > 0 {
		r.skip(preview, SkipReasonInvalid, strings.Join(preview.ValidationErrors, "; "), "")
		return
	}
	r.skip(preview, SkipReasonSkipped, "", "")
}

// RejectInvalidRow counts a row that failed validation but was asked to be imported,
// as an error and a skipped row.
func (r *ImportResult) RejectInvalidRow(preview *ImportRowPreview) {
	detail := strings.Join(preview.ValidationErrors, "; ")
	r.skip(preview, SkipReasonInvalid, detail, fmt.Sprintf("Row %d: Failed validation: %s", preview.RowIndex+1, detail))
}

// FailRow counts a row that could not be applied, as an error and a skipped row.
func (r *ImportResult) FailRow(preview *ImportRowPreview, detail string) {
	r.skip(preview, SkipReasonFailed, detail, fmt.Sprintf("Row %d: %s", preview.RowIndex+1, detail))
}

func (r *ImportResult) skip(preview *ImportRowPreview, reason, detail, errorEntry string) {
	if errorEntry != "" {
		r.Errors = append(r.Errors, errorEntry)
	}
	name := func(key string) string {
		v, _ := preview.ParsedContact[key].(string)
		return v
	}
	r.Skipped++
	r.SkippedRows = append(r.SkippedRows, SkippedRow{
		Row:    preview.RowIndex + 1,
		Name:   strings.TrimSpace(name("firstname") + " " + name("lastname")),
		Reason: reason,
		Detail: detail,
		Error:  errorEntry,
	})
}

// ImportSession stores temporary import data server-side (not persisted to DB)
type ImportSession struct {
	ID        string
	UserID    uint
	Headers   []string
	Rows      [][]string
	CreatedAt time.Time
	ExpiresAt time.Time
	// Cached preview data (set after PreviewImport is called)
	Mappings      []ColumnMapping
	PreviewRows   []ImportRowPreview
	PreviewCached bool
}

// DataImportCount reports, for one kind of record in a re-imported data export, how
// many were created, how many were already there (and left unchanged), and how many
// could not be imported.
type DataImportCount struct {
	Created  int `json:"created"`
	Existing int `json:"existing" doc:"Already in the account; left unchanged"`
	Skipped  int `json:"skipped" doc:"Could not be imported; the warnings say why"`
}

// ContactExportHeaders are the fixed columns of the CONTACTS section of the data export
// (GET /export), in order. The export appends one column per custom field after them,
// and the importer reads every column not listed here as a custom field, so both sides
// must use this list.
var ContactExportHeaders = []string{
	"ID", "Firstname", "Lastname", "Nickname", "Gender", "Pronouns", "Email", "Phone",
	"Birthday", "Address", "How We Met", "Food Preference", "Work Information",
	"Contact Information", "Note", "Circles",
	"Prefix", "Middle Name", "Suffix", "Organization", "Department", "Job Title", "Role",
	"Deceased", "Deceased Date", "Archived",
	"Emails", "Phones", "Typed Phones", "Addresses", "URLs", "Messaging", "Social Profiles",
	"Created At", "Updated At",
}
