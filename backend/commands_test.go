package main

import (
	"bytes"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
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
