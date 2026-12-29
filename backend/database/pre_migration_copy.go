package database

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"meerkat/logger"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/golang-migrate/migrate/v4/source/iofs"
)

const (
	// PreMigrationDir is the directory, next to the database file, of the copies
	// made before a migration.
	PreMigrationDir = "pre-upgrade"
	// Copies of the database alone are small; three schema versions back is enough to
	// go back to the release before a bad one.
	preMigrationSchemasKept = 3
	// After this long a copy is deleted (expirePreMigrationCopies).
	preMigrationCopyMaxAge = 30 * 24 * time.Hour
)

// copyBeforeMigration saves the database as one file before a migration changes it,
// so an upgrade that goes wrong, or is not wanted, can be undone: the release before
// cannot open a migrated database, and a migration is not reversed by starting it.
// VACUUM INTO writes everything that is committed, also what is still in the -wal
// file. A new database, and one that is up to date, is not copied. It returns the
// path of the copy, or "" when it made none.
func copyBeforeMigration(db *sql.DB, dbPath string, now time.Time) (string, error) {
	file, ok := FilePath(dbPath)
	if !ok {
		return "", nil
	}
	var version uint
	var dirty bool
	err := db.QueryRow("SELECT version, dirty FROM schema_migrations LIMIT 1").Scan(&version, &dirty)
	switch {
	case errors.Is(err, sql.ErrNoRows), err != nil && strings.Contains(err.Error(), "no such table"):
		return "", nil // nothing was ever migrated, so there is nothing to lose
	case err != nil:
		// A locked database or a read error says nothing about what is pending
		return "", fmt.Errorf("cannot read the schema version: %w", err)
	}
	latest, err := latestMigration()
	if err != nil {
		return "", err
	}
	if version >= latest && !dirty {
		return "", nil
	}

	dir := filepath.Join(filepath.Dir(file), PreMigrationDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	// Also when it was there already: the copy is written before its own mode is set
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	name := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	// Dirty: migration `version` failed and nothing of it was applied (RunMigrations)
	if dirty && version > 0 {
		version--
	}
	// A restart within the same second must not write into the copy of the start
	// before: that one stays until this one is complete (prune)
	stem := filepath.Join(dir, fmt.Sprintf("%s-schema%d-%s", name, version, now.UTC().Format("20060102-150405")))
	dest := stem + ".db"
	for n := 2; fileExists(dest); n++ {
		dest = fmt.Sprintf("%s-%d.db", stem, n)
	}
	// Written under another name first: a copy that was cut off, by a crash or a kill,
	// must never look like one to go back to (prune only counts *.db).
	unfinished := dest + ".tmp"
	_ = os.Remove(unfinished) // VACUUM INTO does not overwrite
	if _, err := db.Exec("VACUUM INTO ?", unfinished); err != nil {
		_ = os.Remove(unfinished)
		return "", err
	}
	// It holds every user's data: readable by the owner only, like the backups
	// (the directory is closed to others from the start).
	if err := os.Chmod(unfinished, 0o600); err != nil {
		_ = os.Remove(unfinished)
		return "", err
	}
	if err := os.Rename(unfinished, dest); err != nil {
		_ = os.Remove(unfinished)
		return "", err
	}
	prunePreMigrationCopies(dir, name)
	return dest, nil
}

func fileExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// FilePath returns the file a DSN names, as a path or as a file: URI, or false
// for a database in memory or on another host.
func FilePath(dbPath string) (string, bool) {
	file, query, _ := strings.Cut(dbPath, "?")
	if strings.Contains(file, ":memory:") || strings.Contains(query, "mode=memory") {
		return "", false
	}
	if rest, isURI := strings.CutPrefix(file, "file:"); isURI {
		file = rest
		// file://host/path: only an empty host or localhost is a local file
		if after, ok := strings.CutPrefix(file, "//"); ok {
			host, path, _ := strings.Cut(after, "/")
			if host != "" && host != "localhost" {
				return "", false
			}
			file = "/" + path
		}
		if unescaped, err := url.PathUnescape(file); err == nil {
			file = unescaped
		}
	}
	return file, file != ""
}

// latestMigration is the highest version among the embedded migrations.
func latestMigration() (uint, error) {
	source, err := iofs.New(migrationsFS, "migrations")
	if err != nil {
		return 0, err
	}
	defer func() { _ = source.Close() }()
	version, err := source.First()
	if err != nil {
		return 0, err
	}
	for {
		next, err := source.Next(version)
		if errors.Is(err, fs.ErrNotExist) {
			return version, nil
		}
		if err != nil {
			return 0, err
		}
		version = next
	}
}

// preMigrationCopy is one finished copy in the pre-upgrade directory.
type preMigrationCopy struct {
	path     string
	schema   uint64 // the schema version in its name
	modified time.Time
}

// listPreMigrationCopies returns the finished copies of the database called name,
// newest first. The timestamp in the name sorts them within one schema version only,
// so they are ordered by modification time.
func listPreMigrationCopies(dir, name string) []preMigrationCopy {
	// Not a glob: the name of the database file may hold [, * or ?
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var copies []preMigrationCopy
	for _, entry := range entries {
		rest, ours := strings.CutPrefix(entry.Name(), name+"-schema")
		if !ours || !strings.HasSuffix(rest, ".db") {
			continue
		}
		digits, _, _ := strings.Cut(rest, "-")
		schema, err := strconv.ParseUint(digits, 10, 64)
		if err != nil {
			continue // not a name copyBeforeMigration gives
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		copies = append(copies, preMigrationCopy{filepath.Join(dir, entry.Name()), schema, info.ModTime()})
	}
	sort.Slice(copies, func(i, j int) bool { return copies[i].modified.After(copies[j].modified) })
	return copies
}

// prunePreMigrationCopies keeps the newest copy of each schema version, for the
// newest schema versions. One per version: an upgrade that fails halfway is copied
// again on every restart, at the schema the failed run left, and a container that
// restarts by itself would otherwise push out the copy from before the upgrade, the
// only one the old release can open.
func prunePreMigrationCopies(dir, name string) {
	kept := map[uint64]bool{}
	for _, c := range listPreMigrationCopies(dir, name) {
		if !kept[c.schema] && len(kept) < preMigrationSchemasKept {
			kept[c.schema] = true
			continue
		}
		removePreMigrationCopy(c.path)
	}
}

// expirePreMigrationCopies deletes the copies older than preMigrationCopyMaxAge, and
// what a start that was killed while copying left behind. A copy holds every user's
// data as it was, also what was deleted since, so it must not outlive its use: going
// back to a copy that old would lose everything entered since. Only called once the
// database is migrated: while an upgrade fails, every copy stays. It returns how
// many copies it deleted.
func expirePreMigrationCopies(dbPath string, now time.Time) int {
	file, ok := FilePath(dbPath)
	if !ok {
		return 0
	}
	dir := filepath.Join(filepath.Dir(file), PreMigrationDir)
	name := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	expired := 0
	for _, c := range listPreMigrationCopies(dir, name) {
		if now.Sub(c.modified) > preMigrationCopyMaxAge && removePreMigrationCopy(c.path) {
			expired++
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return expired
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), name+"-schema") && strings.HasSuffix(entry.Name(), ".db.tmp") {
			removePreMigrationCopy(filepath.Join(dir, entry.Name()))
		}
	}
	return expired
}

func removePreMigrationCopy(path string) bool {
	if err := os.Remove(path); err != nil {
		logger.Warn().Err(err).Str("file", path).Msg("Could not delete an old copy of the database from before an upgrade")
		return false
	}
	return true
}
