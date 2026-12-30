package database

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMigration66_IndexesPhonesAsTyped(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	m := newMigrator(t, db)
	require.NoError(t, m.Migrate(65))
	exec := func(q string) {
		t.Helper()
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}
	const national, e164 = `"06"* "12"* "34"*`, `"33612345678"*`
	exec("INSERT INTO users (id, username, email, password) VALUES (1, 'u', 'u@example.com', 'x')")
	exec(`INSERT INTO contacts (id, user_id, firstname, phones) VALUES
		(1, 1, 'Marie', '[{"value":"+33612345678","typed":"06 12 34 56 78"}]'),
		(2, 1, 'Old', '[{"value":"+41 79 555 0101"}]'),
		(3, 1, 'Bad', 'not json')`)
	assert.Equal(t, 0, ftsCount(t, db, "contacts_fts", national))

	// Up: existing rows are indexed, and the triggers index later writes
	require.NoError(t, m.Migrate(66))
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", national))
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", e164))
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", "555"), "a phone without typed stays indexed")
	exec(`UPDATE contacts SET phones = '[{"value":"+18003569377","typed":"1 800 FLOWERS"}]' WHERE id = 2`)
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", "flowers"))

	// Down: the values only, still filled and kept in sync
	require.NoError(t, m.Migrate(65))
	assert.Equal(t, 0, ftsCount(t, db, "contacts_fts", national))
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", e164))
	exec(`INSERT INTO contacts (id, user_id, firstname, phones) VALUES (4, 1, 'Dora', '[{"value":"+4930123456","typed":"030 123456"}]')`)
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", "4930123456"))
	assert.Equal(t, 0, ftsCount(t, db, "contacts_fts", `"030"*`))
}
