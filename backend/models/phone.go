package models

import "gorm.io/gorm"

// DefaultRegion is the user's default country, "" when there is none.
func DefaultRegion(db *gorm.DB, userID uint) (string, error) {
	if userID == 0 {
		return "", nil
	}
	var user User
	err := db.Session(&gorm.Session{NewDB: true}).Select("default_country").
		Where("id = ?", userID).Limit(1).Find(&user).Error
	if err != nil || user.DefaultCountry == nil {
		return "", err
	}
	return *user.DefaultCountry, nil
}

func (c *Contact) settlePhones(tx *gorm.DB) error {
	region, err := DefaultRegion(tx, c.UserID)
	if err != nil {
		return err
	}
	var stored Contact
	if c.ID != 0 {
		if err := tx.Session(&gorm.Session{NewDB: true}).Unscoped().Select("phones").
			Where("id = ?", c.ID).Limit(1).Find(&stored).Error; err != nil {
			return err
		}
	}
	ReconcilePhones(c.Phones, stored.Phones, region)
	for i := range c.Phones {
		SettlePhone(&c.Phones[i], region)
	}
	c.Phones = DedupePhones(c.Phones)
	return nil
}
