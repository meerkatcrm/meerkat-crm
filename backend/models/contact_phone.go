package models

import (
	"cmp"
	"slices"
	"strings"

	"meerkat/phone"

	"gorm.io/gorm"
)

// DefaultRegion is the user's default country, "" when there is none.
func DefaultRegion(db *gorm.DB, userID uint) (string, error) {
	var user User
	err := db.Session(&gorm.Session{NewDB: true}).Select("default_country").
		Where("id = ?", userID).Limit(1).Find(&user).Error
	return user.DefaultCountry, err
}

// settlePhones normalizes the numbers about to be saved. Typed is carried from the stored
// entry of the same number, as a request or a card holds the value alone.
func settlePhones(phones, stored []ContactPhone, region string) []ContactPhone {
	out := make([]ContactPhone, 0, len(phones))
	for _, p := range phones {
		p.Display = ""
		// The stored text sent back (a card in "as typed" mode) keeps its number, even
		// if the default country no longer reads it.
		if i := slices.IndexFunc(stored, func(s ContactPhone) bool { return s.Typed != "" && s.Typed == p.Value }); i >= 0 {
			p.Value, p.Typed = stored[i].Value, stored[i].Typed
		} else if e := phone.E164(p.Value, region); e != "" && e != p.Value {
			p.Value, p.Typed = e, p.Value
		} else if phone.E164(p.Typed, region) != p.Value || p.Value == "" {
			p.Typed = ""
		}
		if p.Typed == "" {
			// The entry under the same label first: two may hold one number.
			i := slices.IndexFunc(stored, func(s ContactPhone) bool { return s.Value == p.Value && strings.EqualFold(s.Type, p.Type) })
			if i < 0 {
				i = slices.IndexFunc(stored, func(s ContactPhone) bool { return s.Value == p.Value })
			}
			if i >= 0 {
				p.Typed = stored[i].Typed
			}
		}
		// Two spellings of one number under one label are one entry.
		i := slices.IndexFunc(out, func(o ContactPhone) bool {
			return o.Value == p.Value && (o.Type == "" || p.Type == "" || strings.EqualFold(o.Type, p.Type))
		})
		if i < 0 {
			out = append(out, p)
			continue
		}
		out[i].Type = cmp.Or(out[i].Type, p.Type)
		out[i].Typed = cmp.Or(out[i].Typed, p.Typed)
	}
	return out
}

func (c *Contact) settlePhones(tx *gorm.DB) error {
	// A write of single columns (archiving) does not save the phones: leave them as stored.
	if _, columns := tx.Statement.Dest.(map[string]interface{}); columns || (len(c.Phones) == 0 && c.Phone == "") {
		return nil
	}
	region, err := DefaultRegion(tx, c.UserID)
	if err != nil {
		return err
	}
	// A client may send the scalar alone: converted, it becomes an entry that keeps its text.
	if len(c.Phones) == 0 {
		if e := phone.E164(c.Phone, region); e != "" && e != c.Phone {
			c.Phones = []ContactPhone{{Value: c.Phone}}
		} else {
			return nil
		}
	}
	var stored Contact
	if c.ID != 0 {
		if err := tx.Session(&gorm.Session{NewDB: true}).Unscoped().Select("phones").
			Where("id = ?", c.ID).Limit(1).Find(&stored).Error; err != nil {
			return err
		}
	}
	c.Phones = settlePhones(c.Phones, stored.Phones, region)
	return nil
}
