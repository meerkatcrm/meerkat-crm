package models

import "time"

// Circle is what a circle is beyond its name: a colour and a description. Which
// contacts are in it stays in Contact.Circles, a list of names, so a circle needs no
// row to exist: one is written when it gets a colour or a description, or is created
// before any contact is in it. Name matches the names on contacts without regard to case.
type Circle struct {
	ID          uint `gorm:"primaryKey"`
	CreatedAt   time.Time
	UpdatedAt   time.Time
	UserID      uint   `gorm:"not null;uniqueIndex:idx_circles_user_name"`
	Name        string `gorm:"not null;uniqueIndex:idx_circles_user_name"`
	Color       string `gorm:"not null;default:''"`
	Description string `gorm:"not null;default:''"`
}
