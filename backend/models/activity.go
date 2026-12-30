package models

import (
	"time"

	"gorm.io/gorm"
)

// Activity struct to represent shared activities with one or more contacts
type Activity struct {
	gorm.Model
	UserID      uint      `gorm:"not null;index" json:"-"`
	Title       string    `json:"title" validate:"required,min=1,max=200"`
	Description string    `json:"description" validate:"max=2000"`
	Location    string    `json:"location" validate:"max=300"`
	Date        time.Time `json:"date" validate:"required"`
	// EndDate is the last day of an activity that spans several days, else nil.
	EndDate  *time.Time `json:"end_date"`
	Image    string     `gorm:"not null;default:''" json:"image"` // file of the first image; set only through the image endpoints
	ImageIDs []uint     `gorm:"-" json:"image_ids"`               // from the images table, see controllers.loadImageIDs
	Contacts []Contact  `gorm:"many2many:activity_contacts;foreignKey:ID;joinForeignKey:ActivityID;References:ID;joinReferences:ContactID" json:"contacts,omitempty"`
}

// ActivityEndDate is the end date to store for an activity on date: nil unless end is on
// a later UTC day. ok is false when end is on an earlier day.
func ActivityEndDate(date time.Time, end *time.Time) (stored *time.Time, ok bool) {
	if end == nil {
		return nil, true
	}
	day := func(t time.Time) time.Time { return t.UTC().Truncate(24 * time.Hour) }
	first, last := day(date), day(*end)
	if !last.After(first) {
		return nil, last.Equal(first)
	}
	return &last, true
}
