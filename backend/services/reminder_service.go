package services

import (
	"errors"
	"fmt"
	"meerkat/clock"
	"meerkat/config"
	"meerkat/i18n"
	"meerkat/logger"
	"meerkat/metrics"
	"meerkat/models"
	"os"
	"sort"
	"strconv"
	"time"

	"gorm.io/gorm"
)

var sendReminderEmailFn = sendReminderEmail

// Default minimum interval between reminder job runs (prevents duplicates during restarts)
const DefaultReminderMinInterval = 1 * time.Hour

// ReminderMinInterval can be overridden for testing
var ReminderMinInterval = DefaultReminderMinInterval

// errJobSkipped rolls back acquireJobLock's transaction when the job should not run.
var errJobSkipped = errors.New("job skipped")

// getInstanceID returns a unique identifier for this server instance
func getInstanceID() string {
	hostname, err := os.Hostname()
	if err != nil {
		hostname = "unknown"
	}
	return fmt.Sprintf("%s-%d", hostname, os.Getpid())
}

// acquireJobLock attempts to acquire a lock for the given job. Callers pass the wall clock
// (clock.Real), never FAKE_NOW: the lock decides when a job runs, and a last_run_at stamped
// by a fake clock would block the job once the clock changes.
// Returns true if the lock was acquired, false if the job was run recently
// or is currently locked by another instance. A database failure is returned as
// an error, because the job did not run and the caller should say so.
func acquireJobLock(db *gorm.DB, jobName string, minInterval time.Duration, now time.Time) (bool, error) {
	instanceID := getInstanceID()
	lockTimeout := 5 * time.Minute // Consider locks stale after 5 minutes

	err := db.Transaction(func(tx *gorm.DB) error {
		var job models.JobExecution

		// Try to find existing job execution record
		err := tx.Where("job_name = ?", jobName).First(&job).Error
		if err != nil && err != gorm.ErrRecordNotFound {
			return err
		}

		if err == gorm.ErrRecordNotFound {
			// First time running this job - create the record and acquire lock
			job = models.JobExecution{
				JobName:   jobName,
				LastRunAt: now,
				LockedAt:  &now,
				LockedBy:  instanceID,
			}
			if err := tx.Create(&job).Error; err != nil {
				return err
			}
			logger.Info().Str("job", jobName).Str("instance", instanceID).Msg("Acquired job lock (first run)")
			return nil
		}

		// Job exists - check if we should run
		timeSinceLastRun := now.Sub(job.LastRunAt)
		if timeSinceLastRun < minInterval {
			logger.Info().
				Str("job", jobName).
				Dur("since_last_run", timeSinceLastRun).
				Dur("min_interval", minInterval).
				Msg("Skipping job - ran too recently")
			return errJobSkipped
		}

		// Check if another instance has the lock
		if job.LockedAt != nil {
			lockAge := now.Sub(*job.LockedAt)
			if lockAge < lockTimeout && job.LockedBy != instanceID {
				logger.Info().
					Str("job", jobName).
					Str("locked_by", job.LockedBy).
					Dur("lock_age", lockAge).
					Msg("Skipping job - locked by another instance")
				return errJobSkipped
			}
			// Lock is stale, we can take over
			if lockAge >= lockTimeout {
				logger.Warn().
					Str("job", jobName).
					Str("previous_instance", job.LockedBy).
					Dur("lock_age", lockAge).
					Msg("Taking over stale lock")
			}
		}

		// Acquire the lock
		job.LockedAt = &now
		job.LockedBy = instanceID
		if err := tx.Save(&job).Error; err != nil {
			return err
		}

		logger.Info().Str("job", jobName).Str("instance", instanceID).Msg("Acquired job lock")
		return nil
	})
	if errors.Is(err, errJobSkipped) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// releaseJobLock releases the lock and updates the last run time
func releaseJobLock(db *gorm.DB, jobName string, success bool, now time.Time) error {
	instanceID := getInstanceID()

	return db.Transaction(func(tx *gorm.DB) error {
		var job models.JobExecution
		if err := tx.Where("job_name = ?", jobName).First(&job).Error; err != nil {
			return err
		}

		// Only update if we still hold the lock
		if job.LockedBy != instanceID {
			logger.Warn().
				Str("job", jobName).
				Str("expected", instanceID).
				Str("actual", job.LockedBy).
				Msg("Lock was taken by another instance")
			return nil
		}

		if success {
			job.LastRunAt = now
			job.LastSuccessAt = &now
		}
		job.LockedAt = nil
		job.LockedBy = ""

		return tx.Save(&job).Error
	})
}

// reminderJobRanToday reports whether the daily job last succeeded on today's
// date in the reminder timezone. Unknown (no record, or a read error) counts as
// not run, so events are sent rather than lost.
func reminderJobRanToday(db *gorm.DB, cfg config.Config, now time.Time) bool {
	var job models.JobExecution
	if err := db.Where("job_name = ?", models.JobNameDailyReminders).First(&job).Error; err != nil {
		return false
	}
	loc := cfg.GetReminderLocation()
	return job.LastRunAt.In(loc).Format(time.DateOnly) == now.In(loc).Format(time.DateOnly)
}

// SendRemindersWithRateLimit wraps SendReminders with distributed locking
// to prevent duplicate sends during rapid restarts
func SendRemindersWithRateLimit(db *gorm.DB, cfg config.Config, clk clock.Clock) error {
	// Read before the lock is taken: acquiring it for the first time stamps LastRunAt.
	dailyEvents := !reminderJobRanToday(db, cfg, clock.Real().Now())

	acquired, err := acquireJobLock(db, models.JobNameDailyReminders, ReminderMinInterval, clock.Real().Now())
	if err != nil {
		logger.Error().Err(err).Msg("Error checking job lock")
		metrics.JobResult(JobReminders, metrics.ResultFailure)
		return err
	}

	if !acquired {
		logger.Info().Msg("Skipping reminder job - rate limited")
		metrics.JobResult(JobReminders, metrics.ResultSkipped)
		return nil
	}

	// Run the actual reminder logic
	err = sendReminders(db, cfg, dailyEvents, clk)

	// Release the lock, marking success if no error
	if releaseErr := releaseJobLock(db, models.JobNameDailyReminders, err == nil, clock.Real().Now()); releaseErr != nil {
		logger.Error().Err(releaseErr).Msg("Error releasing job lock")
	}
	metrics.JobDone(JobReminders, err)

	return err
}

// SendReminders runs the daily reminder job unconditionally, including its
// once-a-day events. The scheduled path goes through SendRemindersWithRateLimit.
func SendReminders(db *gorm.DB, config config.Config, clk clock.Clock) error {
	return sendReminders(db, config, true, clk)
}

// sendReminders emails due reminders. dailyEvents is false on a second run within
// the same local day (a restart, or the scheduled run after a startup run): the
// things that have no "already done" marker of their own are then skipped, namely
// the reminder.triggered and birthday.occurred webhooks and the email to users who
// only have a birthday today. Reminder emails are safe to retry: email_sent guards them.
func sendReminders(db *gorm.DB, config config.Config, dailyEvents bool, clk clock.Clock) error {
	logger.Info().Bool("daily_events", dailyEvents).Msg("Sending reminders...")
	var reminders []models.Reminder
	// Get the current time in the configured reminder timezone
	loc := config.GetReminderLocation()
	now := clk.Now().In(loc)
	// remind_at holds a calendar date at midnight UTC, so today's date in the reminder
	// timezone is compared as a UTC bound too. An offset here would make the query depend
	// on SQLite comparing these columns as text, and send a day early west of UTC if not.
	endOfDay := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, time.UTC)

	// Fetch reminders that are:
	// - Set to be sent by email
	// - Due today or before
	// - Not completed
	// - Email not yet sent for this occurrence
	err := db.Where("by_mail = ? AND remind_at <= ? AND completed = ? AND email_sent = ?",
		true, endOfDay, false, false).Find(&reminders).Error
	if err != nil {
		return fmt.Errorf("failed to fetch reminders: %w", err)
	}

	// Group reminders by user
	remindersByUser := make(map[uint][]models.Reminder)
	for _, reminder := range reminders {
		remindersByUser[reminder.UserID] = append(remindersByUser[reminder.UserID], reminder)
	}

	// Collect user IDs from reminders
	userIDSet := make(map[uint]bool)
	for userID := range remindersByUser {
		userIDSet[userID] = true
	}

	// Also include users who have birthdays today (even without reminders)
	// Check all users and use GetUpcomingBirthdays - if first result is today, include them
	var allUsers []models.User
	if !dailyEvents {
		// Birthday-only users were already mailed by today's first run.
	} else if err := db.Find(&allUsers).Error; err != nil {
		logger.Warn().Err(err).Msg("Failed to fetch all users for birthday check, continuing with reminders only")
	} else {
		for _, user := range allUsers {
			if userIDSet[user.ID] {
				continue // Already included via reminders
			}
			birthdays, err := GetUpcomingBirthdays(db, user.ID, now)
			if err != nil {
				logger.Warn().Err(err).Uint("user_id", user.ID).Msg("Failed to fetch birthdays for user")
				continue
			}
			if len(birthdays) > 0 && DaysUntilBirthday(birthdays[0].Birthday, now) == 0 {
				userIDSet[user.ID] = true
			}
		}
	}

	// Convert set to slice
	userIDs := make([]uint, 0, len(userIDSet))
	for userID := range userIDSet {
		userIDs = append(userIDs, userID)
	}

	if len(userIDs) == 0 {
		logger.Info().Msg("No reminders or birthdays to send for today")
		return nil
	}

	// Fetch all users we need to email
	var users []models.User
	if err := db.Where("id IN ?", userIDs).Find(&users).Error; err != nil {
		return fmt.Errorf("failed to fetch users: %w", err)
	}

	userByID := make(map[uint]models.User, len(users))
	for _, user := range users {
		userByID[user.ID] = user
	}

	sort.Slice(userIDs, func(i, j int) bool { return userIDs[i] < userIDs[j] })

	var sendErrors int
	for _, userID := range userIDs {
		user, exists := userByID[userID]
		if !exists {
			logger.Warn().Uint("user_id", userID).Msg("Skipping user - not found")
			continue
		}

		userReminders := remindersByUser[userID] // May be nil/empty for birthday-only users

		// Send email only when enabled; preserve reminders (email_sent=false) when disabled
		// so they are picked up again once email is configured.
		emailedNow := false
		if config.EmailEnabled() {
			if err := sendReminderEmailFn(user, userReminders, config, db, clk); err != nil {
				logger.Error().Err(err).Uint("user_id", user.ID).Msg("Error sending daily email, skipping reminder mutations for this user")
				sendErrors++
			} else {
				emailedNow = true
				// Mark reminders as email_sent so they won't be re-emailed
				for _, reminder := range userReminders {
					// Only these two columns: the row was loaded before the emails went
					// out, and saving all of it would undo an edit made in the meantime.
					if err := db.Model(&models.Reminder{}).Where("id = ?", reminder.ID).
						Updates(map[string]any{"email_sent": true, "last_sent": clk.Now()}).Error; err != nil {
						logger.Error().Err(err).Uint("reminder_id", reminder.ID).Msg("Failed to update reminder after sending email")
					} else {
						logger.Info().Uint("reminder_id", reminder.ID).Msg("Marked reminder as email_sent")
					}
				}
			}
		} else {
			logger.Info().Int("reminder_count", len(userReminders)).Uint("user_id", userID).Msg("Email sending disabled (no channel configured), skipping reminder mutations to preserve them")
		}

		// reminder.triggered fires once per occurrence. With email on, that is when
		// the email goes out (email_sent then keeps the reminder out of later runs,
		// including one that became due after today's first run). With email off
		// nothing marks the reminder, so it fires on the first run of the day only.
		if emailedNow || (!config.EmailEnabled() && dailyEvents) {
			for _, reminder := range userReminders {
				go TriggerWebhooks(db, config, reminder.UserID, "reminder.triggered", reminder, clk)
			}
		}

		if !dailyEvents {
			continue
		}

		// Fire birthday.occurred for each birthday that falls today regardless of email config
		todayBirthdays, err := GetUpcomingBirthdays(db, userID, now)
		if err != nil {
			logger.Warn().Err(err).Uint("user_id", userID).Msg("Failed to fetch birthdays for webhook")
		} else {
			for _, bday := range todayBirthdays {
				if DaysUntilBirthday(bday.Birthday, now) == 0 {
					bday := bday
					go TriggerWebhooks(db, config, userID, "birthday.occurred", bday, clk)
				}
			}
		}
	}

	if sendErrors > 0 {
		logger.Warn().Int("failed_users", sendErrors).Int("total_users", len(userIDs)).Msg("Some emails failed to send")
	}

	return nil
}

// formatDateForUser formats a time.Time according to user's date format preference
func formatDateForUser(t time.Time, dateFormat string) string {
	switch dateFormat {
	case "us":
		return t.Format("01/02/2006") // MM/DD/YYYY
	case "iso":
		return t.Format("2006-01-02") // YYYY-MM-DD
	default:
		return t.Format("02.01.2006") // DD.MM.YYYY (EU default)
	}
}

// formatBirthdayForUser formats a birthday string (YYYY-MM-DD or --MM-DD) according to user's preference
func formatBirthdayForUser(birthday string, dateFormat string) string {
	if birthday == "" {
		return ""
	}

	// Handle year-unknown format: --MM-DD
	if len(birthday) >= 2 && birthday[:2] == "--" {
		if len(birthday) >= 7 {
			month := birthday[2:4]
			day := birthday[5:7]
			switch dateFormat {
			case "us":
				return month + "/" + day
			case "iso":
				return month + "-" + day
			default:
				return day + "." + month + "."
			}
		}
		return birthday
	}

	// Handle full date format: YYYY-MM-DD
	if len(birthday) >= 10 {
		year := birthday[0:4]
		month := birthday[5:7]
		day := birthday[8:10]

		switch dateFormat {
		case "us":
			return month + "/" + day + "/" + year
		case "iso":
			return year + "-" + month + "-" + day
		default:
			return day + "." + month + "." + year
		}
	}

	return birthday
}

// Send email using Resend with daily reminders and upcoming birthdays
func sendReminderEmail(user models.User, reminders []models.Reminder, config config.Config, db *gorm.DB, clk clock.Clock) error {
	if user.Email == "" {
		logger.Warn().Uint("user_id", user.ID).Msg("Skipping reminder email because user email is missing")
		return nil
	}

	// Get user's language preference (default to "en" if not set)
	lang := user.Language
	if lang == "" {
		lang = i18n.DefaultLanguage
	}

	// Get user's date format preference (default to "eu" if not set)
	dateFormat := user.DateFormat
	if dateFormat == "" {
		dateFormat = "eu"
	}

	// Build reminder items
	reminderItems := make([]ReminderItem, 0, len(reminders))
	for _, reminder := range reminders {
		contactName := i18n.T(lang, "email.reminder.unknownContact")
		if reminder.ContactID != nil {
			var contact models.Contact
			if err := db.Where("user_id = ?", reminder.UserID).First(&contact, *reminder.ContactID).Error; err == nil {
				contactName = contact.Firstname + " " + contact.Lastname
			}
		}
		reminderItems = append(reminderItems, ReminderItem{
			Date:        formatDateForUser(reminder.RemindAt, dateFormat),
			Message:     reminder.Message,
			ContactName: contactName,
		})
	}

	// Build birthday items
	now := clk.Now().In(config.GetReminderLocation())
	birthdays, birthdayErr := GetUpcomingBirthdays(db, user.ID, now)
	if birthdayErr != nil {
		logger.Warn().Err(birthdayErr).Uint("user_id", user.ID).Msg("Failed to fetch birthdays for email, continuing without them")
	}
	birthdayItems := make([]BirthdayItem, 0, len(birthdays))
	for _, birthday := range birthdays {
		days := DaysUntilBirthday(birthday.Birthday, now)
		var daysText, badgeType string
		switch days {
		case 0:
			daysText = i18n.T(lang, "email.reminder.today")
			badgeType = "today"
		case 1:
			daysText = i18n.T(lang, "email.reminder.tomorrow")
			badgeType = "tomorrow"
		default:
			daysText = i18n.T(lang, "email.reminder.inDays", map[string]string{"days": strconv.Itoa(days)})
			badgeType = "future"
		}
		birthdayItems = append(birthdayItems, BirthdayItem{
			FormattedDate:         formatBirthdayForUser(birthday.Birthday, dateFormat),
			Name:                  birthday.Name,
			DaysText:              daysText,
			BadgeType:             badgeType,
			IsRelationship:        birthday.Type == "relationship",
			AssociatedContactName: birthday.AssociatedContactName,
			RelationshipType:      birthday.RelationshipType,
		})
	}

	htmlContent, err := renderReminderEmail(ReminderEmailData{
		RemindersTitle: i18n.T(lang, "email.reminder.remindersTitle"),
		BirthdaysTitle: i18n.T(lang, "email.reminder.birthdaysTitle"),
		ContactLabel:   i18n.T(lang, "email.reminder.contactLabel"),
		Footer:         i18n.T(lang, "email.footer"),
		Reminders:      reminderItems,
		Birthdays:      birthdayItems,
	})
	if err != nil {
		logger.Error().Err(err).Uint("user_id", user.ID).Msg("Failed to render reminder email template")
		return err
	}

	logger.Debug().Int("reminder_count", len(reminderItems)).Int("birthday_count", len(birthdayItems)).Uint("user_id", user.ID).Str("language", lang).Msg("Sending reminder email")

	// Queued, not sent inline: the outbox retries a failing mail server with backoff, so a
	// reminder is neither lost nor re-sent on the next run.
	if err := QueueEmail(db, config, &user.ID, EmailMessage{
		To:      user.Email,
		Subject: i18n.T(lang, "email.reminder.subject"),
		HTML:    htmlContent,
	}); err != nil {
		logger.Error().Err(err).Uint("user_id", user.ID).Msg("Failed to queue reminder email")
		return err
	}

	logger.Info().Uint("user_id", user.ID).Msg("Reminder email queued")

	return nil
}

// addMonths adds the specified number of months to a date, clamping to the last
// valid day of the target month to handle edge cases like Jan 31 + 1 month -> Feb 28/29
func addMonths(t time.Time, months int) time.Time {
	// Get the original day of month
	originalDay := t.Day()

	// Add months using Go's AddDate (which may overflow into next month)
	result := t.AddDate(0, months, 0)

	// If the day changed unexpectedly (overflow occurred), clamp to last day of target month
	// For example: Jan 31 + 1 month = March 3 (in non-leap year), we want Feb 28
	if result.Day() != originalDay {
		// Go back to the last day of the previous month (the intended target month)
		result = result.AddDate(0, 0, -result.Day())
	}

	return result
}

// addYears adds the specified number of years to a date, handling Feb 29 edge case
func addYears(t time.Time, years int) time.Time {
	originalDay := t.Day()
	result := t.AddDate(years, 0, 0)

	// Handle Feb 29 -> Feb 28 transition for leap year edge case
	if result.Day() != originalDay {
		result = result.AddDate(0, 0, -result.Day())
	}

	return result
}

// TodayIn returns today's calendar date in loc as midnight UTC, the same form
// remind_at is stored in.
func TodayIn(now time.Time, loc *time.Location) time.Time {
	now = now.In(loc)
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

// NextOccurrenceAfterToday steps a reminder forward until it is no longer due, so completing
// one that is several periods overdue does not mail it again straight away. "Today" is
// the date in loc, the timezone the daily job uses to decide what is due: with UTC
// here, a reminder completed east of UTC could land on a date that is already due.
func NextOccurrenceAfterToday(reminder models.Reminder, now time.Time, loc *time.Location) time.Time {
	today := TodayIn(now, loc)
	for {
		next := nextReminderTime(reminder, today)
		if next.After(today) || next.Equal(reminder.RemindAt) {
			return next
		}
		reminder.RemindAt = next
	}
}

// AdvanceReminder moves a recurring reminder that was completed or skipped to its
// NextOccurrenceAfterToday. One that reoccurs from completion and was overdue restarts
// from today and aims for today's day of the month from now on: done late on Jan 31
// it comes back on Feb 28 and then on Mar 31. Any other keeps the day it aims for.
func AdvanceReminder(reminder *models.Reminder, now time.Time, loc *time.Location) {
	today := TodayIn(now, loc)
	restarts := (reminder.ReoccurFromCompletion == nil || *reminder.ReoccurFromCompletion) && reminder.RemindAt.UTC().Before(today)
	reminder.RemindAt = NextOccurrenceAfterToday(*reminder, now, loc)
	if restarts {
		reminder.AnchorDay = today.Day()
	}
}

// CalculateNextReminderTime determines the next reminder date based on recurrence
// settings, taking today's date in UTC.
func CalculateNextReminderTime(reminder models.Reminder, now time.Time) time.Time {
	return nextReminderTime(reminder, TodayIn(now, time.UTC))
}

// nextReminderTime is CalculateNextReminderTime for a given "today" (midnight UTC
// of the calendar date).
func nextReminderTime(reminder models.Reminder, today time.Time) time.Time {
	remindAtUTC := reminder.RemindAt.UTC()

	var baseTime time.Time
	// Default to true if not specified (nil)
	reoccurFromCompletion := reminder.ReoccurFromCompletion == nil || *reminder.ReoccurFromCompletion
	if reoccurFromCompletion {
		if remindAtUTC.After(today) {
			// For reminders in the future, use the original remind at time (e.g. if I already complete a monthly reminder set for next week I am reminded again next week in one month)
			baseTime = remindAtUTC
		} else {
			// For reminders in the past use today as reference (if I complete a weekly reminder that was due last week, the next reminder is in one week from today)
			baseTime = today
		}
	} else {
		baseTime = remindAtUTC
	}

	// A schedule that runs on from its own date returns to its anchor day after a
	// shorter month: Jan 31 -> Feb 28 -> Mar 31, and Feb 29 again in the next leap year.
	// One that restarts from today has no day to return to.
	anchored := func(next time.Time) time.Time {
		if baseTime.Equal(remindAtUTC) {
			return reminder.OnAnchorDay(next)
		}
		return next
	}

	switch reminder.Recurrence {
	case "once":
		// Will be deleted anyway
		return reminder.RemindAt
	case "weekly":
		return baseTime.AddDate(0, 0, 7)
	case "monthly":
		return anchored(addMonths(baseTime, 1))
	case "quarterly":
		return anchored(addMonths(baseTime, 3))
	case "six-months":
		return anchored(addMonths(baseTime, 6))
	case "yearly":
		return anchored(addYears(baseTime, 1))
	default:
		// If the recurrence type is unrecognized, return the original RemindAt
		logger.Warn().Str("recurrence", reminder.Recurrence).Uint("reminder_id", reminder.ID).Msg("Unrecognized recurrence type")
		return reminder.RemindAt
	}
}
