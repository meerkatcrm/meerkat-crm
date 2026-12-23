package models

import "gorm.io/gorm"

// LifeEventAnniversary is the type of the events that the former contacts.anniversary
// column became.
const LifeEventAnniversary = "Anniversary"

// MaxLifeEventNoteLength is the validation limit on LifeEventInput.Note, which a
// struct tag has to repeat; TestLifeEventNoteLimit holds the two together.
const MaxLifeEventNoteLength = 1000

// LifeEvent is a dated event in a contact's life, shown on the contact's timeline:
// an anniversary, a wedding, a graduation. Type is one of the names the web app
// offers or any text the user wrote.
type LifeEvent struct {
	gorm.Model
	UserID    uint    `gorm:"not null;index" json:"-"`
	ContactID uint    `gorm:"not null;index" json:"contact_id"`
	Contact   Contact `gorm:"constraint:OnUpdate:CASCADE,OnDelete:CASCADE;" json:"-"`
	Type      string  `gorm:"not null" json:"type"`
	Date      string  `gorm:"not null" json:"date"` // YYYY-MM-DD, or --MM-DD when the year is unknown
	Note      string  `gorm:"type:text;not null;default:''" json:"note"`
}

// LifeEventInput is the DTO for creating or replacing a life event.
type LifeEventInput struct {
	Type string `json:"type" validate:"required,min=1,max=50" maxLength:"50" doc:"What happened: Anniversary, Wedding, Graduation, or any other text"`
	Date string `json:"date" validate:"required,birthday" doc:"YYYY-MM-DD, or --MM-DD when the year is unknown"`
	Note string `json:"note,omitempty" validate:"max=1000" maxLength:"1000"` // MaxLifeEventNoteLength
}
