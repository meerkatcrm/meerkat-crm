package database

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func ftsCount(t *testing.T, db *sql.DB, table, match string) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM "+table+" WHERE "+table+" MATCH ?", match).Scan(&n), "%s %q", table, match)
	return n
}

func TestMigration41_BuildsTheSearchIndexAndTriggersKeepItInSync(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	m := newMigrator(t, db)
	require.NoError(t, m.Migrate(40))
	exec := func(q string) {
		t.Helper()
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}
	exec("INSERT INTO users (id, username, email, password) VALUES (1, 'u', 'u@example.com', 'x')")
	exec(`INSERT INTO contacts (id, user_id, firstname, lastname, emails, phones) VALUES
		(1, 1, 'Zoë', 'Müller', '[{"type":"home","value":"zoe@work.example"}]', '[{"type":"mobile","value":"+41 79 555 0101"}]'),
		(2, 1, 'Bob', 'Smith', 'not json', NULL)`)
	exec("INSERT INTO notes (id, user_id, content, date) VALUES (1, 1, 'Talked about the Zürich trip', '2030-01-01')")
	exec("INSERT INTO activities (id, user_id, title, description, location, date) VALUES (1, 1, 'Café catch-up', 'Planning', 'Münster', '2030-01-01')")

	// Up: existing rows are indexed
	require.NoError(t, m.Migrate(41))
	for table, matches := range map[string][]string{
		"contacts_fts":   {"zoe", "muller", "mül*", "work*", "555", "smith"},
		"notes_fts":      {"zurich", "zür*"},
		"activities_fts": {"cafe", "munster", "plan*"},
	} {
		for _, match := range matches {
			assert.Equal(t, 1, ftsCount(t, db, table, match), "%s MATCH %q", table, match)
		}
	}

	// Triggers: insert, update (only indexed columns matter), delete
	exec(`INSERT INTO contacts (id, user_id, firstname, emails) VALUES (3, 1, 'Carol', '[{"value":"carol@example.org"}]')`)
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", "carol"))
	exec("UPDATE contacts SET firstname = 'Karolina' WHERE id = 3")
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", "karolina"))
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", "carol"), "still matches through the e-mail address")
	exec("UPDATE contacts SET emails = '[]' WHERE id = 3")
	assert.Equal(t, 0, ftsCount(t, db, "contacts_fts", "carol"))
	exec("UPDATE contacts SET archived = 1 WHERE id = 3")
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", "karolina"), "an unrelated update keeps the row indexed")
	exec("DELETE FROM contacts WHERE id = 3")
	assert.Equal(t, 0, ftsCount(t, db, "contacts_fts", "karolina"))

	exec("UPDATE notes SET content = 'Lunch plans' WHERE id = 1")
	assert.Equal(t, 0, ftsCount(t, db, "notes_fts", "zurich"))
	assert.Equal(t, 1, ftsCount(t, db, "notes_fts", "lunch"))
	exec("UPDATE activities SET title = 'Dinner' WHERE id = 1")
	assert.Equal(t, 0, ftsCount(t, db, "activities_fts", "cafe"))
	assert.Equal(t, 1, ftsCount(t, db, "activities_fts", "dinner"))
	exec("DELETE FROM notes WHERE id = 1")
	exec("DELETE FROM activities WHERE id = 1")
	assert.Equal(t, 0, ftsCount(t, db, "notes_fts", "lunch"))
	assert.Equal(t, 0, ftsCount(t, db, "activities_fts", "dinner"))

	// Down: tables and triggers go, the data stays
	require.NoError(t, m.Migrate(40))
	var n int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name LIKE '%\\_fts%' ESCAPE '\\'").Scan(&n))
	assert.Zero(t, n, "search objects left after down")
	require.NoError(t, db.QueryRow("SELECT count(*) FROM contacts").Scan(&n))
	assert.Equal(t, 2, n)
}

// A migration that recreates contacts, notes or activities drops their triggers with the
// table, and the search index would silently go stale. It must recreate them.
func TestSearchIndexTriggersSurviveAllMigrations(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := newMigrator(t, db).Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatal(err)
	}
	for _, table := range []string{"contacts", "notes", "activities", "gifts"} {
		for _, suffix := range []string{"ai", "au", "ad"} {
			name := table + "_fts_" + suffix
			var n int
			require.NoError(t, db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type = 'trigger' AND name = ? AND tbl_name = ?", name, table).Scan(&n))
			assert.Equal(t, 1, n, "trigger %s is missing: recreate it and rebuild %s_fts", name, table)
		}
	}
}

func TestMigration49_IndexesEveryTextFieldOfAContact(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	m := newMigrator(t, db)
	require.NoError(t, m.Migrate(48))
	exec := func(q string) {
		t.Helper()
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}
	exec("INSERT INTO users (id, username, email, password) VALUES (1, 'u', 'u@example.com', 'x')")
	exec(`INSERT INTO contacts (id, user_id, firstname, lastname, emails, phones, organization, job_title, note, addresses, circles, custom_fields) VALUES
		(1, 1, 'Zoë', 'Müller', '[{"type":"home","value":"zoe@work.example"}]', '[{"value":"+41 79 555 0101"}]', 'Acme Wölfe', 'Gärtnerin', 'Likes orchids',
			'[{"street":"Hauptstrasse 5","city":"Zürich","country":"Schweiz"}]', '["Family","Chor"]', '{"Allergy":"Peanuts"}')`)

	// Up: existing rows are indexed. A row whose text is not the expected JSON is still saved.
	require.NoError(t, m.Migrate(49))
	exec(`INSERT INTO contacts (id, user_id, firstname, lastname, emails, phones, organization, job_title, note, addresses, circles, custom_fields) VALUES
		(2, 1, 'Bob', NULL, 'not json', '{"value":"x"}', NULL, NULL, '', '["just text"]', '{"a":1}', '[1,2]')`)
	for _, match := range []string{"zoe", "work*", "555", "acme", "wolfe", "gartnerin", "orchid*", "hauptstrasse", "zurich", "schweiz", "chor", "peanuts", "bob"} {
		assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", match), "MATCH %q", match)
	}
	assert.Equal(t, 0, ftsCount(t, db, "contacts_fts", "{firstname lastname nickname email phone emails phones} : acme"), "the contact list's columns do not hold the new text")
	assert.Equal(t, 0, ftsCount(t, db, "contacts_fts", "allergy"), "the names of custom fields are not text of the contact")

	// Triggers
	exec(`INSERT INTO contacts (id, user_id, firstname, department) VALUES (3, 1, 'Carol', 'Forschung')`)
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", "forschung"))
	exec(`UPDATE contacts SET department = '', how_we_met = 'Tanzkurs', custom_fields = '{"Pet":"Dackel"}', urls = '[{"value":"https://garten.example"}]', impps = '[{"type":"signal","value":"karolchen"}]' WHERE id = 3`)
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", "garten"))
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", "karolchen"))
	assert.Equal(t, 0, ftsCount(t, db, "contacts_fts", "forschung"))
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", "tanzkurs"))
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", "dackel"))
	exec("UPDATE contacts SET archived = 1 WHERE id = 3")
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", "dackel"), "an unrelated update keeps the row indexed")
	exec("DELETE FROM contacts WHERE id = 3")
	assert.Equal(t, 0, ftsCount(t, db, "contacts_fts", "carol"))

	// Down: the narrow index again, filled and kept in sync (migration 41 cannot read the odd row)
	exec("DELETE FROM contacts WHERE id = 2")
	require.NoError(t, m.Migrate(48))
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", "zoe"))
	assert.Equal(t, 0, ftsCount(t, db, "contacts_fts", "acme"))
	exec(`INSERT INTO contacts (id, user_id, firstname) VALUES (4, 1, 'Dora')`)
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", "dora"))
	var n int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name = 'contacts_search'").Scan(&n))
	assert.Zero(t, n)
}

func TestMigration59_IndexesGifts(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	m := newMigrator(t, db)
	require.NoError(t, m.Migrate(58))
	exec := func(q string) {
		t.Helper()
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}
	exec("INSERT INTO users (id, username, email, password) VALUES (1, 'u', 'u@example.com', 'x')")
	exec("INSERT INTO gifts (id, user_id, title, description) VALUES (1, 1, 'Théière', 'From the Zürich shop')")

	// Up: existing rows are indexed
	require.NoError(t, m.Migrate(59))
	for _, match := range []string{"theiere", "zur*"} {
		assert.Equal(t, 1, ftsCount(t, db, "gifts_fts", match), match)
	}

	// Triggers: insert, update (only indexed columns matter), delete
	exec("INSERT INTO gifts (id, user_id, title) VALUES (2, 1, 'Socks')")
	assert.Equal(t, 1, ftsCount(t, db, "gifts_fts", "socks"))
	exec("UPDATE gifts SET title = 'Scarf' WHERE id = 2")
	assert.Equal(t, 0, ftsCount(t, db, "gifts_fts", "socks"))
	exec("UPDATE gifts SET status = 'given' WHERE id = 2")
	assert.Equal(t, 1, ftsCount(t, db, "gifts_fts", "scarf"), "an unrelated update keeps the row indexed")
	exec("DELETE FROM gifts WHERE id = 2")
	assert.Equal(t, 0, ftsCount(t, db, "gifts_fts", "scarf"))

	// Down: table and triggers go, the data stays
	require.NoError(t, m.Migrate(58))
	var n int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name LIKE 'gifts\\_fts%' ESCAPE '\\'").Scan(&n))
	assert.Zero(t, n, "search objects left after down")
	require.NoError(t, db.QueryRow("SELECT count(*) FROM gifts").Scan(&n))
	assert.Equal(t, 1, n)
}
