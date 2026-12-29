package database

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMigration61And62_MoveVCardSocialProfilesIntoColumnAndSearch(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	m := newMigrator(t, db)
	require.NoError(t, m.Migrate(60))
	exec := func(q string) {
		t.Helper()
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}
	exec("INSERT INTO users (id, username, email, password) VALUES (1, 'u', 'u@example.com', 'x')")
	exec(`INSERT INTO contacts (id, user_id, firstname, urls, vcard_extra) VALUES
		(1, 1, 'Nextcloud', '[{"type":"","value":"https://example.org/"}]', '{"properties":{"X-SOCIALPROFILE":[{"Value":"https://www.linkedin.com/in/example-person/","Params":{"TYPE":["LINKEDIN"]},"Group":""},{"Value":"https://github.com/example-person","Params":{"TYPE":["GITHUB"]},"Group":""}],"TZ":[{"Value":"Europe/Berlin","Params":null,"Group":""}]}}'),
		(2, 1, 'Apple', '[]', '{"properties":{"X-SOCIALPROFILE":[{"Value":"","Params":{"TYPE":["twitter"],"X-USER":["ada"]},"Group":""},{"Value":"","Params":{"TYPE":["facebook"]},"Group":""}],"SOCIALPROFILE":[{"Value":"https://example.social/@ada","Params":{"SERVICE-TYPE":["Mastodon"]},"Group":""}]}}'),
		(20, 1, 'Preferred', '[]', '{"properties":{"X-SOCIALPROFILE":[{"Value":"https://example.social/@ada","Params":{"TYPE":["pref","mastodon"]},"Group":""},{"Value":"https://example.net/ada","Params":{"TYPE":["home"]},"Group":""}]}}'),
		(3, 1, 'Plain', '[]', '{"properties":{"TZ":[{"Value":"Europe/Berlin","Params":null,"Group":""}]}}'),
		(4, 1, 'Broken', '[]', 'not json'),
		(5, 1, 'Empty', '[]', NULL)`)

	require.NoError(t, m.Migrate(62))
	column := func(id int, name string) string {
		t.Helper()
		var value sql.NullString
		require.NoError(t, db.QueryRow("SELECT "+name+" FROM contacts WHERE id = ?", id).Scan(&value))
		return value.String
	}
	assert.JSONEq(t, `[{"type":"linkedin","value":"https://www.linkedin.com/in/example-person/"},{"type":"github","value":"https://github.com/example-person"}]`, column(1, "social_profiles"))
	assert.JSONEq(t, `{"properties":{"TZ":[{"Value":"Europe/Berlin","Params":null,"Group":""}]}}`, column(1, "vcard_extra"), "the other properties stay")
	assert.JSONEq(t, `[{"type":"twitter","value":"ada"},{"type":"mastodon","value":"https://example.social/@ada"}]`, column(2, "social_profiles"))
	assert.JSONEq(t, `{"properties":{}}`, column(2, "vcard_extra"))
	assert.JSONEq(t, `[{"type":"mastodon","value":"https://example.social/@ada"},{"type":"","value":"https://example.net/ada"}]`, column(20, "social_profiles"),
		"PREF and HOME name no service")
	for _, id := range []int{3, 4, 5} {
		assert.Equal(t, "[]", column(id, "social_profiles"), "contact %d", id)
	}
	assert.Equal(t, "not json", column(4, "vcard_extra"))

	// The search finds a profile, also one saved later, and still the rest.
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", `"example-person"`))
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", "nextcloud"))
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", `"example.org"`))
	exec(`UPDATE contacts SET social_profiles = '[{"type":"xing","value":"https://www.xing.com/profile/Plain_Person"}]' WHERE id = 3`)
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", "plain_person"))
	exec(`INSERT INTO contacts (id, user_id, firstname, social_profiles) VALUES (6, 1, 'New', '[{"type":"","value":"newhandle"}]')`)
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", "newhandle"))
	exec(`INSERT INTO contacts (id, user_id, firstname) VALUES (7, 1, 'Unset')`)

	// Down: the profiles go back onto the card, and the index works without the column.
	require.NoError(t, m.Migrate(60))
	assert.JSONEq(t, `{"properties":{"TZ":[{"Value":"Europe/Berlin","Params":null,"Group":""}],"X-SOCIALPROFILE":[{"Value":"https://www.linkedin.com/in/example-person/","Params":{"TYPE":["LINKEDIN"]}},{"Value":"https://github.com/example-person","Params":{"TYPE":["GITHUB"]}}]}}`, column(1, "vcard_extra"))
	assert.JSONEq(t, `{"properties":{"X-SOCIALPROFILE":[{"Value":"newhandle","Params":{}}]}}`, column(6, "vcard_extra"))
	assert.Equal(t, "not json", column(4, "vcard_extra"))
	assert.Equal(t, 0, ftsCount(t, db, "contacts_fts", `"example-person"`))
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", "nextcloud"))
	exec("UPDATE contacts SET firstname = 'Renamed' WHERE id = 1")
	assert.Equal(t, 1, ftsCount(t, db, "contacts_fts", "renamed"))

	require.NoError(t, m.Migrate(62), "and up again")
	assert.JSONEq(t, `[{"type":"linkedin","value":"https://www.linkedin.com/in/example-person/"},{"type":"github","value":"https://github.com/example-person"}]`, column(1, "social_profiles"))
}
