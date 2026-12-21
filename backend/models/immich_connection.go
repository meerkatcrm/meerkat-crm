package models

import "time"

// ImmichConnection connects a user to an Immich server, whose named people are
// linked to contacts (Contact.ImmichPersonID). One connection per user; rows are
// hard-deleted, as a soft-deleted row would block reconnecting.
type ImmichConnection struct {
	ID        uint `gorm:"primarykey"`
	CreatedAt time.Time
	UpdatedAt time.Time
	UserID    uint   `gorm:"not null;uniqueIndex"`
	BaseURL   string `gorm:"not null"` // Where the server reaches Immich
	// WebURL is where a browser reaches Immich: its configured external domain, or
	// BaseURL when it has none. Read from Immich when the connection is saved.
	WebURL          string `gorm:"not null;default:''"`
	APIKeyEncrypted string `gorm:"column:api_key_encrypted;not null"`
	// PushBirthdays lets a sync write birthdays to Immich people that have none.
	// No gorm default tag: GORM would replace false with it on create.
	PushBirthdays bool
	// The last finished sync: when, why it failed ("" = it did not) and the
	// JSON-encoded services.ImmichSyncStats. Syncs run in the background and are polled for.
	LastSyncedAt  *time.Time
	LastSyncError string `gorm:"not null;default:''"`
	LastSyncStats string `gorm:"not null;default:''"`
}
