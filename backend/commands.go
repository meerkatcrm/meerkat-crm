package main

import (
	"errors"
	"fmt"
	"io"
	"meerkat/config"
	"meerkat/database"
	"meerkat/services"
	"os"
	"time"
)

const commandUsage = `Usage:
  meerkat                                    start the server
  meerkat reset-password <user name or email>  give an account a new random password

With Docker: docker exec meerkat /app/meerkat reset-password <user name or email>
`

// runCommand runs a maintenance command instead of the server and returns the exit
// status. It works on the database of SQLITE_DB_PATH, also while the server runs.
func runCommand(args []string, now time.Time, out, errOut io.Writer) int {
	switch {
	case len(args) == 2 && args[0] == "reset-password":
		return resetPassword(args[1], now, out, errOut)
	case len(args) == 1 && (args[0] == "help" || args[0] == "--help" || args[0] == "-h"):
		_, _ = fmt.Fprint(out, commandUsage)
		return 0
	}
	_, _ = fmt.Fprint(errOut, commandUsage)
	return 2
}

func resetPassword(identifier string, now time.Time, out, errOut io.Writer) int {
	cfg := config.LoadConfig()
	dbPath := cfg.DBPath
	file, ok := database.FilePath(dbPath)
	if !ok {
		_, _ = fmt.Fprintf(errOut, "SQLITE_DB_PATH (%s) does not name a database file.\n", dbPath)
		return 1
	}
	// Opening a path that does not exist would create an empty database there
	if _, err := os.Stat(file); err != nil {
		_, _ = fmt.Fprintf(errOut, "No database at %s (SQLITE_DB_PATH): %v\n", file, err)
		return 1
	}
	db, err := database.OpenDB(dbPath)
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "Could not open the database at %s: %v\n", dbPath, err)
		return 1
	}
	if sqlDB, err := db.DB(); err == nil {
		defer sqlDB.Close()
	}
	username, password, err := services.ResetPasswordOf(db, identifier, now)
	switch {
	case errors.Is(err, services.ErrNoSuchUser):
		_, _ = fmt.Fprintf(errOut, "No account has the user name or email %q.\n", identifier)
		return 1
	case err != nil:
		_, _ = fmt.Fprintf(errOut, "Could not reset the password (was this database started with this version of Meerkat?): %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(out, "New password for %s: %s\n", username, password)
	_, _ = fmt.Fprintln(out, "Sign in with it and change it under Settings. Sessions that were signed in before will end.")
	if !cfg.PasswordLoginEnabled() {
		_, _ = fmt.Fprintln(out, "Signing in with a password is switched off (DISABLE_PASSWORD_LOGIN). Until it is switched on again, the new password does not sign in on the web.")
	}
	return 0
}
