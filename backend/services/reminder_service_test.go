package services

import (
	"fmt"
	"meerkat/clock"
	"meerkat/config"
	"meerkat/models"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupRouter() (*gorm.DB, *gin.Engine) {
	gin.SetMode(gin.ReleaseMode)

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		panic("failed to connect database")
	}

	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)

	db.AutoMigrate(&models.Contact{}, &models.Activity{}, &models.Note{}, &models.Image{}, models.Relationship{}, models.Reminder{}, models.User{}, models.JobExecution{}, models.Webhook{}, models.WebhookDelivery{}, &models.EmploymentHistory{}, &models.LifeEvent{}, &models.Gift{})

	router := gin.Default()
	router.Use(func(c *gin.Context) {
		c.Set("db", db)
		c.Next()
	})

	return db, router
}

// TestAddMonths tests the month addition helper for edge cases
func TestAddMonths(t *testing.T) {
	tests := []struct {
		name     string
		start    time.Time
		months   int
		expected time.Time
	}{
		{
			name:     "Jan 31 + 1 month = Feb 28 (non-leap year)",
			start:    time.Date(2023, 1, 31, 12, 0, 0, 0, time.UTC),
			months:   1,
			expected: time.Date(2023, 2, 28, 12, 0, 0, 0, time.UTC),
		},
		{
			name:     "Jan 31 + 1 month = Feb 29 (leap year)",
			start:    time.Date(2024, 1, 31, 12, 0, 0, 0, time.UTC),
			months:   1,
			expected: time.Date(2024, 2, 29, 12, 0, 0, 0, time.UTC),
		},
		{
			name:     "Jan 30 + 1 month = Feb 28 (non-leap year)",
			start:    time.Date(2023, 1, 30, 12, 0, 0, 0, time.UTC),
			months:   1,
			expected: time.Date(2023, 2, 28, 12, 0, 0, 0, time.UTC),
		},
		{
			name:     "Jan 29 + 1 month = Feb 28 (non-leap year)",
			start:    time.Date(2023, 1, 29, 12, 0, 0, 0, time.UTC),
			months:   1,
			expected: time.Date(2023, 2, 28, 12, 0, 0, 0, time.UTC),
		},
		{
			name:     "Jan 28 + 1 month = Feb 28 (no clamping needed)",
			start:    time.Date(2023, 1, 28, 12, 0, 0, 0, time.UTC),
			months:   1,
			expected: time.Date(2023, 2, 28, 12, 0, 0, 0, time.UTC),
		},
		{
			name:     "Jan 15 + 1 month = Feb 15 (normal case)",
			start:    time.Date(2023, 1, 15, 12, 0, 0, 0, time.UTC),
			months:   1,
			expected: time.Date(2023, 2, 15, 12, 0, 0, 0, time.UTC),
		},
		{
			name:     "Mar 31 + 1 month = Apr 30",
			start:    time.Date(2023, 3, 31, 12, 0, 0, 0, time.UTC),
			months:   1,
			expected: time.Date(2023, 4, 30, 12, 0, 0, 0, time.UTC),
		},
		{
			name:     "Aug 31 + 3 months (quarterly) = Nov 30",
			start:    time.Date(2023, 8, 31, 12, 0, 0, 0, time.UTC),
			months:   3,
			expected: time.Date(2023, 11, 30, 12, 0, 0, 0, time.UTC),
		},
		{
			name:     "Aug 31 + 6 months = Feb 28",
			start:    time.Date(2023, 8, 31, 12, 0, 0, 0, time.UTC),
			months:   6,
			expected: time.Date(2024, 2, 29, 12, 0, 0, 0, time.UTC), // 2024 is a leap year
		},
		{
			name:     "Dec 31 + 1 month = Jan 31 (year rollover)",
			start:    time.Date(2023, 12, 31, 12, 0, 0, 0, time.UTC),
			months:   1,
			expected: time.Date(2024, 1, 31, 12, 0, 0, 0, time.UTC),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := addMonths(tt.start, tt.months)
			assert.Equal(t, tt.expected, result, "Expected %v but got %v", tt.expected, result)
		})
	}
}

// TestAddYears tests the year addition helper for edge cases
func TestAddYears(t *testing.T) {
	tests := []struct {
		name     string
		start    time.Time
		years    int
		expected time.Time
	}{
		{
			name:     "Feb 29 2024 + 1 year = Feb 28 2025 (leap to non-leap)",
			start:    time.Date(2024, 2, 29, 12, 0, 0, 0, time.UTC),
			years:    1,
			expected: time.Date(2025, 2, 28, 12, 0, 0, 0, time.UTC),
		},
		{
			name:     "Feb 28 2023 + 1 year = Feb 28 2024 (normal case)",
			start:    time.Date(2023, 2, 28, 12, 0, 0, 0, time.UTC),
			years:    1,
			expected: time.Date(2024, 2, 28, 12, 0, 0, 0, time.UTC),
		},
		{
			name:     "Feb 29 2024 + 4 years = Feb 29 2028 (leap to leap)",
			start:    time.Date(2024, 2, 29, 12, 0, 0, 0, time.UTC),
			years:    4,
			expected: time.Date(2028, 2, 29, 12, 0, 0, 0, time.UTC),
		},
		{
			name:     "Jan 15 2023 + 1 year = Jan 15 2024 (normal case)",
			start:    time.Date(2023, 1, 15, 12, 0, 0, 0, time.UTC),
			years:    1,
			expected: time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := addYears(tt.start, tt.years)
			assert.Equal(t, tt.expected, result, "Expected %v but got %v", tt.expected, result)
		})
	}
}

// TestCalculateNextReminderTimeMonthlyEdgeCases tests monthly recurrence edge cases
func TestCalculateNextReminderTimeMonthlyEdgeCases(t *testing.T) {
	reoccurFalse := false

	tests := []struct {
		name     string
		reminder models.Reminder
		expected time.Time
	}{
		{
			name: "Monthly from Jan 31 should go to Feb 28",
			reminder: models.Reminder{
				RemindAt:              time.Date(2023, 1, 31, 12, 0, 0, 0, time.UTC),
				Recurrence:            "monthly",
				ReoccurFromCompletion: &reoccurFalse,
			},
			expected: time.Date(2023, 2, 28, 12, 0, 0, 0, time.UTC),
		},
		{
			name: "Monthly from Mar 31 should go to Apr 30",
			reminder: models.Reminder{
				RemindAt:              time.Date(2023, 3, 31, 12, 0, 0, 0, time.UTC),
				Recurrence:            "monthly",
				ReoccurFromCompletion: &reoccurFalse,
			},
			expected: time.Date(2023, 4, 30, 12, 0, 0, 0, time.UTC),
		},
		{
			name: "Quarterly from Aug 31 should go to Nov 30",
			reminder: models.Reminder{
				RemindAt:              time.Date(2023, 8, 31, 12, 0, 0, 0, time.UTC),
				Recurrence:            "quarterly",
				ReoccurFromCompletion: &reoccurFalse,
			},
			expected: time.Date(2023, 11, 30, 12, 0, 0, 0, time.UTC),
		},
		{
			name: "Yearly from Feb 29 leap year should go to Feb 28 non-leap",
			reminder: models.Reminder{
				RemindAt:              time.Date(2024, 2, 29, 12, 0, 0, 0, time.UTC),
				Recurrence:            "yearly",
				ReoccurFromCompletion: &reoccurFalse,
			},
			expected: time.Date(2025, 2, 28, 12, 0, 0, 0, time.UTC),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := CalculateNextReminderTime(tt.reminder, time.Now())
			assert.Equal(t, tt.expected, result, "Expected %v but got %v", tt.expected, result)
		})
	}
}

// TestCalculateNextReminderTimeUTCConsistency tests that times are handled in UTC
func TestCalculateNextReminderTimeUTCConsistency(t *testing.T) {
	reoccurFalse := false

	// Create a reminder with a non-UTC timezone
	pst, _ := time.LoadLocation("America/Los_Angeles")
	remindAt := time.Date(2023, 1, 15, 9, 0, 0, 0, pst)

	reminder := models.Reminder{
		RemindAt:              remindAt,
		Recurrence:            "weekly",
		ReoccurFromCompletion: &reoccurFalse,
	}

	result := CalculateNextReminderTime(reminder, time.Now())

	// Result should be in UTC
	assert.Equal(t, time.UTC, result.Location(), "Result should be in UTC")

	// Should be exactly 7 days later
	expectedUTC := remindAt.UTC().AddDate(0, 0, 7)
	assert.Equal(t, expectedUTC, result, "Should be 7 days after the original UTC time")
}

func TestSendReminders(t *testing.T) {
	db, _ := setupRouter()

	user := models.User{Username: "reminder-user", Password: "password123", Email: "owner@example.com"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}

	contact := models.Contact{
		UserID:    user.ID,
		Firstname: "Jane",
		Lastname:  "Doe",
	}
	db.Create(&contact)

	// Create test reminder which should be sent
	reoccurFalse := false
	byMailTrue := true
	reminder := models.Reminder{
		UserID:                user.ID,
		ContactID:             &contact.ID,
		Message:               "Test reminder",
		ByMail:                &byMailTrue,
		RemindAt:              time.Now().UTC().Add(-1 * time.Hour), // already due today
		Recurrence:            "once",
		ReoccurFromCompletion: &reoccurFalse,
	}

	db.Create(&reminder)

	var (
		calledUser      models.User
		calledReminders []models.Reminder
		callCount       int
	)

	originalSender := sendReminderEmailFn
	sendReminderEmailFn = func(u models.User, reminders []models.Reminder, cfg config.Config, db *gorm.DB, _ clock.Clock) error {
		calledUser = u
		calledReminders = reminders
		callCount++
		return nil
	}
	defer func() {
		sendReminderEmailFn = originalSender
	}()

	config := config.Config{
		UseResend:       true,
		ResendAPIKey:    "test_api_key",
		ResendFromEmail: "noreply@example.com",
		ReminderTime:    "12:00",
	}

	err := SendReminders(db, config, clock.Real())
	assert.NoError(t, err)

	assert.Equal(t, 1, callCount)
	assert.Equal(t, user.ID, calledUser.ID)
	if assert.Len(t, calledReminders, 1) {
		assert.Equal(t, reminder.ID, calledReminders[0].ID)
	}

	// After sending email, reminder should still exist but marked as email_sent=true
	var updatedReminder models.Reminder
	result := db.First(&updatedReminder, reminder.ID)
	assert.NoError(t, result.Error)
	assert.True(t, updatedReminder.EmailSent, "EmailSent should be true after email is sent")
	assert.NotNil(t, updatedReminder.LastSent, "LastSent should be set after email is sent")
}

func TestSendRemindersWithRateLimit_FirstRun(t *testing.T) {
	db, _ := setupRouter()

	// Set a short interval for testing
	originalInterval := ReminderMinInterval
	ReminderMinInterval = 100 * time.Millisecond
	defer func() { ReminderMinInterval = originalInterval }()

	user := models.User{Username: "rate-limit-user", Password: "password123", Email: "ratelimit@example.com"}
	db.Create(&user)

	contact := models.Contact{
		UserID:    user.ID,
		Firstname: "Rate",
		Lastname:  "Limit",
	}
	db.Create(&contact)

	byMailTrue := true
	reminder := models.Reminder{
		UserID:     user.ID,
		ContactID:  &contact.ID,
		Message:    "Rate limit test",
		ByMail:     &byMailTrue,
		RemindAt:   time.Now().UTC().Add(-1 * time.Hour),
		Recurrence: "weekly",
	}
	db.Create(&reminder)

	callCount := 0
	originalSender := sendReminderEmailFn
	sendReminderEmailFn = func(u models.User, reminders []models.Reminder, cfg config.Config, db *gorm.DB, _ clock.Clock) error {
		callCount++
		return nil
	}
	defer func() { sendReminderEmailFn = originalSender }()

	cfg := config.Config{
		UseResend:       true,
		ResendAPIKey:    "test_api_key",
		ResendFromEmail: "noreply@example.com",
		ReminderTime:    "12:00",
	}

	// First run should execute
	err := SendRemindersWithRateLimit(db, cfg, clock.Real())
	assert.NoError(t, err)
	assert.Equal(t, 1, callCount, "First run should send reminders")

	// Verify job execution was recorded
	var job models.JobExecution
	err = db.Where("job_name = ?", models.JobNameDailyReminders).First(&job).Error
	assert.NoError(t, err)
	assert.NotZero(t, job.LastRunAt)
}

func TestSendRemindersWithRateLimit_RateLimited(t *testing.T) {
	db, _ := setupRouter()

	// Set a long interval to ensure rate limiting
	originalInterval := ReminderMinInterval
	ReminderMinInterval = 1 * time.Hour
	defer func() { ReminderMinInterval = originalInterval }()

	user := models.User{Username: "rate-limit-user2", Password: "password123", Email: "ratelimit2@example.com"}
	db.Create(&user)

	contact := models.Contact{
		UserID:    user.ID,
		Firstname: "Rate2",
		Lastname:  "Limit2",
	}
	db.Create(&contact)

	byMailTrue := true
	reminder := models.Reminder{
		UserID:     user.ID,
		ContactID:  &contact.ID,
		Message:    "Rate limit test 2",
		ByMail:     &byMailTrue,
		RemindAt:   time.Now().UTC().Add(-1 * time.Hour),
		Recurrence: "weekly",
	}
	db.Create(&reminder)

	callCount := 0
	originalSender := sendReminderEmailFn
	sendReminderEmailFn = func(u models.User, reminders []models.Reminder, cfg config.Config, db *gorm.DB, _ clock.Clock) error {
		callCount++
		return nil
	}
	defer func() { sendReminderEmailFn = originalSender }()

	cfg := config.Config{
		UseResend:       true,
		ResendAPIKey:    "test_api_key",
		ResendFromEmail: "noreply@example.com",
		ReminderTime:    "12:00",
	}

	// First run should execute
	err := SendRemindersWithRateLimit(db, cfg, clock.Real())
	assert.NoError(t, err)
	assert.Equal(t, 1, callCount, "First run should send reminders")

	// Second run immediately after should be rate limited
	err = SendRemindersWithRateLimit(db, cfg, clock.Real())
	assert.NoError(t, err)
	assert.Equal(t, 1, callCount, "Second run should be rate limited - no additional sends")
}

func TestSendRemindersWithRateLimit_AllowsAfterInterval(t *testing.T) {
	db, _ := setupRouter()

	// Set a very short interval
	originalInterval := ReminderMinInterval
	ReminderMinInterval = 50 * time.Millisecond
	defer func() { ReminderMinInterval = originalInterval }()

	user := models.User{Username: "rate-limit-user3", Password: "password123", Email: "ratelimit3@example.com"}
	db.Create(&user)

	contact := models.Contact{
		UserID:    user.ID,
		Firstname: "Rate3",
		Lastname:  "Limit3",
	}
	db.Create(&contact)

	byMailTrue := true
	reminder := models.Reminder{
		UserID:     user.ID,
		ContactID:  &contact.ID,
		Message:    "Rate limit test 3",
		ByMail:     &byMailTrue,
		RemindAt:   time.Now().UTC().Add(-1 * time.Hour),
		Recurrence: "weekly",
	}
	db.Create(&reminder)

	callCount := 0
	originalSender := sendReminderEmailFn
	sendReminderEmailFn = func(u models.User, reminders []models.Reminder, cfg config.Config, db *gorm.DB, _ clock.Clock) error {
		callCount++
		return nil
	}
	defer func() { sendReminderEmailFn = originalSender }()

	cfg := config.Config{
		UseResend:       true,
		ResendAPIKey:    "test_api_key",
		ResendFromEmail: "noreply@example.com",
		ReminderTime:    "12:00",
	}

	// First run
	err := SendRemindersWithRateLimit(db, cfg, clock.Real())
	assert.NoError(t, err)
	assert.Equal(t, 1, callCount)

	// Record initial last run time
	var job models.JobExecution
	db.Where("job_name = ?", models.JobNameDailyReminders).First(&job)
	firstRunTime := job.LastRunAt

	// Wait for interval to pass
	time.Sleep(100 * time.Millisecond)

	// Create another reminder that's due now (since the first one was updated)
	reminder2 := models.Reminder{
		UserID:     user.ID,
		ContactID:  &contact.ID,
		Message:    "Rate limit test 3 - second",
		ByMail:     &byMailTrue,
		RemindAt:   time.Now().UTC().Add(-1 * time.Hour),
		Recurrence: "weekly",
	}
	db.Create(&reminder2)

	// Should now be allowed to run again
	err = SendRemindersWithRateLimit(db, cfg, clock.Real())
	assert.NoError(t, err)
	assert.Equal(t, 2, callCount, "Should allow run after interval passes")

	// Verify last run time was updated
	db.Where("job_name = ?", models.JobNameDailyReminders).First(&job)
	assert.True(t, job.LastRunAt.After(firstRunTime), "LastRunAt should be updated after second run")
}

// A birthday reminder is stored as midnight UTC of its calendar date. It is due on
// that date in the reminder timezone, not at the instant midnight UTC falls there.
func TestSendReminders_DueOnCalendarDate(t *testing.T) {
	for _, zone := range []string{"UTC", "Europe/Berlin", "America/Los_Angeles", "Australia/Sydney", "Pacific/Auckland", "Pacific/Kiritimati", "Pacific/Pago_Pago"} {
		t.Run(zone, func(t *testing.T) {
			db, _ := setupRouter()

			user := models.User{Username: "reminder-user", Password: "password123", Email: "owner@example.com"}
			require.NoError(t, db.Create(&user).Error)
			contact := models.Contact{UserID: user.ID, Firstname: "Jane", Lastname: "Doe"}
			require.NoError(t, db.Create(&contact).Error)

			cfg := config.Config{
				UseResend:        true,
				ResendAPIKey:     "test_api_key",
				ResendFromEmail:  "noreply@example.com",
				ReminderTimezone: zone,
			}
			// GetReminderLocation falls back to UTC, which would pass here without testing anything.
			require.Equal(t, zone, cfg.GetReminderLocation().String())
			now := time.Now().In(cfg.GetReminderLocation())
			calendarDate := func(days int) time.Time {
				return time.Date(now.Year(), now.Month(), now.Day()+days, 0, 0, 0, 0, time.UTC)
			}

			byMail, reoccurFromCompletion := true, false
			for message, remindAt := range map[string]time.Time{
				"yesterday": calendarDate(-1),
				"today":     calendarDate(0),
				"tomorrow":  calendarDate(1),
			} {
				require.NoError(t, db.Create(&models.Reminder{
					UserID:                user.ID,
					ContactID:             &contact.ID,
					Message:               message,
					ByMail:                &byMail,
					RemindAt:              remindAt,
					Recurrence:            "yearly",
					ReoccurFromCompletion: &reoccurFromCompletion,
				}).Error)
			}

			var sent []string
			originalSender := sendReminderEmailFn
			sendReminderEmailFn = func(_ models.User, reminders []models.Reminder, _ config.Config, _ *gorm.DB, _ clock.Clock) error {
				for _, reminder := range reminders {
					sent = append(sent, reminder.Message)
				}
				return nil
			}
			defer func() { sendReminderEmailFn = originalSender }()

			require.NoError(t, SendReminders(db, cfg, clock.Real()))
			assert.ElementsMatch(t, []string{"yesterday", "today"}, sent)
		})
	}
}

// A second run on the same local day (a restart after the scheduled run) must not
// mail a birthday-only user again: nothing but the day itself marks that mail as sent.
func TestSendRemindersWithRateLimit_SecondRunOfTheDaySkipsDailyEvents(t *testing.T) {
	db, _ := setupRouter()

	originalInterval := ReminderMinInterval
	ReminderMinInterval = time.Millisecond
	defer func() { ReminderMinInterval = originalInterval }()

	user := models.User{Username: "birthday-only", Password: "password123", Email: "birthday-only@example.com"}
	require.NoError(t, db.Create(&user).Error)
	today := time.Now().UTC()
	require.NoError(t, db.Create(&models.Contact{
		UserID: user.ID, Firstname: "Born", Lastname: "Today",
		Birthday: fmt.Sprintf("1990-%02d-%02d", today.Month(), today.Day()),
	}).Error)

	mailed := 0
	originalSender := sendReminderEmailFn
	sendReminderEmailFn = func(u models.User, reminders []models.Reminder, cfg config.Config, db *gorm.DB, _ clock.Clock) error {
		if u.ID == user.ID {
			mailed++
		}
		return nil
	}
	defer func() { sendReminderEmailFn = originalSender }()

	cfg := config.Config{UseResend: true, ResendAPIKey: "test_api_key", ResendFromEmail: "noreply@example.com", ReminderTimezone: "UTC"}

	require.NoError(t, SendRemindersWithRateLimit(db, cfg, clock.Real()))
	assert.Equal(t, 1, mailed, "the first run of the day sends the birthday mail")

	time.Sleep(5 * time.Millisecond)
	require.NoError(t, SendRemindersWithRateLimit(db, cfg, clock.Real()))
	assert.Equal(t, 1, mailed, "a second run on the same day must not send it again")

	// A manual trigger is explicit and still sends.
	require.NoError(t, SendReminders(db, cfg, clock.Real()))
	assert.Equal(t, 2, mailed)
}

// A birthday on 29 February, of a contact or of a relative without a contact, is mailed and
// sent to webhooks on 28 February in a year without a 29th, and only on that day.
func TestSendReminders_LeapDayBirthdayInANonLeapYear(t *testing.T) {
	db, _ := setupRouter()

	user := models.User{Username: "leap-day", Password: "password123", Email: "leap-day@example.com"}
	require.NoError(t, db.Create(&user).Error)
	contact := models.Contact{UserID: user.ID, Firstname: "Leapling", Birthday: "1996-02-29"}
	require.NoError(t, db.Create(&contact).Error)
	require.NoError(t, db.Create(&models.Relationship{UserID: user.ID, ContactID: contact.ID, Name: "Kid", Type: "Child", Birthday: "--02-29"}).Error)
	require.NoError(t, db.Create(&models.Webhook{UserID: user.ID, Name: "hook", URL: "http://127.0.0.1:1", IsActive: true, Events: []string{"birthday.occurred"}}).Error)

	originalDelivery := startDelivery
	startDelivery = func(func()) {} // only the queued rows matter
	defer func() { startDelivery = originalDelivery }()

	mailed := 0
	originalSender := sendReminderEmailFn
	sendReminderEmailFn = func(models.User, []models.Reminder, config.Config, *gorm.DB, clock.Clock) error {
		mailed++
		return nil
	}
	defer func() { sendReminderEmailFn = originalSender }()

	cfg := config.Config{UseResend: true, ResendAPIKey: "test_api_key", ResendFromEmail: "noreply@example.com", ReminderTimezone: "UTC"}
	queued := func() int64 {
		var n int64
		require.NoError(t, db.Model(&models.WebhookDelivery{}).Count(&n).Error)
		return n
	}

	for _, day := range []int{27, 28, 29} { // the 29th is 1 March
		require.NoError(t, SendReminders(db, cfg, clock.NewFake(time.Date(2027, time.February, day, 12, 0, 0, 0, time.UTC))))
		if day == 28 {
			assert.Equal(t, 1, mailed)
			assert.Eventually(t, func() bool { return queued() == 2 }, 2*time.Second, 5*time.Millisecond, "one webhook each")
		}
	}
	assert.Equal(t, 1, mailed)
}

func TestNextOccurrenceAfterToday_UsesTheGivenTimezone(t *testing.T) {
	// Far east of UTC the local date is ahead of the UTC date for part of every day;
	// the result must be after the local date whichever half of the day this runs in.
	loc := time.FixedZone("east", 14*3600)
	no := false
	reminder := models.Reminder{
		RemindAt:              TodayIn(time.Now(), loc).AddDate(0, 0, -7),
		Recurrence:            "weekly",
		ReoccurFromCompletion: &no,
	}
	next := NextOccurrenceAfterToday(reminder, time.Now(), loc)
	assert.True(t, next.After(TodayIn(time.Now(), loc)), "next occurrence %s must be after today in the reminder timezone %s", next, TodayIn(time.Now(), loc))
	assert.Equal(t, TodayIn(time.Now(), loc).AddDate(0, 0, 7), next)
}

func TestNextOccurrenceAfterToday_ReturnsToTheAnchorDayAfterAShorterMonth(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	fixed := false
	// Completing each occurrence on its own day walks the schedule one step at a time.
	walk := func(r models.Reminder, steps int) []string {
		dates := []string{}
		for range steps {
			require.NoError(t, r.BeforeSave(nil))
			r.RemindAt = NextOccurrenceAfterToday(r, r.RemindAt, time.UTC)
			dates = append(dates, r.RemindAt.Format(time.DateOnly))
		}
		return dates
	}

	assert.Equal(t, []string{"2027-02-28", "2027-03-31", "2027-04-30", "2027-05-31"},
		walk(models.Reminder{RemindAt: day(2027, 1, 31), Recurrence: "monthly", ReoccurFromCompletion: &fixed}, 4))
	assert.Equal(t, []string{"2025-02-28", "2026-02-28", "2027-02-28", "2028-02-29"},
		walk(models.Reminder{RemindAt: day(2024, 2, 29), Recurrence: "yearly", ReoccurFromCompletion: &fixed}, 4))
	assert.Equal(t, []string{"2027-02-28", "2027-05-30", "2027-08-30"},
		walk(models.Reminder{RemindAt: day(2026, 11, 30), Recurrence: "quarterly", ReoccurFromCompletion: &fixed}, 3))

	assert.Equal(t, []string{"2027-03-28", "2027-04-28"},
		walk(models.Reminder{RemindAt: day(2027, 2, 28), Recurrence: "monthly", ReoccurFromCompletion: &fixed}, 2),
		"a reminder set for the 28th stays on the 28th")

}

func TestAdvanceReminder_ReoccurringFromCompletion(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	advance := func(r *models.Reminder, completedOn time.Time) string {
		AdvanceReminder(r, completedOn, time.UTC)
		require.NoError(t, r.BeforeSave(nil))
		return r.RemindAt.Format(time.DateOnly)
	}
	monthly := func(due time.Time) *models.Reminder { // reoccurs from completion by default
		r := &models.Reminder{RemindAt: due, Recurrence: "monthly"}
		require.NoError(t, r.BeforeSave(nil))
		return r
	}

	// Done on the day it is due, it keeps the day it aims for.
	onTime := monthly(day(2027, 1, 31))
	assert.Equal(t, "2027-02-28", advance(onTime, day(2027, 1, 31)))
	assert.Equal(t, "2027-03-31", advance(onTime, day(2027, 2, 28)))
	assert.Equal(t, 31, onTime.AnchorDay)

	// Done late, it restarts from that day and aims for it.
	late := monthly(day(2027, 1, 31))
	assert.Equal(t, "2027-03-10", advance(late, day(2027, 2, 10)))
	assert.Equal(t, 10, late.AnchorDay)

	// The restart day counts, not the date a shorter month cut it to.
	lateOnThe31st := monthly(day(2027, 1, 15))
	assert.Equal(t, "2027-02-28", advance(lateOnThe31st, day(2027, 1, 31)))
	assert.Equal(t, 31, lateOnThe31st.AnchorDay)
	assert.Equal(t, "2027-03-31", advance(lateOnThe31st, day(2027, 2, 28)))
}
