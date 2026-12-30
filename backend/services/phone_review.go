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
	ContactID       uint     `json:"contact_id"`
	Firstname       string   `json:"firstname"`
	Lastname        string   `json:"lastname"`
	Typed           string   `json:"typed"`
	Value           string   `json:"value"`
	Type            string   `json:"type"`
	Proposed        string   `json:"proposed"`
	ProposedType    string   `json:"proposed_type"`
	DuplicateLabels []string `json:"duplicate_labels" nullable:"false" doc:"Labels of the contact's other entries with the proposed number, \"\" for none"`
}

// PhoneDecision names the entry a decision is about and the proposal the user saw.
type PhoneDecision struct {
	ContactID uint   `json:"contact_id" minimum:"1"`
	Value     string `json:"value"`
	Type      string `json:"type" required:"false"`
	Proposed  string `json:"proposed"`
}

// PhoneAcceptance is a decision to convert the entry, or to settle a duplicate.
type PhoneAcceptance struct {
	PhoneDecision
	DuplicateLabels []string `json:"duplicate_labels" required:"false" nullable:"false" doc:"As listed"`
	NewType         *string  `json:"new_type,omitempty" required:"false" nullable:"true" maxLength:"30" doc:"Label after accepting; left out, the proposed one; \"\" for none"`
	KeepBoth        bool     `json:"keep_both" required:"false"`
}

var (
	ErrNoPhoneReview      = errors.New("no such number to review")
	ErrPhoneReviewChanged = errors.New("the number to review has changed since it was listed")
)

// underReview tells whether entry i waits for a decision, and what is offered for it.
// country is that of a proposed conversion, "" when the entry is converted already.
func underReview(phones []models.ContactPhone, i int, region string) (item PhoneReview, country string, ok bool) {
	p := phones[i]
	item = PhoneReview{Typed: p.Typed, Value: p.Value, Type: p.Type, DuplicateLabels: []string{}}
	e164, label, country := models.Proposal(p, region)
	switch {
	case e164 != "":
		item.Proposed, item.ProposedType = e164, cmp.Or(label, p.Type)
	// Two converted entries, two labels: listed once, at the later one.
	case p.Region != "" && !p.Kept && slices.ContainsFunc(phones[:i], func(o models.ContactPhone) bool {
		return o.Value == p.Value && !o.Kept && !strings.EqualFold(o.Type, p.Type)
	}):
		item.Proposed, item.ProposedType = p.Value, p.Type
	default:
		return item, "", false
	}
	// The limit of new_type; labels read from cards or files can be longer.
	if r := []rune(item.ProposedType); len(r) > 30 {
		item.ProposedType = string(r[:30])
	}
	for j, o := range phones {
		if j != i && o.Value == item.Proposed && mergeable(o, item.ProposedType) {
			item.DuplicateLabels = append(item.DuplicateLabels, o.Type)
		}
	}
	return item, country, true
}

// mergeable tells whether accepting may merge another entry of the number into one
// labelled label: an entry the user chose to keep apart only under that very label.
func mergeable(o models.ContactPhone, label string) bool {
	return !o.Kept || strings.EqualFold(o.Type, label)
}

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
		for i := range c.Phones {
			if item, _, ok := underReview(c.Phones, i, region); ok {
				item.ContactID, item.Firstname, item.Lastname = c.ID, c.Firstname, c.Lastname
				items = append(items, item)
			}
		}
	}
	return items, nil
}

// reviewed is a contact and the entry of it a decision is about.
type reviewed struct {
	contact models.Contact
	index   int
	item    PhoneReview
	country string
}

// pending finds the entry under review a decision is about, and checks that what is
// offered for it is still what the user saw.
func pending(db *gorm.DB, userID uint, d PhoneDecision) (r reviewed, err error) {
	if err := db.Where("user_id = ?", userID).First(&r.contact, d.ContactID).Error; err != nil {
		return r, err
	}
	region, err := models.DefaultRegion(db, userID)
	if err != nil {
		return r, err
	}
	for i, p := range r.contact.Phones {
		if p.Value != d.Value || p.Type != d.Type {
			continue
		}
		if item, country, ok := underReview(r.contact.Phones, i, region); ok {
			r.index, r.item, r.country = i, item, country
			if item.Proposed != d.Proposed {
				return r, ErrPhoneReviewChanged
			}
			return r, nil
		}
	}
	return r, ErrNoPhoneReview
}

func sorted(labels []string) []string { return slices.Sorted(slices.Values(labels)) }

// AcceptPhoneReview converts the entry and returns the saved contact. The number written
// is computed again, never taken from the request, which only has to match it.
func AcceptPhoneReview(db *gorm.DB, userID uint, a PhoneAcceptance) (models.Contact, error) {
	var saved models.Contact
	err := db.Transaction(func(tx *gorm.DB) error {
		r, err := pending(tx, userID, a.PhoneDecision)
		if err != nil {
			return err
		}
		// Without keep_both the other entries are removed: only ones the user was shown.
		if !slices.Equal(sorted(r.item.DuplicateLabels), sorted(a.DuplicateLabels)) {
			return ErrPhoneReviewChanged
		}
		c, i := r.contact, r.index
		chosen := c.Phones[i]
		if r.country != "" {
			chosen.Value, chosen.Region, chosen.Issue = r.item.Proposed, r.country, ""
		}
		duplicate := len(r.item.DuplicateLabels) > 0
		chosen.Type, chosen.Kept = r.item.ProposedType, a.KeepBoth && duplicate
		if a.NewType != nil {
			chosen.Type = *a.NewType
		}
		next := make([]models.ContactPhone, 0, len(c.Phones))
		at := -1 // the merged entry takes the first place, so the primary number stays
		for j, o := range c.Phones {
			same := j == i || o.Value == chosen.Value && mergeable(o, chosen.Type)
			switch {
			case !same:
				next = append(next, o)
			case a.KeepBoth:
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
				chosen.Kept = chosen.Kept || j != i && o.Kept
				if j != i && phone.HasPlus(o.Typed) && !phone.HasPlus(chosen.Typed) {
					chosen.Typed = o.Typed
				}
			}
		}
		if at >= 0 {
			next[at] = chosen
		}
		c.Phones = next
		if err := tx.Scopes(models.OmitImmichLink).Save(&c).Error; err != nil {
			return err
		}
		saved = c
		return nil
	})
	return saved, err
}

// RejectPhoneReview remembers the country whose proposal was turned down.
func RejectPhoneReview(db *gorm.DB, userID uint, d PhoneDecision) error {
	return db.Transaction(func(tx *gorm.DB) error {
		r, err := pending(tx, userID, d)
		if err != nil {
			return err
		}
		// A converted duplicate has no proposal to turn down.
		if r.country == "" {
			return ErrNoPhoneReview
		}
		p := &r.contact.Phones[r.index]
		p.Rejected = models.JoinRejected(p.Rejected, r.country)
		raw, err := json.Marshal(r.contact.Phones)
		if err != nil {
			return err
		}
		return tx.Model(&models.Contact{}).Where("id = ?", r.contact.ID).UpdateColumn("phones", string(raw)).Error
	})
}
