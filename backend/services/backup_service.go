package services

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"meerkat/logger"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
)

const (
	backupTimeLayout = "20060102-150405"
	backupIDLayout   = "20060102150405"
	backupDBName     = "meerkat.db"
	backupPhotosDir  = "photos"
)

// ErrBackupNotFound means there is no backup with that id.
var ErrBackupNotFound = errors.New("backup not found")

// backupNamePattern is the only shape of file name that is listed. Files of any
// other name in the backup directory are not backups and are never touched.
var backupNamePattern = regexp.MustCompile(`^meerkat-backup-(\d{8}-\d{6})\.tar\.gz$`)

// backupMu serialises creating and pruning backups.
var backupMu sync.Mutex

// BackupInfo describes one backup file. Its ID is the UTC second it was made in,
// written as a number (20261219023000): the API addresses a backup by it, so no
// file name ever comes in from a request.
type BackupInfo struct {
	ID        uint64
	Name      string
	Size      int64
	CreatedAt time.Time
}

func backupAt(created time.Time, size int64) BackupInfo {
	created = created.UTC().Truncate(time.Second)
	id, _ := strconv.ParseUint(created.Format(backupIDLayout), 10, 64)
	return BackupInfo{ID: id, Name: "meerkat-backup-" + created.Format(backupTimeLayout) + ".tar.gz", Size: size, CreatedAt: created}
}

// CreateBackup writes one backup archive into backupDir: a consistent snapshot of
// the whole database (all users) taken with VACUUM INTO, which is safe while the
// database is in WAL mode and in use, plus the files under photoDir. The archive
// is a .tar.gz holding "meerkat.db" and "photos/...". The directory is created
// private (0700) and the archive is 0600, because it holds every user's data.
func CreateBackup(db *gorm.DB, backupDir, photoDir string, now time.Time) (BackupInfo, error) {
	backupMu.Lock()
	defer backupMu.Unlock()

	if err := ensurePrivateDir(backupDir); err != nil {
		return BackupInfo{}, fmt.Errorf("failed to prepare backup directory: %w", err)
	}
	removeStaleTempDirs(backupDir)
	work, err := os.MkdirTemp(backupDir, ".tmp-")
	if err != nil {
		return BackupInfo{}, fmt.Errorf("failed to create temporary directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(work) }()

	snapshot := filepath.Join(work, backupDBName)
	if err := db.Exec("VACUUM INTO ?", snapshot).Error; err != nil {
		return BackupInfo{}, fmt.Errorf("failed to snapshot database: %w", err)
	}
	archive := filepath.Join(work, "backup.tar.gz")
	if err := writeBackupArchive(archive, snapshot, photoDir, backupDir, now); err != nil {
		return BackupInfo{}, err
	}

	// Two backups in one second: the later one takes the next free second.
	b := backupAt(now, 0)
	for ; ; b = backupAt(b.CreatedAt.Add(time.Second), 0) {
		if _, err := os.Lstat(filepath.Join(backupDir, b.Name)); errors.Is(err, fs.ErrNotExist) {
			break
		} else if err != nil {
			return BackupInfo{}, err
		}
	}
	final := filepath.Join(backupDir, b.Name)
	if err := os.Rename(archive, final); err != nil {
		return BackupInfo{}, fmt.Errorf("failed to store backup: %w", err)
	}
	info, err := os.Stat(final)
	if err != nil {
		return BackupInfo{}, err
	}
	b.Size = info.Size()
	return b, nil
}

// removeStaleTempDirs deletes ".tmp-*" work directories left behind by a crash
// during an earlier backup; each may hold a full copy of the database. The
// caller holds backupMu, so none of them is in use by this process; Meerkat runs
// as one process per data directory.
func removeStaleTempDirs(backupDir string) {
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), ".tmp-") {
			_ = os.RemoveAll(filepath.Join(backupDir, e.Name()))
		}
	}
}

// ensurePrivateDir creates dir with mode 0700, or tightens an existing one to
// 0700: it holds every user's data, whatever mode it was created with. Where
// the server may not change the mode (a share or mount that someone else owns),
// the directory keeps it; the archives in it are 0600 either way.
func ensurePrivateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	_ = os.Chmod(dir, 0o700) //nolint:gosec // a directory needs the x bit; this is the private mode
	return nil
}

func writeBackupArchive(dest, snapshot, photoDir, backupDir string, now time.Time) (err error) {
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // path built from our own temp dir
	if err != nil {
		return err
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
	}()
	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)

	if err := addFileToTar(tw, snapshot, backupDBName, now); err != nil {
		return fmt.Errorf("failed to archive database: %w", err)
	}
	if photoDir != "" {
		if err := addPhotosToTar(tw, photoDir, backupDir, now); err != nil {
			return fmt.Errorf("failed to archive photos: %w", err)
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	return out.Sync()
}

func addFileToTar(tw *tar.Writer, path, name string, now time.Time) error {
	f, err := os.Open(path) //nolint:gosec // caller passes paths it built or walked
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: info.Size(), ModTime: now.UTC()}); err != nil {
		return err
	}
	padded, err := copyExactly(tw, f, info.Size())
	if padded > 0 {
		logger.Warn().Str("file", name).Int64("bytes", padded).Msg("File shrank while it was backed up: its end in the backup is zeros")
	}
	return err
}

// copyExactly writes size bytes to w: those of r, then zeros if r ends early. The
// tar header has already promised the size, and a photo that is replaced by a
// shorter one while it is read must not fail the whole backup. It returns how
// many zeros it wrote.
func copyExactly(w io.Writer, r io.Reader, size int64) (padded int64, err error) {
	n, err := io.CopyN(w, r, size)
	if errors.Is(err, io.EOF) {
		padded = size - n
		_, err = w.Write(make([]byte, padded))
	}
	return padded, err
}

// addPhotosToTar adds the regular files under photoDir as "photos/<relative path>".
// Symlinks inside it are skipped (they could point outside the directory) and so
// is the backup directory itself when it lives inside the photo directory. The
// photo directory may itself be a symlink: the walk would not follow it, so it
// is resolved first.
func addPhotosToTar(tw *tar.Writer, photoDir, backupDir string, now time.Time) error {
	root, err := filepath.EvalSymlinks(photoDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil {
		root, err = filepath.Abs(root)
	}
	if err != nil {
		return err
	}
	skip := backupDir
	if resolved, err := filepath.EvalSymlinks(backupDir); err == nil {
		skip = resolved
	}
	skip, _ = filepath.Abs(skip)
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil // removed while walking
			}
			return err
		}
		if d.IsDir() {
			if path == skip {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if err := addFileToTar(tw, path, backupPhotosDir+"/"+filepath.ToSlash(rel), now); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		return nil
	})
}

// ListBackups returns the backups in backupDir, newest first. A missing
// directory means no backups. Files that are not backups are ignored.
func ListBackups(backupDir string) ([]BackupInfo, error) {
	entries, err := os.ReadDir(backupDir)
	if errors.Is(err, fs.ErrNotExist) {
		return []BackupInfo{}, nil
	}
	if err != nil {
		return nil, err
	}
	backups := []BackupInfo{}
	for _, e := range entries {
		m := backupNamePattern.FindStringSubmatch(e.Name())
		if m == nil || !e.Type().IsRegular() {
			continue
		}
		created, err := time.ParseInLocation(backupTimeLayout, m[1], time.UTC)
		if err != nil {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		backups = append(backups, backupAt(created, info.Size()))
	}
	sort.Slice(backups, func(i, j int) bool { return backups[i].ID > backups[j].ID })
	return backups, nil
}

// BackupPath returns the file of the backup with that id. The path is built from
// the id's digits alone, so it cannot leave backupDir.
func BackupPath(backupDir string, id uint64) (path, name string, err error) {
	created, err := time.ParseInLocation(backupIDLayout, fmt.Sprintf("%014d", id), time.UTC)
	if err != nil {
		return "", "", ErrBackupNotFound
	}
	name = backupAt(created, 0).Name
	path = filepath.Join(backupDir, name)
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return "", "", ErrBackupNotFound
	}
	return path, name, nil
}

// DeleteBackup removes one backup.
func DeleteBackup(backupDir string, id uint64) error {
	backupMu.Lock()
	defer backupMu.Unlock()
	path, _, err := BackupPath(backupDir, id)
	if err != nil {
		return err
	}
	return os.Remove(path)
}

// PruneBackups deletes all but the keep newest backups and returns how many it
// removed. A keep below one keeps everything.
func PruneBackups(backupDir string, keep int) (int, error) {
	if keep < 1 {
		return 0, nil
	}
	backupMu.Lock()
	defer backupMu.Unlock()
	backups, err := ListBackups(backupDir)
	if err != nil {
		return 0, err
	}
	removed := 0
	for i := keep; i < len(backups); i++ {
		if err := os.Remove(filepath.Join(backupDir, backups[i].Name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return removed, err
		}
		removed++
	}
	return removed, nil
}

// RunBackup creates a backup and then prunes down to the keep newest. A backup
// that was made is returned even when pruning failed after it.
func RunBackup(db *gorm.DB, backupDir, photoDir string, keep int, now time.Time) (BackupInfo, error) {
	b, err := CreateBackup(db, backupDir, photoDir, now)
	if err != nil {
		return BackupInfo{}, err
	}
	if _, err := PruneBackups(backupDir, keep); err != nil {
		return b, fmt.Errorf("backup created but pruning old backups failed: %w", err)
	}
	return b, nil
}

// backupDueSoon is how close the next daily run may be for a missed one not to be
// made up: the two would be the same backup twice.
const backupDueSoon = time.Hour

// BackupDue reports whether the daily run was missed, because the server was off
// at that time: there is no backup, or the newest was made before the last time
// the clock in loc showed dailyAt ("02:30"). Any backup since then counts, one
// made by hand included: the data is covered. It is not due when the next daily
// run is less than an hour away.
func BackupDue(backupDir, dailyAt string, loc *time.Location, now time.Time) (bool, error) {
	at, err := time.Parse("15:04", dailyAt)
	if err != nil {
		return false, err
	}
	backups, err := ListBackups(backupDir)
	if err != nil {
		return false, err
	}
	now = now.In(loc)
	last := time.Date(now.Year(), now.Month(), now.Day(), at.Hour(), at.Minute(), 0, 0, loc)
	if last.After(now) {
		last = last.AddDate(0, 0, -1)
	}
	if last.AddDate(0, 0, 1).Sub(now) < backupDueSoon {
		return false, nil
	}
	return len(backups) == 0 || backups[0].CreatedAt.Before(last), nil
}
