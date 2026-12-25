package controllers

import (
	"context"
	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/middleware"
	"meerkat/models"
	"meerkat/services"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// RegisterEmploymentHistoryOperations adds the employment history operations to a,
// the authenticated API.
func RegisterEmploymentHistoryOperations(a huma.API) {
	tags := []string{"employment history"}
	api.Register(a, huma.Operation{
		OperationID: "list-employment-history", Method: http.MethodGet, Path: "/contacts/{id}/employment-history",
		Summary: "List a contact's jobs, current and most recent first", Tags: tags,
	}, listEmploymentHistory)
	api.Register(a, huma.Operation{
		OperationID: "create-employment-history", Method: http.MethodPost, Path: "/contacts/{id}/employment-history", DefaultStatus: http.StatusCreated,
		Summary: "Add a job to a contact", Tags: tags,
		Description: "At least one of organization, department, job_title and role is required.",
	}, createEmploymentHistory)
	api.Register(a, huma.Operation{
		OperationID: "update-employment-history", Method: http.MethodPut, Path: "/contacts/{id}/employment-history/{eid}",
		Summary: "Replace a job's fields", Tags: tags,
	}, updateEmploymentHistory)
	api.Register(a, huma.Operation{
		OperationID: "delete-employment-history", Method: http.MethodDelete, Path: "/contacts/{id}/employment-history/{eid}",
		Summary: "Delete a job", Tags: tags,
	}, deleteEmploymentHistory)
	api.Register(a, huma.Operation{
		OperationID: "end-employment-history", Method: http.MethodPost, Path: "/contacts/{id}/employment-history/{eid}/end",
		Summary: "End a current job", Tags: tags,
	}, endEmploymentHistory)
}

// EmploymentHistoryBody is the request body that creates or replaces a job.
type EmploymentHistoryBody struct {
	api.AcceptUnknownFields
	models.EmploymentHistoryInput
}

func (b *EmploymentHistoryBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, &b.EmploymentHistoryInput)
}

// EmploymentHistoryList is a contact's jobs.
type EmploymentHistoryList struct {
	EmploymentHistory []EmploymentHistory `json:"employment_history" nullable:"false"`
}

// EmploymentHistorySaved is the response to creating or changing a job.
type EmploymentHistorySaved struct {
	EmploymentHistory EmploymentHistory `json:"employment_history"`
}

type employmentHistoryInput struct {
	ID   uint `path:"id" minimum:"1" doc:"The contact"`
	Body EmploymentHistoryBody
}

type employmentHistoryIDInput struct {
	ID  uint `path:"id" minimum:"1" doc:"The contact"`
	EID uint `path:"eid" minimum:"1" doc:"The job"`
}

type employmentHistoryIDBodyInput struct {
	ID   uint `path:"id" minimum:"1" doc:"The contact"`
	EID  uint `path:"eid" minimum:"1" doc:"The job"`
	Body EmploymentHistoryBody
}

type endEmploymentHistoryInput struct {
	ID   uint   `path:"id" minimum:"1" doc:"The contact"`
	EID  uint   `path:"eid" minimum:"1" doc:"The job"`
	Date string `query:"date" doc:"The job's last day, YYYY-MM-DD. Default: today in UTC"`
}

func listEmploymentHistory(ctx context.Context, in *idInput) (*out[EmploymentHistoryList], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	if _, appErr := loadOwned[models.Contact](r.db, r.userID, in.ID, "Contact"); appErr != nil {
		return nil, appErr
	}

	var entries []models.EmploymentHistory
	if err := r.db.Where("user_id = ? AND contact_id = ?", r.userID, in.ID).Find(&entries).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve employment history").WithError(err)
	}
	services.SortEmploymentHistory(entries)
	return respond(EmploymentHistoryList{EmploymentHistory: mapSlice(entries, toEmploymentHistory)}), nil
}

// validateEmploymentHistoryContent requires at least one of organization,
// department, job title or role: an entry with none of them carries no job.
func validateEmploymentHistoryContent(in *models.EmploymentHistoryInput) *apperrors.AppError {
	if strings.TrimSpace(in.Organization+in.Department+in.JobTitle+in.Role) == "" {
		return apperrors.ErrInvalidInput("organization", "At least one of organization, department, job title or role is required")
	}
	return nil
}

// maxUTCOffset is the furthest any timezone is ahead of UTC, so "today" for a
// user anywhere in the world never counts as a future date.
const maxUTCOffset = 14 * time.Hour

// validatePeriodDates rejects a dated period (employment entry, relationship) whose EndDate is in the future or
// before its StartDate. Either field may be empty (open-ended or undated), in
// which case there is nothing to compare.
func validatePeriodDates(startDate, endDate string, now time.Time) *apperrors.AppError {
	if endDate == "" {
		return nil
	}
	if end, ok := models.PartialDateStart(endDate); ok && end.After(now.UTC().Add(maxUTCOffset)) {
		return apperrors.ErrInvalidInput("end_date", "End date must not be in the future")
	}
	if startDate == "" {
		return nil
	}

	start, startOk := models.PartialDateStart(startDate)
	end, endOk := models.PartialDateEnd(endDate)
	if !startOk || !endOk {
		return nil
	}

	if end.Before(start) {
		if start.After(now.UTC()) {
			return apperrors.ErrInvalidInput("end_date", "Start date is in the future; something that has not started cannot have ended")
		}
		return apperrors.ErrInvalidInput("end_date", "End date must not be before start date")
	}

	return nil
}

// checkEmploymentHistory rejects an entry with no job in it or with dates that make no period.
func checkEmploymentHistory(r request, input *models.EmploymentHistoryInput) error {
	if err := validateEmploymentHistoryContent(input); err != nil {
		return err
	}
	if err := validatePeriodDates(input.StartDate, input.EndDate, middleware.RequestNow(r.c)); err != nil {
		return err
	}
	return nil
}

// saveEmploymentHistory runs write on the entry and brings the contact's
// organization, department, job title and role in line with its jobs, in one transaction.
func saveEmploymentHistory(r request, contactID uint, write func(tx *gorm.DB) error) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := write(tx); err != nil {
			return err
		}
		return services.RecomputeContactEmploymentScalars(tx, r.userID, contactID)
	})
}

func createEmploymentHistory(ctx context.Context, in *employmentHistoryInput) (*out[EmploymentHistorySaved], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	contact, appErr := loadOwned[models.Contact](r.db, r.userID, in.ID, "Contact")
	if appErr != nil {
		return nil, appErr
	}
	input := &in.Body.EmploymentHistoryInput
	if err := checkEmploymentHistory(r, input); err != nil {
		return nil, err
	}

	entry := models.EmploymentHistory{
		UserID:       r.userID,
		ContactID:    contact.ID,
		Organization: input.Organization,
		Department:   input.Department,
		JobTitle:     input.JobTitle,
		Role:         input.Role,
		StartDate:    input.StartDate,
		EndDate:      input.EndDate,
		Notes:        input.Notes,
	}
	err = saveEmploymentHistory(r, contact.ID, func(tx *gorm.DB) error { return tx.Create(&entry).Error })
	if err != nil {
		return nil, apperrors.ErrDatabase("Failed to save employment history entry").WithError(err)
	}

	go services.TriggerWebhooks(r.db, r.cfg(), r.userID, "employment_history.created", entry, r.clock())
	return respond(EmploymentHistorySaved{EmploymentHistory: toEmploymentHistory(entry)}), nil
}

func loadOwnedEntry(r request, contactID, entryID uint) (models.EmploymentHistory, *apperrors.AppError) {
	return loadOwned[models.EmploymentHistory](r.db.Where("contact_id = ?", contactID), r.userID, entryID, "Employment history entry")
}

func updateEmploymentHistory(ctx context.Context, in *employmentHistoryIDBodyInput) (*out[EmploymentHistorySaved], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	entry, appErr := loadOwnedEntry(r, in.ID, in.EID)
	if appErr != nil {
		return nil, appErr
	}
	input := &in.Body.EmploymentHistoryInput
	if err := checkEmploymentHistory(r, input); err != nil {
		return nil, err
	}

	entry.Organization = input.Organization
	entry.Department = input.Department
	entry.JobTitle = input.JobTitle
	entry.Role = input.Role
	entry.StartDate = input.StartDate
	entry.EndDate = input.EndDate
	entry.Notes = input.Notes
	err = saveEmploymentHistory(r, entry.ContactID, func(tx *gorm.DB) error { return updateLoaded(tx, &entry) })
	if err != nil {
		return nil, saveError(err, "Employment history entry", "Failed to update employment history entry")
	}

	go services.TriggerWebhooks(r.db, r.cfg(), r.userID, "employment_history.updated", entry, r.clock())
	return respond(EmploymentHistorySaved{EmploymentHistory: toEmploymentHistory(entry)}), nil
}

func deleteEmploymentHistory(ctx context.Context, in *employmentHistoryIDInput) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	entry, appErr := loadOwnedEntry(r, in.ID, in.EID)
	if appErr != nil {
		return nil, appErr
	}
	err = saveEmploymentHistory(r, entry.ContactID, func(tx *gorm.DB) error { return tx.Delete(&entry).Error })
	if err != nil {
		return nil, apperrors.ErrDatabase("Failed to delete employment history entry").WithError(err)
	}

	go services.TriggerWebhooks(r.db, r.cfg(), r.userID, "employment_history.deleted", gin.H{"id": entry.ID}, r.clock())
	return respond(MessageBody{Message: "Employment history entry deleted"}), nil
}

// endEmploymentHistory closes a still-open entry on the given day: the client's
// local today, or the UTC date when it names none.
func endEmploymentHistory(ctx context.Context, in *endEmploymentHistoryInput) (*out[EmploymentHistorySaved], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	entry, appErr := loadOwnedEntry(r, in.ID, in.EID)
	if appErr != nil {
		return nil, appErr
	}
	if entry.EndDate != "" {
		return nil, apperrors.ErrInvalidInput("end_date", "Entry is already closed")
	}

	now := middleware.RequestNow(r.c)
	entry.EndDate = in.Date
	if entry.EndDate == "" {
		entry.EndDate = now.UTC().Format("2006-01-02")
	} else if _, err := time.Parse("2006-01-02", entry.EndDate); err != nil {
		return nil, apperrors.ErrInvalidInput("date", "Date must be YYYY-MM-DD")
	}
	if err := validatePeriodDates(entry.StartDate, entry.EndDate, now); err != nil {
		return nil, err
	}
	err = saveEmploymentHistory(r, entry.ContactID, func(tx *gorm.DB) error { return updateLoaded(tx, &entry) })
	if err != nil {
		return nil, saveError(err, "Employment history entry", "Failed to update employment history entry")
	}

	go services.TriggerWebhooks(r.db, r.cfg(), r.userID, "employment_history.updated", entry, r.clock())
	return respond(EmploymentHistorySaved{EmploymentHistory: toEmploymentHistory(entry)}), nil
}
