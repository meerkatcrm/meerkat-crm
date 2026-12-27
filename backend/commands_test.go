package main

import (
	"bytes"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"meerkat/database"
	"meerkat/models"
	"meerkat/services"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunCommand_ExitStatus(t *testing.T) {
	t.Setenv("SQLITE_DB_PATH", filepath.Join(t.TempDir(), "missing.db"))
	cases := []struct {
		name   string
		args   []string
		status int
		stdout bool
	}{
		{"help", []string{"help"}, 0, true},
		{"--help", []string{"--help"}, 0, true},
		{"unknown command", []string{"frobnicate"}, 2, false},
		{"reset-password without a user", []string{"reset-password"}, 2, false},
		{"reset-password with too many arguments", []string{"reset-password", "a", "b"}, 2, false},
		{"reset-password without a database", []string{"reset-password", "alice"}, 1, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			assert.Equal(t, tc.status, runCommand(tc.args, time.Now(), &out, &errOut))
			assert.Equal(t, tc.stdout, out.Len() > 0, "stdout")
			assert.Equal(t, !tc.stdout, errOut.Len() > 0, "stderr")
		})
	}
}

func TestRunCommand_FindsADatabaseNamedAsAFileURI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "meerkat.db")
	db, err := database.InitDB(path, time.Now())
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())

	t.Setenv("SQLITE_DB_PATH", "file:"+path+"?mode=rw")
	var out, errOut bytes.Buffer
	// The database is found and opened: the answer is about the account, not the file
	assert.Equal(t, 1, runCommand([]string{"reset-password", "nobody"}, time.Now(), &out, &errOut))
	assert.Contains(t, errOut.String(), "No account has")
}

func TestRunCommand_ResetPasswordPrintsAPasswordThatSignsIn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "meerkat.db")
	db, err := database.InitDB(path, time.Now())
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	defer sqlDB.Close()
	hash, err := services.HashPassword("the-old-password-123")
	require.NoError(t, err)
	alice := models.User{Username: "alice", Email: "alice@example.test", Password: hash}
	require.NoError(t, db.Create(&alice).Error)

	t.Setenv("SQLITE_DB_PATH", path)
	var out, errOut bytes.Buffer
	require.Equal(t, 0, runCommand([]string{"reset-password", "alice"}, time.Now(), &out, &errOut), errOut.String())
	assert.Empty(t, errOut.String())

	match := regexp.MustCompile(`(?m)^New password for alice: (\S{24})$`).FindStringSubmatch(out.String())
	require.Len(t, match, 2, out.String())
	var got models.User
	require.NoError(t, db.First(&got, alice.ID).Error)
	assert.NoError(t, got.CheckPassword(match[1]), "the printed password signs in")
}
