package database

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var testEpoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func preMigrationCopies(t *testing.T, dir string) []string {
	t.Helper()
	copies, err := filepath.Glob(filepath.Join(dir, PreMigrationDir, "*.db"))
	require.NoError(t, err)
	return copies
}

func TestInitDB_CopiesTheDatabaseBeforeMigratingIt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "meerkat.db")

	// A database of an older release, in WAL mode, with a row that is only in the -wal file
	old, err := sql.Open("sqlite", migrationDSN(path))
	require.NoError(t, err)
	old.SetMaxOpenConns(1)
	require.NoError(t, newMigrator(t, old).Migrate(33))
	_, err = old.Exec(`PRAGMA wal_autocheckpoint = 0`)
	require.NoError(t, err)
	_, err = old.Exec(`INSERT INTO users (id, username, password, email) VALUES (1, 'alice', 'x', 'alice@example.test')`)
	require.NoError(t, err)
	wal, err := os.Stat(path + "-wal")
	require.NoError(t, err)
	require.NotZero(t, wal.Size(), "the row must still be in the -wal file for this test to mean anything")

	db, err := InitDB(path, time.Now())
	require.NoError(t, err)
	require.NoError(t, old.Close())
	sqlDB, err := db.DB()
	require.NoError(t, err)
	defer sqlDB.Close()

	copies := preMigrationCopies(t, dir)
	require.Len(t, copies, 1)
	assert.Contains(t, filepath.Base(copies[0]), "meerkat-schema33-")
	info, err := os.Stat(copies[0])
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	saved, err := sql.Open("sqlite", copies[0])
	require.NoError(t, err)
	defer saved.Close()
	var version int
	require.NoError(t, saved.QueryRow(`SELECT version FROM schema_migrations`).Scan(&version))
	assert.Equal(t, 33, version, "the copy is the database as the old release left it")
	var name string
	require.NoError(t, saved.QueryRow(`SELECT username FROM users WHERE id = 1`).Scan(&name))
	assert.Equal(t, "alice", name, "what was only in the -wal file is in the copy")

	// Up to date now: another start copies nothing
	again, err := InitDB(path, time.Now())
	require.NoError(t, err)
	againDB, err := again.DB()
	require.NoError(t, err)
	defer againDB.Close()
	assert.Len(t, preMigrationCopies(t, dir), 1)
}

func TestInitDB_DoesNotCopyANewDatabase(t *testing.T) {
	dir := t.TempDir()
	db, err := InitDB(filepath.Join(dir, "meerkat.db"), time.Now())
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	defer sqlDB.Close()
	assert.Empty(t, preMigrationCopies(t, dir))
	_, err = os.Stat(filepath.Join(dir, PreMigrationDir))
	assert.True(t, os.IsNotExist(err))
}

func TestPrunePreMigrationCopies_KeepsTheNewest(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"meerkat-schema10-a.db", "meerkat-schema20-b.db", "meerkat-schema30-c.db", "meerkat-schema40-d.db", "other.db"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600))
	}
	// Oldest first, a minute apart
	stamps := []string{"meerkat-schema40-d.db", "meerkat-schema10-a.db", "meerkat-schema20-b.db", "meerkat-schema30-c.db"}
	for i, name := range stamps {
		at := testEpoch.Add(time.Duration(i) * time.Minute)
		require.NoError(t, os.Chtimes(filepath.Join(dir, name), at, at))
	}
	prunePreMigrationCopies(dir, "meerkat")
	// A name that would be a glob pattern is taken as it is
	for i, name := range []string{"my[1]-schema1-a.db", "my[1]-schema2-b.db", "my[1]-schema3-c.db", "my[1]-schema4-d.db"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), nil, 0o600))
		at := testEpoch.Add(time.Duration(i) * time.Minute)
		require.NoError(t, os.Chtimes(filepath.Join(dir, name), at, at))
	}
	prunePreMigrationCopies(dir, "my[1]")
	assert.NoFileExists(t, filepath.Join(dir, "my[1]-schema1-a.db"))
	for _, name := range []string{"my[1]-schema2-b.db", "my[1]-schema3-c.db", "my[1]-schema4-d.db"} {
		require.NoError(t, os.Remove(filepath.Join(dir, name)))
	}
	left, err := os.ReadDir(dir)
	require.NoError(t, err)
	var names []string
	for _, e := range left {
		names = append(names, e.Name())
	}
	assert.ElementsMatch(t, []string{"meerkat-schema10-a.db", "meerkat-schema20-b.db", "meerkat-schema30-c.db", "other.db"}, names)
}

func TestCopyBeforeMigration_ASecondCopyInTheSameSecondKeepsTheFirst(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "meerkat.db")
	db, err := sql.Open("sqlite", migrationDSN(path))
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	require.NoError(t, newMigrator(t, db).Migrate(33))

	first, err := copyBeforeMigration(db, path, testEpoch)
	require.NoError(t, err)
	second, err := copyBeforeMigration(db, path, testEpoch)
	require.NoError(t, err)
	assert.NotEqual(t, first, second)
	assert.FileExists(t, first)
	assert.FileExists(t, second)
}

func TestCopyBeforeMigration_FailsWhenTheSchemaVersionCannotBeRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "meerkat.db")
	db, err := sql.Open("sqlite", migrationDSN(path))
	require.NoError(t, err)
	require.NoError(t, db.Close())

	_, err = copyBeforeMigration(db, path, testEpoch)
	assert.Error(t, err, "an error other than a missing table must stop the start, not skip the copy")
}

func TestFilePath(t *testing.T) {
	for dsn, want := range map[string]string{
		"data/meerkat.db":                 "data/meerkat.db",
		"data/meerkat.db?_pragma=x":       "data/meerkat.db",
		"file:a.db?mode=rw":               "a.db",
		"file:/app/data/meerkat.db":       "/app/data/meerkat.db",
		"file:///app/data/my%20crm.db":    "/app/data/my crm.db",
		"file://localhost/app/meerkat.db": "/app/meerkat.db",
	} {
		file, ok := FilePath(dsn)
		assert.True(t, ok, dsn)
		assert.Equal(t, want, file, dsn)
	}
	for _, dsn := range []string{":memory:", "file::memory:?cache=shared", "file:test?mode=memory&cache=shared", "file://dbserver/app/meerkat.db", ""} {
		_, ok := FilePath(dsn)
		assert.False(t, ok, dsn)
	}
}

func TestCopyBeforeMigration_NamesADirtyDatabaseByTheSchemaItHolds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "meerkat.db")
	db, err := sql.Open("sqlite", migrationDSN(path))
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	require.NoError(t, newMigrator(t, db).Migrate(33))
	// Migration 34 failed: nothing of it was applied
	_, err = db.Exec(`UPDATE schema_migrations SET version = 34, dirty = 1`)
	require.NoError(t, err)

	copied, err := copyBeforeMigration(db, path, testEpoch)
	require.NoError(t, err)
	assert.Contains(t, filepath.Base(copied), "meerkat-schema33-")
}

func TestCopyBeforeMigration_ReplacesAnUnfinishedCopyAndLeavesNoneBehind(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "meerkat.db")
	db, err := sql.Open("sqlite", migrationDSN(path))
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	require.NoError(t, newMigrator(t, db).Migrate(33))

	// What a start that was killed while copying in the same second left behind
	require.NoError(t, os.MkdirAll(filepath.Join(dir, PreMigrationDir), 0o700))
	stale := filepath.Join(dir, PreMigrationDir, "meerkat-schema33-"+testEpoch.Format("20060102-150405")+".db.tmp")
	require.NoError(t, os.WriteFile(stale, []byte("cut off"), 0o600))

	copied, err := copyBeforeMigration(db, path, testEpoch)
	require.NoError(t, err)
	assert.Equal(t, []string{copied}, preMigrationCopies(t, dir))
	assert.NoFileExists(t, stale)
}
