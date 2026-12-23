package config

import "testing"

// A compose file passes `REMINDER_TIME=` for a variable its .env leaves blank: set but empty.
func TestAnEmptyVariableMeansItsDefault(t *testing.T) {
	for _, key := range []string{"REMINDER_TIME", "REMINDER_TIMEZONE", "BACKUP_TIME", "PORT", "SQLITE_DB_PATH", "FRONTEND_URL", "SMTP_PORT", "BACKUP_ENABLED"} {
		t.Setenv(key, "")
	}
	cfg := LoadConfig()

	if cfg.ReminderTime != "12:00" || cfg.ReminderTimezone != "UTC" || cfg.BackupTime != "02:30" ||
		cfg.Port != "8080" || cfg.DBPath != "meerkat.db" || cfg.FrontendURL != "*" || cfg.SMTPPort != 587 || cfg.BackupEnabled {
		t.Fatalf("empty variables did not fall back to their defaults: %+v", cfg)
	}
	for _, e := range cfg.Validate() {
		if e.Field == "REMINDER_TIME" || e.Field == "BACKUP_TIME" {
			t.Errorf("an empty %s stops the server: %s", e.Field, e.Message)
		}
	}
}

func TestAValueThatIsSetIsKept(t *testing.T) {
	t.Setenv("REMINDER_TIME", "06:00")
	if got := LoadConfig().ReminderTime; got != "06:00" {
		t.Fatalf("REMINDER_TIME=06:00 loaded as %q", got)
	}
}
