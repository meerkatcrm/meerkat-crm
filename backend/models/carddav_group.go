package models

import "time"

// CardDAVGroup is a group of contacts that a CardDAV client keeps in the address
// book: a vCard of its own that names its members by their UIDs. It is kept as the
// client wrote it and is not a contact. Name is the resource's name.
type CardDAVGroup struct {
	ID        uint `gorm:"primaryKey"`
	CreatedAt time.Time
	UpdatedAt time.Time
	UserID    uint   `gorm:"not null;uniqueIndex:idx_carddav_groups_user_name"`
	Name      string `gorm:"not null;uniqueIndex:idx_carddav_groups_user_name"`
	Card      string `gorm:"not null"`
	ETag      string `gorm:"column:etag;not null;default:''"`
}

// TableName keeps the protocol's spelling out of the table's name.
func (CardDAVGroup) TableName() string { return "carddav_groups" }
