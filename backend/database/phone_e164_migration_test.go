package database

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMigration65_AddsPhoneE164(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	m := newMigrator(t, db)
	require.NoError(t, m.Migrate(64))
	_, err = db.Exec(`INSERT INTO users (id, username, email, password) VALUES (1, 'u', 'u@example.com', 'x')`)
	require.NoError(t, err)

	require.NoError(t, m.Migrate(65))
	var country sql.NullString
	require.NoError(t, db.QueryRow(`SELECT default_country FROM users WHERE id = 1`).Scan(&country))
	assert.False(t, country.Valid, "never chosen")
	_, err = db.Exec(`INSERT INTO phone_parser_state (id, version) VALUES (1, 'v')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO phone_parser_state (id, version) VALUES (2, 'v')`)
	assert.Error(t, err, "one row only")

	require.NoError(t, m.Migrate(64))
	assert.Error(t, db.QueryRow(`SELECT default_country FROM users`).Scan(&country))
	_, err = db.Exec(`SELECT 1 FROM phone_parser_state`)
	assert.Error(t, err)
	var n int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n))
	assert.Equal(t, 1, n, "rolling back keeps the rows")
}
