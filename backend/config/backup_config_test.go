package config

import "testing"

func TestBackupTimeValidatedOnlyWhenEnabled(t *testing.T) {
	invalid := func(c *Config) bool {
		for _, e := range c.Validate() {
			if e.Field == "BACKUP_TIME" {
				return true
			}
		}
		return false
	}
	if !invalid(&Config{BackupEnabled: true, BackupTime: "25:99"}) {
		t.Error("an invalid BACKUP_TIME must be reported while backups are enabled")
	}
	if invalid(&Config{BackupEnabled: false, BackupTime: "25:99"}) {
		t.Error("BACKUP_TIME is not checked while backups are disabled")
	}
	if invalid(&Config{BackupEnabled: true, BackupTime: "02:30"}) {
		t.Error("a valid BACKUP_TIME must pass")
	}
}
