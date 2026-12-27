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
	"strings"
	"time"

	"github.com/golang-migrate/migrate/v4/source/iofs"
)

const (
	// PreMigrationDir is the directory, next to the database file, of the copies
	// made before a migration.
	PreMigrationDir = "pre-upgrade"
	// Copies of the database alone are small; three upgrades back is enough to go
	// back to the release before a bad one.
	preMigrationCopiesKept = 3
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
	// A restart within the same second must not touch the copy of the start before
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

// prunePreMigrationCopies keeps the newest copies. The timestamp in the name sorts
// them within one schema version only, so they are ordered by modification time.
func prunePreMigrationCopies(dir, name string) {
	// Not a glob: the name of the database file may hold [, * or ?
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var paths []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), name+"-schema") && strings.HasSuffix(entry.Name(), ".db") {
			paths = append(paths, filepath.Join(dir, entry.Name()))
		}
	}
	if len(paths) <= preMigrationCopiesKept {
		return
	}
	modified := func(path string) time.Time {
		info, err := os.Stat(path)
		if err != nil {
			return time.Time{}
		}
		return info.ModTime()
	}
	sort.Slice(paths, func(i, j int) bool { return modified(paths[i]).After(modified(paths[j])) })
	for _, old := range paths[preMigrationCopiesKept:] {
		if err := os.Remove(old); err != nil {
			logger.Warn().Err(err).Str("file", old).Msg("Could not delete an old copy of the database from before an upgrade")
		}
	}
}
