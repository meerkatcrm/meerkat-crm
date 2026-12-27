package services

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"meerkat/models"
	"strings"
	"time"

	"gorm.io/gorm"
)

// ErrNoSuchUser is returned when no account has the given user name or email.
var ErrNoSuchUser = errors.New("no user with that user name or email")

// ResetPasswordOf gives the account with this user name or email a new random
// password and returns it with the user name. It is the way back in for an
// administrator who forgot the password on an instance that sends no email. Sessions
// signed in before are not renewed, and a pending reset link stops working.
func ResetPasswordOf(db *gorm.DB, identifier string, now time.Time) (username, password string, err error) {
	identifier = strings.ToLower(strings.TrimSpace(identifier))
	if identifier == "" {
		return "", "", ErrNoSuchUser
	}
	var user models.User
	// The user name first: it may be spelled like the email of another account
	err = db.Where("username = ?", identifier).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = db.Where("email <> '' AND email = ?", identifier).First(&user).Error
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", "", ErrNoSuchUser
	}
	if err != nil {
		return "", "", err
	}

	// 18 random bytes: 24 characters, 144 bits
	raw := make([]byte, 18)
	if _, err := rand.Read(raw); err != nil {
		return "", "", fmt.Errorf("could not make a password: %w", err)
	}
	password = base64.RawURLEncoding.EncodeToString(raw)
	hash, err := HashPassword(password)
	if err != nil {
		return "", "", err
	}
	// Columns by name: Save would write the whole row back over a change made meanwhile
	updated := db.Model(&models.User{}).Where("id = ?", user.ID).Updates(map[string]any{
		"password":                    hash,
		"password_changed_at":         now,
		"password_reset_token_hash":   nil,
		"password_reset_expires_at":   nil,
		"password_reset_requested_at": nil,
	})
	if updated.Error != nil {
		return "", "", updated.Error
	}
	// The account was deleted meanwhile: do not print a password that nobody has
	if updated.RowsAffected == 0 {
		return "", "", ErrNoSuchUser
	}
	return user.Username, password, nil
}
