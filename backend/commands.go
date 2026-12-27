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
func runCommand(args []string, out, errOut io.Writer) int {
	switch {
	case len(args) == 2 && args[0] == "reset-password":
		return resetPassword(args[1], out, errOut)
	case len(args) == 1 && (args[0] == "help" || args[0] == "--help" || args[0] == "-h"):
		fmt.Fprint(out, commandUsage)
		return 0
	}
	fmt.Fprint(errOut, commandUsage)
	return 2
}

func resetPassword(identifier string, out, errOut io.Writer) int {
	dbPath := config.LoadConfig().DBPath
	// Opening a path that does not exist would create an empty database there
	if _, err := os.Stat(dbPath); err != nil {
		fmt.Fprintf(errOut, "No database at %s (SQLITE_DB_PATH): %v\n", dbPath, err)
		return 1
	}
	db, err := database.OpenDB(dbPath)
	if err != nil {
		fmt.Fprintf(errOut, "Could not open the database at %s: %v\n", dbPath, err)
		return 1
	}
	if sqlDB, err := db.DB(); err == nil {
		defer sqlDB.Close()
	}
	username, password, err := services.ResetPasswordOf(db, identifier, time.Now())
	switch {
	case errors.Is(err, services.ErrNoSuchUser):
		fmt.Fprintf(errOut, "No account has the user name or email %q.\n", identifier)
		return 1
	case err != nil:
		fmt.Fprintf(errOut, "Could not reset the password (was this database started with this version of Meerkat?): %v\n", err)
		return 1
	}
	fmt.Fprintf(out, "New password for %s: %s\n", username, password)
	fmt.Fprintln(out, "Sign in with it and change it under Settings. Sessions that were signed in before will end.")
	return 0
}
