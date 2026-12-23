package services

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"meerkat/models"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// newWALDB opens a file-backed database in WAL mode, like the app does.
func newWALDB(t *testing.T) (*gorm.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "meerkat.db")
	db, err := gorm.Open(sqlite.Open(path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&models.User{}, &models.Contact{}, &models.EmploymentHistory{}, &models.LifeEvent{}))
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db, path
}

// readBackup unpacks a backup archive into a map of entry name to content.
func readBackup(t *testing.T, path string) map[string][]byte {
	t.Helper()
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()
	gz, err := gzip.NewReader(f)
	require.NoError(t, err)
	tr := tar.NewReader(gz)
	out := map[string][]byte{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		data, err := io.ReadAll(tr)
		require.NoError(t, err)
		out[h.Name] = data
	}
	return out
}

func TestCreateBackupSnapshotsWALDatabaseAndPhotos(t *testing.T) {
	db, dbPath := newWALDB(t)
	u1 := models.User{Username: "a", Password: "password123!A", Email: "a@example.com"}
	u2 := models.User{Username: "b", Password: "password123!A", Email: "b@example.com"}
	require.NoError(t, db.Create(&u1).Error)
	require.NoError(t, db.Create(&u2).Error)
	require.NoError(t, db.Create(&models.Contact{UserID: u1.ID, Firstname: "Alice"}).Error)
	require.NoError(t, db.Create(&models.Contact{UserID: u2.ID, Firstname: "Bob"}).Error)
	// The new rows live in the -wal file; a plain copy of the main file would miss them.
	info, err := os.Stat(dbPath + "-wal")
	require.NoError(t, err)
	require.Positive(t, info.Size())

	photos := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(photos, "sub"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(photos, "a.jpg"), []byte("photo-a"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(photos, "sub", "b.jpg"), []byte("photo-b"), 0o644))
	outside := filepath.Join(t.TempDir(), "secret.txt")
	require.NoError(t, os.WriteFile(outside, []byte("secret"), 0o600))
	require.NoError(t, os.Symlink(outside, filepath.Join(photos, "link.jpg")))

	dir := filepath.Join(t.TempDir(), "backups")
	b, err := CreateBackup(db, dir, photos, time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC))
	require.NoError(t, err)
	assert.Equal(t, "meerkat-backup-20300102-030405.tar.gz", b.Name)
	assert.Positive(t, b.Size)

	// Private permissions: personal data of every user is in there.
	if runtime.GOOS != "windows" {
		dirInfo, err := os.Stat(dir)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o700), dirInfo.Mode().Perm())
		fileInfo, err := os.Stat(filepath.Join(dir, b.Name))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), fileInfo.Mode().Perm())
	}
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "temporary files must not be left behind")

	files := readBackup(t, filepath.Join(dir, b.Name))
	assert.Equal(t, []byte("photo-a"), files["photos/a.jpg"])
	assert.Equal(t, []byte("photo-b"), files["photos/sub/b.jpg"])
	assert.NotContains(t, files, "photos/link.jpg", "symlinks are not followed")
	require.Contains(t, files, "meerkat.db")

	restored := filepath.Join(t.TempDir(), "restored.db")
	require.NoError(t, os.WriteFile(restored, files["meerkat.db"], 0o600))
	rdb, err := gorm.Open(sqlite.Open(restored), &gorm.Config{})
	require.NoError(t, err)
	defer func() { sqlDB, _ := rdb.DB(); _ = sqlDB.Close() }()
	var check string
	require.NoError(t, rdb.Raw("PRAGMA integrity_check").Scan(&check).Error)
	assert.Equal(t, "ok", check)
	var users, contacts int64
	require.NoError(t, rdb.Model(&models.User{}).Count(&users).Error)
	require.NoError(t, rdb.Model(&models.Contact{}).Count(&contacts).Error)
	assert.EqualValues(t, 2, users, "all users' data is in the backup")
	assert.EqualValues(t, 2, contacts)
}

func TestCreateBackupWithoutPhotoDir(t *testing.T) {
	db, _ := newWALDB(t)
	dir := t.TempDir()
	for _, photoDir := range []string{"", filepath.Join(t.TempDir(), "missing")} {
		b, err := CreateBackup(db, dir, photoDir, time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC))
		require.NoError(t, err)
		files := readBackup(t, filepath.Join(dir, b.Name))
		assert.Contains(t, files, "meerkat.db")
		require.NoError(t, DeleteBackup(dir, b.ID))
	}
}

func TestCreateBackupSkipsBackupDirInsidePhotoDir(t *testing.T) {
	db, _ := newWALDB(t)
	photos := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(photos, "a.jpg"), []byte("x"), 0o600))
	dir := filepath.Join(photos, "backups")
	_, err := CreateBackup(db, dir, photos, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	b, err := CreateBackup(db, dir, photos, time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	for name := range readBackup(t, filepath.Join(dir, b.Name)) {
		assert.NotContains(t, name, "backups", "earlier backups must not be nested")
	}
}

func TestCreateBackupFollowsASymlinkedPhotoDir(t *testing.T) {
	db, _ := newWALDB(t)
	real := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(real, "a.jpg"), []byte("photo-a"), 0o600))
	// The backups live inside the photos, reached through the link as well.
	link := filepath.Join(t.TempDir(), "photos")
	require.NoError(t, os.Symlink(real, link))
	dir := filepath.Join(link, "backups")

	_, err := CreateBackup(db, dir, link, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	b, err := CreateBackup(db, dir, link, time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC))
	require.NoError(t, err)

	files := readBackup(t, filepath.Join(dir, b.Name))
	assert.Equal(t, []byte("photo-a"), files["photos/a.jpg"])
	assert.Len(t, files, 2, "the database and the photo, not the earlier backup")
}

func TestCopyExactlyPadsAFileThatShrank(t *testing.T) {
	var out bytes.Buffer
	padded, err := copyExactly(&out, strings.NewReader("abc"), 5)
	require.NoError(t, err)
	assert.EqualValues(t, 2, padded)
	assert.Equal(t, []byte("abc\x00\x00"), out.Bytes())

	out.Reset()
	padded, err = copyExactly(&out, strings.NewReader("abcdef"), 4)
	require.NoError(t, err)
	assert.Zero(t, padded)
	assert.Equal(t, "abcd", out.String(), "a file that grew is cut at the promised size")
}

func TestCreateBackupSameSecondDoesNotOverwrite(t *testing.T) {
	db, _ := newWALDB(t)
	dir := t.TempDir()
	now := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	a, err := CreateBackup(db, dir, "", now)
	require.NoError(t, err)
	b, err := CreateBackup(db, dir, "", now)
	require.NoError(t, err)
	assert.EqualValues(t, 20300102030405, a.ID)
	assert.EqualValues(t, 20300102030406, b.ID, "the second one takes the next free second")
	list, err := ListBackups(dir)
	require.NoError(t, err)
	assert.Equal(t, []BackupInfo{b, a}, list)
}

func TestListBackupsNewestFirstIgnoresOtherFiles(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{
		"meerkat-backup-20300101-000000.tar.gz",
		"meerkat-backup-20300103-000000.tar.gz",
		"meerkat-backup-20300102-000000.tar.gz",
		"notes.txt",
		"meerkat-backup-20300104-000000.tar.gz.tmp",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600))
	}
	list, err := ListBackups(dir)
	require.NoError(t, err)
	var names []string
	for _, b := range list {
		names = append(names, b.Name)
	}
	assert.Equal(t, []string{
		"meerkat-backup-20300103-000000.tar.gz",
		"meerkat-backup-20300102-000000.tar.gz",
		"meerkat-backup-20300101-000000.tar.gz",
	}, names)
	assert.Equal(t, time.Date(2030, 1, 3, 0, 0, 0, 0, time.UTC), list[0].CreatedAt.UTC())
}

func TestListBackupsMissingDirIsEmpty(t *testing.T) {
	list, err := ListBackups(filepath.Join(t.TempDir(), "nope"))
	require.NoError(t, err)
	assert.Empty(t, list)
}

func TestCreateBackupPrunesOldestBeyondRetention(t *testing.T) {
	db, _ := newWALDB(t)
	dir := t.TempDir()
	other := filepath.Join(dir, "keep-me.txt")
	require.NoError(t, os.WriteFile(other, []byte("x"), 0o600))
	for day := 1; day <= 5; day++ {
		_, err := CreateBackup(db, dir, "", time.Date(2030, 1, day, 0, 0, 0, 0, time.UTC))
		require.NoError(t, err)
	}
	removed, err := PruneBackups(dir, 2)
	require.NoError(t, err)
	assert.Equal(t, 3, removed)
	list, err := ListBackups(dir)
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, "meerkat-backup-20300105-000000.tar.gz", list[0].Name)
	assert.Equal(t, "meerkat-backup-20300104-000000.tar.gz", list[1].Name)
	assert.FileExists(t, other, "files that are not backups are never touched")

	removed, err = PruneBackups(dir, 0)
	require.NoError(t, err)
	assert.Zero(t, removed, "a retention below one keeps everything")
}

func TestRunBackupCreatesAndPrunes(t *testing.T) {
	db, _ := newWALDB(t)
	dir := t.TempDir()
	for day := 1; day <= 3; day++ {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "meerkat-backup-2020010"+string(rune('0'+day))+"-000000.tar.gz"), []byte("x"), 0o600))
	}
	b, err := RunBackup(db, dir, "", 2, time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC))
	require.NoError(t, err)
	list, err := ListBackups(dir)
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, b.Name, list[0].Name)
}

func TestBackupPathOnlyFindsBackups(t *testing.T) {
	dir := t.TempDir()
	good := "meerkat-backup-20300102-030405.tar.gz"
	require.NoError(t, os.WriteFile(filepath.Join(dir, good), []byte("x"), 0o600))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "meerkat-backup-20300102-030406.tar.gz"), 0o700))

	path, name, err := BackupPath(dir, 20300102030405)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, good), path)
	assert.Equal(t, good, name)

	for _, id := range []uint64{
		0, 1, 20300102030404, // no such file
		20300102030406,  // a directory
		20301302030405,  // month 13
		20300102030465,  // second 65
		120300102030405, // 15 digits
	} {
		_, _, err := BackupPath(dir, id)
		assert.ErrorIs(t, err, ErrBackupNotFound, "id %d", id)
		assert.ErrorIs(t, DeleteBackup(dir, id), ErrBackupNotFound, "delete %d", id)
	}
	assert.FileExists(t, filepath.Join(dir, good))
}

func TestDeleteBackup(t *testing.T) {
	dir := t.TempDir()
	good := "meerkat-backup-20300102-030405.tar.gz"
	require.NoError(t, os.WriteFile(filepath.Join(dir, good), []byte("x"), 0o600))
	require.NoError(t, DeleteBackup(dir, 20300102030405))
	assert.NoFileExists(t, filepath.Join(dir, good))
	assert.ErrorIs(t, DeleteBackup(dir, 20300102030405), ErrBackupNotFound)
}

func TestBackupDue(t *testing.T) {
	dir := t.TempDir()
	berlin, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	// The daily run is at 02:30 in Berlin, which is 01:30 UTC in January.
	due := func(now time.Time) bool {
		d, err := BackupDue(dir, "02:30", berlin, now)
		require.NoError(t, err)
		return d
	}
	morning := time.Date(2030, 1, 3, 8, 0, 0, 0, time.UTC)
	assert.True(t, due(morning), "no backup yet")
	// Ten seconds before the daily run the missed one is not made up: it would be
	// the same backup twice. An hour and a half before, it is.
	assert.False(t, due(time.Date(2030, 1, 3, 1, 29, 50, 0, time.UTC)))
	assert.True(t, due(time.Date(2030, 1, 3, 0, 0, 0, 0, time.UTC)))

	// Made yesterday morning, less than a day ago: tonight's run was still missed.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "meerkat-backup-20300102-090000.tar.gz"), []byte("x"), 0o600))
	assert.True(t, due(morning))
	assert.False(t, due(time.Date(2030, 1, 3, 1, 29, 0, 0, time.UTC)), "tonight's run is still to come")

	// Made tonight at 02:30 Berlin time.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "meerkat-backup-20300103-013000.tar.gz"), []byte("x"), 0o600))
	assert.False(t, due(morning))

	// A directory that cannot be listed is an error, not "nothing is due".
	file := filepath.Join(dir, "notes.txt")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))
	_, err = BackupDue(file, "02:30", berlin, morning)
	assert.Error(t, err)
}

func TestCreateBackupRemovesStaleTempDirs(t *testing.T) {
	db, _ := newWALDB(t)
	dir := filepath.Join(t.TempDir(), "backups")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".tmp-crashed"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".tmp-crashed", "meerkat.db"), []byte("copy of all data"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0o600))

	_, err := CreateBackup(db, dir, "", time.Now())
	require.NoError(t, err)

	assert.NoDirExists(t, filepath.Join(dir, ".tmp-crashed"))
	assert.FileExists(t, filepath.Join(dir, "notes.txt"), "files that are not ours stay")
}

func TestCreateBackupTightensExistingDirMode(t *testing.T) {
	db, _ := newWALDB(t)
	dir := filepath.Join(t.TempDir(), "backups")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.Chmod(dir, 0o755))

	_, err := CreateBackup(db, dir, "", time.Now())
	require.NoError(t, err)

	info, err := os.Stat(dir)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), info.Mode().Perm())
}
