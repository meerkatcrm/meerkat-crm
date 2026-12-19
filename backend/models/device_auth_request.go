package models

import "time"

const (
	DeviceAuthPending  = "pending"
	DeviceAuthApproved = "approved"
	DeviceAuthDenied   = "denied"
)

// DeviceAuthRequest is a native app's pending sign-in (see controllers/device_auth_controller.go).
// Rows are short-lived and hard-deleted.
type DeviceAuthRequest struct {
	ID             uint `gorm:"primaryKey"`
	CreatedAt      time.Time
	ExpiresAt      time.Time
	DeviceCodeHash string `gorm:"not null;unique"`
	UserCode       string `gorm:"not null;unique"`
	Name           string `gorm:"not null"`
	Status         string `gorm:"not null;default:pending"`
	UserID         *uint  // who approved; nil until then
	LastPolledAt   *time.Time
}
