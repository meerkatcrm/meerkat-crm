package models

import "time"

// IcsFeed is a user's subscribable calendar feed. Only the SHA-256 hash of the
// token is stored; the URL with the token is shown once. A user has at most one
// feed: a new URL replaces the hash, revoking deletes the row.
type IcsFeed struct {
	ID        uint   `gorm:"primaryKey"`
	UserID    uint   `gorm:"not null;uniqueIndex"`
	TokenHash string `gorm:"not null;uniqueIndex"`
	// When the feed was last read through its URL (see controllers.ServeIcsFeed).
	LastFetchedAt *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}
