package database

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMigration66_MovesTheOneImageOfEachItem(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	m := newMigrator(t, db)
	require.NoError(t, m.Migrate(65))
	_, err = db.Exec(`INSERT INTO users (id, username, email, password) VALUES (1, 'u', 'u@example.com', 'x');
		INSERT INTO notes (id, user_id, content, date, image, deleted_at) VALUES
			(1, 1, 'a', '2026-01-01', 'a_image.jpg', NULL), (2, 1, 'b', '2026-01-01', '', NULL),
			(3, 1, 'in the trash', '2026-01-01', 'c_image.jpg', '2026-02-01');
		INSERT INTO activities (id, user_id, title, date, image, deleted_at) VALUES
			(1, 1, 'a', '2026-01-01', 'd_image.jpg', NULL), (2, 1, 'deleted', '2026-01-01', 'e_image.jpg', '2026-02-01')`)
	require.NoError(t, err)

	require.NoError(t, m.Migrate(66))
	var moved string
	require.NoError(t, db.QueryRow(`SELECT group_concat(COALESCE('n' || note_id, 'a' || activity_id) || '=' || file) FROM (SELECT * FROM images ORDER BY id)`).Scan(&moved))
	assert.Equal(t, "n1=a_image.jpg,n3=c_image.jpg,a1=d_image.jpg", moved)
	_, err = db.Exec(`INSERT INTO images (user_id, note_id, activity_id, file, created_at) VALUES (1, 1, 1, 'x', '2026-01-01')`)
	assert.Error(t, err, "an image has one owner")

	require.NoError(t, m.Migrate(65))
	var kept string
	require.NoError(t, db.QueryRow(`SELECT image FROM notes WHERE id = 1`).Scan(&kept))
	assert.Equal(t, "a_image.jpg", kept, "the first image survives a rollback")
}
