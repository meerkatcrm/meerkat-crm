package database

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMigration57_AnniversariesBecomeLifeEvents(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	m := newMigrator(t, db)
	require.NoError(t, m.Migrate(56))
	_, err = db.Exec(`INSERT INTO users (id, username, email, password) VALUES (1, 'u', 'u@example.com', 'x')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO contacts (id, user_id, firstname, anniversary, vcard_extra, deleted_at) VALUES
		(1, 1, 'Full', '2015-06-01', '{"properties":{"X-FOO":[{"Group":"","Params":null,"Value":"bar"}]}}', NULL),
		(2, 1, 'Yearless', '--06-01', '', NULL),
		(3, 1, 'None', '', '', NULL),
		(4, 1, 'Trashed', '2001-02-03', NULL, '2026-01-01 10:00:00'),
		(5, 1, 'NoSuchDay', '2010-06-31', '', NULL)`)
	require.NoError(t, err)

	require.NoError(t, m.Migrate(57))

	rows, err := db.Query(`SELECT contact_id, user_id, type, date, deleted_at IS NOT NULL FROM life_events ORDER BY contact_id`)
	require.NoError(t, err)
	defer rows.Close()
	type event struct {
		contact, user int
		kind, date    string
		deleted       bool
	}
	var events []event
	for rows.Next() {
		var e event
		require.NoError(t, rows.Scan(&e.contact, &e.user, &e.kind, &e.date, &e.deleted))
		events = append(events, e)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []event{
		{1, 1, "Anniversary", "2015-06-01", false},
		{2, 1, "Anniversary", "--06-01", false},
		{4, 1, "Anniversary", "2001-02-03", true}, // restored with its contact
		{5, 1, "Anniversary", "2010-06-31", false},
	}, events)

	// The vCard keeps ANNIVERSARY as an unmapped property, beside what was there.
	extra := func(id int, path string) (value sql.NullString) {
		require.NoError(t, db.QueryRow(`SELECT json_extract(CASE WHEN json_valid(vcard_extra) THEN vcard_extra END, ?) FROM contacts WHERE id = ?`, path, id).Scan(&value))
		return value
	}
	assert.Equal(t, "2015-06-01", extra(1, "$.properties.ANNIVERSARY[0].Value").String)
	assert.Equal(t, "bar", extra(1, "$.properties.\"X-FOO\"[0].Value").String)
	assert.Equal(t, "--06-01", extra(2, "$.properties.ANNIVERSARY[0].Value").String)
	assert.Equal(t, "2001-02-03", extra(4, "$.properties.ANNIVERSARY[0].Value").String)
	assert.False(t, extra(5, "$.properties.ANNIVERSARY").Valid, "a day that does not exist was never in the card")
	var untouched string
	require.NoError(t, db.QueryRow(`SELECT COALESCE(vcard_extra, '') FROM contacts WHERE id = 3`).Scan(&untouched))
	assert.Empty(t, untouched)

	// One that only the card has, as after a phone changed a contact that has no event.
	_, err = db.Exec(`UPDATE contacts SET vcard_extra = '{"properties":{"ANNIVERSARY":[{"Group":"","Params":null,"Value":"1999-09-09"}]}}' WHERE id = 3`)
	require.NoError(t, err)

	// A card whose date a phone changed after the upgrade: the event still has the old one.
	_, err = db.Exec(`UPDATE contacts SET vcard_extra = json_set(vcard_extra, '$.properties.ANNIVERSARY[0].Value', '2002-02-02') WHERE id = 2`)
	require.NoError(t, err)

	require.NoError(t, m.Migrate(56))
	var anniversaries string
	require.NoError(t, db.QueryRow(`SELECT group_concat(anniversary, '|') FROM (SELECT anniversary FROM contacts ORDER BY id)`).Scan(&anniversaries))
	assert.Equal(t, "2015-06-01|--06-01|1999-09-09|2001-02-03|2010-06-31", anniversaries)
	assert.False(t, extra(1, "$.properties.ANNIVERSARY").Valid)
	assert.False(t, extra(3, "$.properties.ANNIVERSARY").Valid)
	assert.Equal(t, "2002-02-02", extra(2, "$.properties.ANNIVERSARY[0].Value").String, "a date the column does not hold is not thrown away")
	assert.Equal(t, "bar", extra(1, "$.properties.\"X-FOO\"[0].Value").String)
}
