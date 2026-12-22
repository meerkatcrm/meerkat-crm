package models

import (
	"time"

	"gorm.io/gorm"
)

type Reminder struct {
	gorm.Model
	UserID   uint      `gorm:"not null;index" json:"-"`
	Message  string    `gorm:"not null type:text" json:"message" validate:"required,min=1,max=500"`
	ByMail   *bool     `gorm:"default:false" json:"by_mail"`
	RemindAt time.Time `gorm:"not null" json:"remind_at" validate:"required"`
	// AnchorDay is the day of the month the reminder aims for: 31 for one set on Jan 31,
	// which February can only offer the 28th. BeforeSave keeps it in step with RemindAt.
	AnchorDay             int        `gorm:"not null;default:0" json:"-"`
	Recurrence            string     `gorm:"not null" json:"recurrence" validate:"required,oneof=once weekly monthly quarterly six-months yearly"`
	ReoccurFromCompletion *bool      `gorm:"default:true" json:"reoccur_from_completion"`
	Completed             bool       `gorm:"default:false" json:"completed"`
	EmailSent             bool       `gorm:"default:false" json:"email_sent"`
	LastSent              *time.Time `gorm:"default:null" json:"last_sent"`
	ContactID             *uint      `gorm:"not null" json:"contact_id" validate:"required"`
	Contact               Contact    `gorm:"constraint:OnUpdate:CASCADE,OnDelete:CASCADE;" json:"contact,omitempty" validate:"-"`
}

// OnAnchorDay moves t, a date the reminder recurs on, to its anchor day, or to the
// last day of t's month if that month is shorter. It only moves t later: a date past
// the anchor day is not one the anchor explains.
func (r *Reminder) OnAnchorDay(t time.Time) time.Time {
	lastDay := time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, t.Location()).Day()
	if day := min(r.AnchorDay, lastDay); day > t.Day() {
		return t.AddDate(0, 0, day-t.Day())
	}
	return t
}

// BeforeSave sets the anchor day to RemindAt's whenever it does not explain that date:
// on a new reminder, and when the date moved to another day of the month. Feb 28 with
// an anchor of 31 is explained and keeps it, so a handler that takes a new date from
// the user sets the anchor itself.
func (r *Reminder) BeforeSave(tx *gorm.DB) error {
	if at := r.RemindAt.UTC(); !at.IsZero() && (r.AnchorDay < at.Day() || !r.OnAnchorDay(at).Equal(at)) {
		r.AnchorDay = at.Day()
	}
	return nil
}

type ReminderCompletion struct {
	gorm.Model
	UserID      uint      `gorm:"not null;index" json:"-"`
	ReminderID  *uint     `gorm:"index" json:"reminder_id,omitempty"`
	ContactID   uint      `gorm:"not null;index" json:"contact_id"`
	Message     string    `gorm:"not null;type:text" json:"message"`
	CompletedAt time.Time `gorm:"not null" json:"completed_at"`
}
