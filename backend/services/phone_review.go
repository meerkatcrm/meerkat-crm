package services

import (
	"cmp"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"meerkat/models"
	"meerkat/phone"

	"gorm.io/gorm"
)

// PhoneReview is one number that waits for the user's decision.
type PhoneReview struct {
	ContactID     uint   `json:"contact_id"`
	Firstname     string `json:"firstname"`
	Lastname      string `json:"lastname"`
	Typed         string `json:"typed"`
	Value         string `json:"value"`
	Type          string `json:"type"`
	Proposed      string `json:"proposed"`
	ProposedType  string `json:"proposed_type"`
	DuplicateType string `json:"duplicate_type" doc:"Label of another entry with the proposed number, if it differs or would merge"`
}

var ErrNoPhoneReview = errors.New("no such number to review")

// ponytail: reads every contact on each call; store a pending flag if lists get large.
func PhoneReviews(db *gorm.DB, userID uint) ([]PhoneReview, error) {
	region, err := models.DefaultRegion(db, userID)
	if err != nil {
		return nil, err
	}
	var contacts []models.Contact
	if err := db.Select("id", "firstname", "lastname", "phones").Where("user_id = ?", userID).
		Order("id").Find(&contacts).Error; err != nil {
		return nil, err
	}
	items := []PhoneReview{}
	for _, c := range contacts {
		for i, p := range c.Phones {
			item := PhoneReview{ContactID: c.ID, Firstname: c.Firstname, Lastname: c.Lastname,
				Typed: p.Typed, Value: p.Value, Type: p.Type}
			if e164, label, _ := models.Proposal(p, region); e164 != "" {
				item.Proposed, item.ProposedType = e164, cmp.Or(label, p.Type)
				for j, o := range c.Phones {
					if j != i && o.Value == e164 {
						item.DuplicateType = o.Type
					}
				}
			} else if p.Region != "" && !p.Kept {
				// Two converted entries, two labels: listed once, at the later one.
				j := slices.IndexFunc(c.Phones[:i], func(o models.ContactPhone) bool {
					return o.Value == p.Value && !o.Kept && !strings.EqualFold(o.Type, p.Type)
				})
				if j < 0 {
					continue
				}
				item.Proposed, item.ProposedType, item.DuplicateType = p.Value, p.Type, c.Phones[j].Type
			} else {
				continue
			}
			items = append(items, item)
		}
	}
	return items, nil
}

// pending loads the contact and the index of the entry a decision is about.
func pending(db *gorm.DB, userID, contactID uint, value, kind string) (models.Contact, int, error) {
	var c models.Contact
	if err := db.Where("user_id = ?", userID).First(&c, contactID).Error; err != nil {
		return c, -1, err
	}
	// The last one, so that of two identical converted entries the listed one is taken.
	for i := len(c.Phones) - 1; i >= 0; i-- {
		if c.Phones[i].Value == value && c.Phones[i].Type == kind {
			return c, i, nil
		}
	}
	return c, -1, ErrNoPhoneReview
}

// AcceptPhoneReview converts the entry. The proposal is computed again, never taken from
// the request.
func AcceptPhoneReview(db *gorm.DB, userID, contactID uint, value, kind, newKind string, keepBoth bool) error {
	return db.Transaction(func(tx *gorm.DB) error {
		c, i, err := pending(tx, userID, contactID, value, kind)
		if err != nil {
			return err
		}
		region, err := models.DefaultRegion(tx, userID)
		if err != nil {
			return err
		}
		chosen := c.Phones[i]
		e164, label, country := models.Proposal(chosen, region)
		if e164 != "" {
			chosen.Value, chosen.Region, chosen.Issue = e164, country, ""
		}
		duplicate := false
		for j, o := range c.Phones {
			duplicate = duplicate || (j != i && o.Value == chosen.Value)
		}
		// A converted number is under review only as a duplicate.
		if e164 == "" && (chosen.Region == "" || !duplicate) {
			return ErrNoPhoneReview
		}
		// A label left out is not cleared: it may only be in the value being replaced.
		chosen.Type, chosen.Kept = cmp.Or(newKind, label, chosen.Type), keepBoth && duplicate
		next := make([]models.ContactPhone, 0, len(c.Phones))
		at := -1 // the merged entry takes the first place, so the primary number stays
		for j, o := range c.Phones {
			same := j == i || o.Value == chosen.Value
			switch {
			case !same:
				next = append(next, o)
			case keepBoth:
				if j == i {
					o = chosen
				}
				o.Kept = duplicate
				next = append(next, o)
			default:
				if at < 0 {
					at = len(next)
					next = append(next, chosen)
				}
				if j != i && phone.HasPlus(o.Typed) && !phone.HasPlus(chosen.Typed) {
					chosen.Typed = o.Typed
				}
			}
		}
		if at >= 0 {
			next[at] = chosen
		}
		c.Phones = next
		return tx.Scopes(models.OmitImmichLink).Save(&c).Error
	})
}

// RejectPhoneReview remembers the country whose proposal was turned down.
func RejectPhoneReview(db *gorm.DB, userID, contactID uint, value, kind string) error {
	return db.Transaction(func(tx *gorm.DB) error {
		c, i, err := pending(tx, userID, contactID, value, kind)
		if err != nil {
			return err
		}
		region, err := models.DefaultRegion(tx, userID)
		if err != nil {
			return err
		}
		_, _, country := models.Proposal(c.Phones[i], region)
		if country == "" {
			return ErrNoPhoneReview
		}
		c.Phones[i].Rejected = country
		raw, err := json.Marshal(c.Phones)
		if err != nil {
			return err
		}
		return tx.Model(&models.Contact{}).Where("id = ?", c.ID).UpdateColumn("phones", string(raw)).Error
	})
}
