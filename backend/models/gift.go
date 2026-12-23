package models

import "gorm.io/gorm"

// The states of a gift.
const (
	GiftIdea     = "idea"
	GiftGiven    = "given"
	GiftReceived = "received"
)

// Gift is a gift idea for one or more contacts, or a gift the user gave to them
// (given) or got from them (received).
type Gift struct {
	gorm.Model
	UserID      uint      `gorm:"not null;index" json:"-"`
	Title       string    `json:"title"`
	Description string    `gorm:"not null;default:''" json:"description"`
	URL         string    `gorm:"not null;default:''" json:"url"`
	Status      string    `gorm:"not null;default:'idea'" json:"status"`
	Date        string    `gorm:"not null;default:''" json:"date"` // "", YYYY, YYYY-MM or YYYY-MM-DD
	Contacts    []Contact `gorm:"many2many:gift_contacts;foreignKey:ID;joinForeignKey:GiftID;References:ID;joinReferences:ContactID" json:"contacts,omitempty"`
}

// MoveGiftLinks gives the gifts of one contact to another; a gift of both keeps one link.
func MoveGiftLinks(tx *gorm.DB, userID, toContactID, fromContactID uint) error {
	if err := tx.Exec(`INSERT OR IGNORE INTO gift_contacts (gift_id, contact_id)
		SELECT gift_id, ? FROM gift_contacts
		WHERE contact_id = ? AND gift_id IN (SELECT id FROM gifts WHERE user_id = ?)`,
		toContactID, fromContactID, userID).Error; err != nil {
		return err
	}
	return tx.Exec("DELETE FROM gift_contacts WHERE contact_id = ? AND gift_id IN (SELECT id FROM gifts WHERE user_id = ?)",
		fromContactID, userID).Error
}

// DeleteGiftLinks removes a contact from its gifts for good, and with it the gifts
// that were for no one else: a gift is only reached through a contact.
func DeleteGiftLinks(tx *gorm.DB, userID, contactID uint) error {
	if err := tx.Exec("DELETE FROM gift_contacts WHERE contact_id = ? AND gift_id IN (SELECT id FROM gifts WHERE user_id = ?)",
		contactID, userID).Error; err != nil {
		return err
	}
	return tx.Unscoped().Where("user_id = ? AND id NOT IN (SELECT gift_id FROM gift_contacts)", userID).Delete(&Gift{}).Error
}
