package carddav

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"meerkat/models"
	"net/http"
	"strings"

	"github.com/emersion/go-vcard"
	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/carddav"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Group cards. A client may keep groups of contacts in the address book: Apple
// Contacts stores each of its lists as a card with X-ADDRESSBOOKSERVER-KIND:group
// and one X-ADDRESSBOOKSERVER-MEMBER per contact, a vCard 4.0 client as KIND:group
// with MEMBER. Such a card is no contact. It is kept as it came and handed back,
// so that the client keeps its groups and every device of the user sees them, and
// it never shows among the contacts.

// findGroup finds the group card stored under a resource name.
func findGroup(db *gorm.DB, userID uint, name string) (models.CardDAVGroup, error) {
	var group models.CardDAVGroup
	err := db.Where("user_id = ? AND name = ?", userID, name).First(&group).Error
	return group, err
}

// groups are the user's group cards, in the order they were made.
func (b *Backend) groups(ctx context.Context, userID uint) ([]models.CardDAVGroup, error) {
	var groups []models.CardDAVGroup
	err := b.getDB(ctx).Where("user_id = ?", userID).Order("id").Find(&groups).Error
	return groups, err
}

func (b *Backend) groupToAddressObject(ctx context.Context, group *models.CardDAVGroup) (*carddav.AddressObject, error) {
	card, err := vcard.NewDecoder(strings.NewReader(group.Card)).Decode()
	if err != nil {
		return nil, fmt.Errorf("stored group card %d: %w", group.ID, err)
	}
	// go-webdav encodes the card, and the decoder took the quotes off
	QuoteParams(card)
	return &carddav.AddressObject{
		Path:    "/carddav/addressbooks/" + b.getUsername(ctx) + "/contacts/" + group.Name + ".vcf",
		ModTime: group.UpdatedAt,
		ETag:    group.ETag,
		Card:    card,
	}, nil
}

// putGroup stores a group card under the name the client gave it.
func (b *Backend) putGroup(ctx context.Context, userID uint, name string, card vcard.Card, opts *carddav.PutAddressObjectOptions) (*carddav.AddressObject, error) {
	db := b.getDB(ctx)
	if name == "" {
		name = strings.TrimSpace(card.Value(vcard.FieldUID))
	}
	if name == "" {
		name = uuid.New().String()
	}

	// The name is a contact's: a resource does not turn from a contact into a group.
	if _, err := findByResourceName(db, userID, name); err == nil {
		return nil, carddav.NewPreconditionError(carddav.PreconditionNoUIDConflict)
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	group, err := findGroup(db, userID, name)
	isNew := errors.Is(err, gorm.ErrRecordNotFound)
	if err != nil && !isNew {
		return nil, err
	}
	if opts != nil {
		if err := checkConditions(opts, isNew, group.ETag); err != nil {
			return nil, err
		}
	}

	var text bytes.Buffer
	if err := EncodeCard(&text, card); err != nil {
		return nil, err
	}
	group.UserID, group.Name, group.Card = userID, name, text.String()
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&group).Error; err != nil {
			return err
		}
		group.ETag = fmt.Sprintf("g-%d-%d", group.ID, group.UpdatedAt.UnixNano())
		return tx.Model(&group).UpdateColumn("etag", group.ETag).Error
	})
	if err != nil {
		return nil, err
	}
	if replaced, ok := ctx.Value(putReplacedKey).(*bool); ok {
		*replaced = !isNew
	}
	return b.groupToAddressObject(ctx, &group)
}

// checkConditions applies a PUT's If-Match and If-None-Match (RFC 7232) to a
// resource that is new or has the given ETag.
func checkConditions(opts *carddav.PutAddressObjectOptions, isNew bool, etag string) error {
	if isNew && opts.IfMatch.IsSet() {
		return webdav.NewHTTPError(http.StatusPreconditionFailed, fmt.Errorf("resource does not exist"))
	}
	if !isNew && opts.IfMatch.IsSet() && !opts.IfMatch.IsWildcard() {
		if matched, err := opts.IfMatch.MatchETag(etag); err != nil || !matched {
			return webdav.NewHTTPError(http.StatusPreconditionFailed, fmt.Errorf("ETag mismatch: resource has been modified"))
		}
	}
	if !isNew && opts.IfNoneMatch.IsSet() {
		if matched, _ := opts.IfNoneMatch.MatchETag(etag); matched || opts.IfNoneMatch.IsWildcard() {
			return webdav.NewHTTPError(http.StatusPreconditionFailed, fmt.Errorf("resource already exists"))
		}
	}
	return nil
}

// deleteGroup removes the group card under the name, and says whether there was one.
func (b *Backend) deleteGroup(ctx context.Context, userID uint, name string) (bool, error) {
	db := b.getDB(ctx)
	group, err := findGroup(db, userID, name)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if ifMatch, _ := ctx.Value(deleteIfMatchKey).(webdav.ConditionalMatch); ifMatch.IsSet() && !ifMatch.IsWildcard() {
		if matched, err := ifMatch.MatchETag(group.ETag); err != nil || !matched {
			return true, webdav.NewHTTPError(http.StatusPreconditionFailed, fmt.Errorf("ETag mismatch: resource has been modified"))
		}
	}
	return true, db.Delete(&group).Error
}
