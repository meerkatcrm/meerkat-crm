package models

import "time"

// CardDAVSyncState is what a user's CardDAV address book held when the server
// gave out a sync token (RFC 6578). State is a JSON object: resource name to ETag.
type CardDAVSyncState struct {
	ID     uint      `gorm:"primaryKey"`
	UserID uint      `gorm:"not null;uniqueIndex:idx_carddav_sync_states_user_token"`
	Token  string    `gorm:"not null;uniqueIndex:idx_carddav_sync_states_user_token"`
	State  string    `gorm:"not null"`
	UsedAt time.Time `gorm:"not null"`
}

// TableName keeps the protocol's spelling out of the table's name.
func (CardDAVSyncState) TableName() string { return "carddav_sync_states" }
