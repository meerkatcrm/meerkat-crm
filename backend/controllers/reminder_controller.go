package controllers

import (
	"context"
	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/logger"
	"meerkat/middleware"
	"meerkat/models"
	"meerkat/services"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"gorm.io/gorm"
)

// RegisterReminderOperations adds the reminder operations to a, the authenticated API.
func RegisterReminderOperations(a huma.API) {
	tags := []string{"reminders"}
	api.Register(a, huma.Operation{
		OperationID: "list-reminders", Method: http.MethodGet, Path: "/reminders",
		Summary: "List every reminder, the earliest first", Tags: tags,
	}, listReminders)
	api.Register(a, huma.Operation{
		OperationID: "list-upcoming-reminders", Method: http.MethodGet, Path: "/reminders/upcoming",
		Summary: "List the reminders that are due soon", Tags: tags,
		Description: "The open reminders that are overdue or due within seven days. " +
			"When those are five or fewer, the five earliest open reminders instead.",
	}, listUpcomingReminders)
	api.Register(a, huma.Operation{
		OperationID: "list-contact-reminders", Method: http.MethodGet, Path: "/contacts/{id}/reminders",
		Summary: "List the reminders about a contact", Tags: tags,
	}, listContactReminders)
	api.Register(a, huma.Operation{
		OperationID: "create-contact-reminder", Method: http.MethodPost, Path: "/contacts/{id}/reminders",
		Summary: "Add a reminder about a contact", Tags: tags,
	}, createContactReminder)
	api.Register(a, huma.Operation{
		OperationID: "get-reminder", Method: http.MethodGet, Path: "/reminders/{id}",
		Summary: "Get a reminder", Tags: tags,
	}, getReminder)
	api.Register(a, huma.Operation{
		OperationID: "update-reminder", Method: http.MethodPut, Path: "/reminders/{id}",
		Summary: "Change a reminder", Tags: tags,
		Description: "A new date starts a new occurrence, which is emailed again.",
	}, updateReminder)
	api.Register(a, huma.Operation{
		OperationID: "complete-reminder", Method: http.MethodPost, Path: "/reminders/{id}/complete",
		Summary: "Mark a reminder as done, or skip it", Tags: tags,
		Description: "A reminder that happens once is deleted, and the response has no `reminder`. " +
			"A recurring one moves to its next date that is not already due. " +
			"Done is recorded on the contact's timeline; skipped is not.",
	}, completeReminder)
	api.Register(a, huma.Operation{
		OperationID: "delete-reminder", Method: http.MethodDelete, Path: "/reminders/{id}",
		Summary: "Delete a reminder", Tags: tags,
	}, deleteReminder)
	api.Register(a, huma.Operation{
		OperationID: "list-contact-reminder-completions", Method: http.MethodGet, Path: "/contacts/{id}/reminder-completions",
		Summary: "List the reminders done for a contact, the latest first", Tags: tags,
	}, listContactReminderCompletions)
	api.Register(a, huma.Operation{
		OperationID: "delete-reminder-completion", Method: http.MethodDelete, Path: "/reminder-completions/{id}",
		Summary: "Remove a done reminder from the timeline", Tags: tags,
	}, deleteReminderCompletion)
}

// ReminderBody is the request body that creates or changes a reminder.
type ReminderBody struct {
	api.AcceptUnknownFields
	Message               string    `json:"message" validate:"required,min=1,max=500" maxLength:"500"`
	ByMail                *bool     `json:"by_mail,omitempty" nullable:"true" doc:"Also send the reminder by email. Left out, a new reminder is not emailed and an existing one keeps its setting."`
	RemindAt              time.Time `json:"remind_at" validate:"required" doc:"The day the reminder is due. The time of day is dropped."`
	Recurrence            string    `json:"recurrence" enum:"once,weekly,monthly,quarterly,six-months,yearly" validate:"required,oneof=once weekly monthly quarterly six-months yearly"`
	ReoccurFromCompletion *bool     `json:"reoccur_from_completion,omitempty" nullable:"true" doc:"Count the next occurrence from the day the reminder is done, not from its due date. Left out, true for a new reminder and unchanged for an existing one."`
	ContactID             *uint     `json:"contact_id,omitempty" nullable:"true" minimum:"1" validate:"omitempty,gt=0" doc:"Ignored under /contacts/{id}/reminders. On update, the contact the reminder moves to; left out, it stays."`
}

func (b *ReminderBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, b)
}

// Reminder is a reminder about a contact, as the API returns it.
type Reminder struct {
	ID                    uint       `json:"ID"`
	CreatedAt             time.Time  `json:"CreatedAt"`
	UpdatedAt             time.Time  `json:"UpdatedAt"`
	Message               string     `json:"message"`
	ByMail                bool       `json:"by_mail"`
	RemindAt              time.Time  `json:"remind_at"`
	Recurrence            string     `json:"recurrence" enum:"once,weekly,monthly,quarterly,six-months,yearly"`
	ReoccurFromCompletion bool       `json:"reoccur_from_completion"`
	Completed             bool       `json:"completed"`
	EmailSent             bool       `json:"email_sent" doc:"Whether this occurrence was already emailed"`
	LastSent              *time.Time `json:"last_sent" nullable:"true" doc:"When the reminder was last emailed or done"`
	ContactID             uint       `json:"contact_id"`
}

// toReminder fills what a row leaves to the column defaults: a reminder is not emailed,
// and reoccurs from its completion, unless it says otherwise.
func toReminder(m models.Reminder) Reminder {
	reminder := Reminder{
		ID: m.ID, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
		Message: m.Message, RemindAt: m.RemindAt, Recurrence: m.Recurrence,
		ByMail: m.ByMail != nil && *m.ByMail, ReoccurFromCompletion: m.ReoccurFromCompletion == nil || *m.ReoccurFromCompletion,
		Completed: m.Completed, EmailSent: m.EmailSent, LastSent: m.LastSent,
	}
	if m.ContactID != nil {
		reminder.ContactID = *m.ContactID
	}
	return reminder
}

// ReminderSaved is the response to creating or changing a reminder.
type ReminderSaved struct {
	Message  string   `json:"message"`
	Reminder Reminder `json:"reminder"`
}

// ReminderCompleted is the response to marking a reminder as done or skipping it.
type ReminderCompleted struct {
	Message  string    `json:"message"`
	Reminder *Reminder `json:"reminder,omitempty" doc:"The reminder at its next date. Left out when it happened once and is now deleted."`
}

// ReminderList is a list of reminders.
type ReminderList struct {
	Reminders []Reminder `json:"reminders" nullable:"false"`
}

// ReminderCompletion is a done reminder, as the contact's timeline shows it.
type ReminderCompletion struct {
	ID          uint      `json:"ID"`
	CreatedAt   time.Time `json:"CreatedAt"`
	UpdatedAt   time.Time `json:"UpdatedAt"`
	ReminderID  *uint     `json:"reminder_id,omitempty" doc:"The reminder that was done. Left out once that reminder is gone."`
	ContactID   uint      `json:"contact_id"`
	Message     string    `json:"message"`
	CompletedAt time.Time `json:"completed_at"`
}

func toReminderCompletion(m models.ReminderCompletion) ReminderCompletion {
	return ReminderCompletion{
		ID: m.ID, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
		ReminderID: m.ReminderID, ContactID: m.ContactID, Message: m.Message, CompletedAt: m.CompletedAt,
	}
}

// ReminderCompletionList is the list of a contact's done reminders.
type ReminderCompletionList struct {
	Completions []ReminderCompletion `json:"completions" nullable:"false"`
}

type idReminderBodyInput struct {
	ID   uint `path:"id" minimum:"1"`
	Body ReminderBody
}

type completeReminderInput struct {
	ID   uint `path:"id" minimum:"1"`
	Skip bool `query:"skip" doc:"Skip this occurrence: nothing is recorded on the contact's timeline"`
}

// dayOf drops the time of day, so that reminders are found when compared to a date.
func dayOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func reminderList(rows []models.Reminder) *out[ReminderList] {
	return respond(ReminderList{Reminders: mapSlice(rows, toReminder)})
}

func createContactReminder(ctx context.Context, in *idReminderBodyInput) (*out[ReminderSaved], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	contact, appErr := loadOwned[models.Contact](r.db, r.userID, in.ID, "Contact")
	if appErr != nil {
		return nil, appErr
	}

	// Completed, email_sent and last_sent are the server's: a new reminder starts open.
	reminder := models.Reminder{
		UserID: r.userID, ContactID: &contact.ID,
		Message: in.Body.Message, ByMail: in.Body.ByMail, RemindAt: dayOf(in.Body.RemindAt),
		Recurrence: in.Body.Recurrence, ReoccurFromCompletion: in.Body.ReoccurFromCompletion,
	}
	anchorLeapBirthday(&reminder, contact.Birthday)
	if err := r.db.Create(&reminder).Error; err != nil {
		logger.FromContext(r.c).Error().Err(err).Msg("Error saving reminder to database")
		return nil, apperrors.ErrDatabase("Failed to save reminder").WithError(err)
	}
	return respond(ReminderSaved{Message: "Reminder created successfully", Reminder: toReminder(reminder)}), nil
}

// anchorLeapBirthday lets a yearly reminder on Feb 28 of a year without a Feb 29, for a
// contact born on Feb 29, aim for the 29th: it is their birthday reminder, set in a
// year that has no such day, and belongs on the 29th when a year has one. It has to
// be pinned to the calendar, as the app's birthday reminders are. Nothing else tells
// one apart: another reminder pinned to that very day for such a contact goes along.
func anchorLeapBirthday(reminder *models.Reminder, birthday string) {
	at := reminder.RemindAt.UTC()
	pinned := reminder.ReoccurFromCompletion != nil && !*reminder.ReoccurFromCompletion
	if pinned && reminder.Recurrence == "yearly" && at.Month() == time.February && at.Day() == 28 &&
		at.AddDate(0, 0, 1).Day() == 1 && strings.HasSuffix(birthday, "-02-29") {
		reminder.AnchorDay = 29
	}
}

func getReminder(ctx context.Context, in *idInput) (*out[Reminder], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	reminder, appErr := loadOwned[models.Reminder](r.db, r.userID, in.ID, "Reminder")
	if appErr != nil {
		return nil, appErr
	}
	return respond(toReminder(reminder)), nil
}

func updateReminder(ctx context.Context, in *idReminderBodyInput) (*out[ReminderSaved], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	reminder, appErr := loadOwned[models.Reminder](r.db, r.userID, in.ID, "Reminder")
	if appErr != nil {
		return nil, appErr
	}

	remindAt := dayOf(in.Body.RemindAt)
	// A new date is a new occurrence, which has not been emailed yet. Compared as
	// dates, because a stored row can have a time of day that remindAt has just lost.
	dateChanged := remindAt.UTC().Format(time.DateOnly) != reminder.RemindAt.UTC().Format(time.DateOnly)
	// The anchor day belongs to a date and a rhythm: with another one of either, the
	// date the reminder is on now is where it starts from.
	newSchedule := dateChanged || in.Body.Recurrence != reminder.Recurrence

	reminder.Message = in.Body.Message
	reminder.RemindAt = remindAt
	reminder.Recurrence = in.Body.Recurrence
	// What the request leaves out keeps its value.
	if in.Body.ByMail != nil {
		reminder.ByMail = in.Body.ByMail
	}
	if in.Body.ReoccurFromCompletion != nil {
		reminder.ReoccurFromCompletion = in.Body.ReoccurFromCompletion
	}
	if in.Body.ContactID != nil {
		if _, appErr := loadOwned[models.Contact](r.db, r.userID, *in.Body.ContactID, "Contact"); appErr != nil {
			return nil, appErr
		}
		reminder.ContactID = in.Body.ContactID
	}
	// A date the user picked is the day they want, also Feb 28 after an anchor of 31.
	if newSchedule {
		reminder.AnchorDay = remindAt.UTC().Day()
		var contact models.Contact
		if reminder.ContactID != nil {
			// Without the birthday the reminder aims for the day it is on, which is right for all but a leap-day birthday.
			if err := r.db.Select("birthday").Where("user_id = ?", r.userID).First(&contact, *reminder.ContactID).Error; err != nil {
				logger.FromContext(r.c).Warn().Err(err).Uint("reminder_id", reminder.ID).Msg("Could not read the contact's birthday for the reminder's anchor day")
			}
			anchorLeapBirthday(&reminder, contact.Birthday)
		}
	}

	// Updates skips zero values, so the reset of email_sent needs a write of its own.
	saveErr := r.db.Transaction(func(tx *gorm.DB) error {
		// A reminder deleted since it was loaded is not there to update.
		result := tx.Updates(&reminder)
		if result.Error == nil && result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		if err := result.Error; err != nil {
			return err
		}
		if dateChanged {
			return tx.Model(&reminder).Update("email_sent", false).Error
		}
		return nil
	})
	if saveErr != nil {
		return nil, saveError(saveErr, "Reminder", "Failed to update reminder")
	}
	return respond(ReminderSaved{Message: "Reminder updated successfully", Reminder: toReminder(reminder)}), nil
}

func deleteReminder(ctx context.Context, in *idInput) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	reminder, appErr := loadOwned[models.Reminder](r.db, r.userID, in.ID, "Reminder")
	if appErr != nil {
		return nil, appErr
	}
	if err := r.db.Delete(&reminder).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to delete reminder").WithError(err)
	}
	return respond(MessageBody{Message: "Reminder deleted"}), nil
}

func listContactReminders(ctx context.Context, in *idInput) (*out[ReminderList], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	contact, appErr := loadOwned[models.Contact](r.db.Preload("Reminders", "reminders.user_id = ?", r.userID), r.userID, in.ID, "Contact")
	if appErr != nil {
		return nil, appErr
	}
	return reminderList(contact.Reminders), nil
}

func listReminders(ctx context.Context, _ *struct{}) (*out[ReminderList], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	var reminders []models.Reminder
	if err := r.db.Where("user_id = ?", r.userID).Order("remind_at ASC").Find(&reminders).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve reminders").WithError(err)
	}
	return reminderList(reminders), nil
}

func listUpcomingReminders(ctx context.Context, _ *struct{}) (*out[ReminderList], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	sevenDaysFromNow := middleware.RequestNow(r.c).AddDate(0, 0, 7)

	// Reminders due (or overdue) within the next 7 days
	var dueSoon []models.Reminder
	if err := r.db.Where("user_id = ? AND remind_at <= ? AND completed = ?", r.userID, sevenDaysFromNow, false).
		Order("remind_at ASC").
		Find(&dueSoon).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve reminders").WithError(err)
	}
	if len(dueSoon) > 5 {
		return reminderList(dueSoon), nil
	}

	// Otherwise the next five overall, so that the list is not nearly empty.
	var nextFive []models.Reminder
	if err := r.db.Where("user_id = ? AND completed = ?", r.userID, false).
		Order("remind_at ASC").
		Limit(5).
		Find(&nextFive).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve reminders").WithError(err)
	}
	return reminderList(nextFive), nil
}

func completeReminder(ctx context.Context, in *completeReminderInput) (*out[ReminderCompleted], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	log := logger.FromContext(r.c)
	reminder, appErr := loadOwned[models.Reminder](r.db, r.userID, in.ID, "Reminder")
	if appErr != nil {
		return nil, appErr
	}
	now := middleware.RequestNow(r.c)

	action := "skipped"
	if !in.Skip {
		action = "completed"
	}
	// The timeline entry is a record of its own: failing to write it does not
	// keep the reminder from being done.
	recordCompletion := func() {
		if in.Skip {
			return
		}
		completion := models.ReminderCompletion{
			UserID: r.userID, ReminderID: &reminder.ID, ContactID: *reminder.ContactID,
			Message: reminder.Message, CompletedAt: now,
		}
		if err := r.db.Create(&completion).Error; err != nil {
			log.Error().Err(err).Msg("Failed to create reminder completion record")
		}
	}

	if reminder.Recurrence == "once" {
		result := r.db.Delete(&reminder)
		if result.Error != nil {
			return nil, apperrors.ErrDatabase("Failed to delete 'once' reminder").WithError(result.Error)
		}
		// Gone already: deleted, or completed by another request, since it was loaded.
		if result.RowsAffected == 0 {
			return nil, apperrors.ErrNotFound("Reminder")
		}
		recordCompletion()
		log.Info().Uint("reminder_id", reminder.ID).Str("action", action).Msg("Deleted 'once' reminder")
		return respond(ReminderCompleted{Message: "Reminder " + action + " and deleted"}), nil
	}

	// A recurring reminder always comes back, open, on a date that is not already due.
	cfg := r.cfg()
	reminder.LastSent = &now
	services.AdvanceReminder(&reminder, now, cfg.GetReminderLocation())
	reminder.Completed = false
	reminder.EmailSent = false
	if err := updateLoaded(r.db, &reminder); err != nil {
		return nil, saveError(err, "Reminder", "Failed to update reminder")
	}
	// After the write: a reminder deleted since it was loaded was not completed.
	recordCompletion()
	log.Info().
		Time("next_remind_at", reminder.RemindAt).
		Uint("reminder_id", reminder.ID).
		Str("action", action).
		Msg("Reminder processed, next occurrence scheduled")

	next := toReminder(reminder)
	return respond(ReminderCompleted{Message: "Reminder " + action + " successfully", Reminder: &next}), nil
}

func listContactReminderCompletions(ctx context.Context, in *idInput) (*out[ReminderCompletionList], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	if _, appErr := loadOwned[models.Contact](r.db, r.userID, in.ID, "Contact"); appErr != nil {
		return nil, appErr
	}
	var completions []models.ReminderCompletion
	if err := r.db.Where("user_id = ? AND contact_id = ?", r.userID, in.ID).
		Order("completed_at DESC").
		Find(&completions).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve reminder completions").WithError(err)
	}
	return respond(ReminderCompletionList{Completions: mapSlice(completions, toReminderCompletion)}), nil
}

func deleteReminderCompletion(ctx context.Context, in *idInput) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	completion, appErr := loadOwned[models.ReminderCompletion](r.db, r.userID, in.ID, "Reminder completion")
	if appErr != nil {
		return nil, appErr
	}
	if err := r.db.Delete(&completion).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to delete reminder completion").WithError(err)
	}
	return respond(MessageBody{Message: "Reminder completion deleted"}), nil
}
