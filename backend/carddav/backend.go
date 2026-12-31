package carddav

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"meerkat/logger"
	"meerkat/middleware"
	"meerkat/models"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	"github.com/emersion/go-vcard"
	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/carddav"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// contextKey is a custom type for context keys to avoid collisions
type contextKey string

const (
	userIDKey   contextKey = "userID"
	usernameKey contextKey = "username"
	dbKey       contextKey = "db"
	photoDir    contextKey = "photoDir"
	// circleFilterKey holds the request's *lazyCircleFilter
	circleFilterKey contextKey = "circleFilter"
	// typedPhonesKey holds the request's *lazyTypedPhones
	typedPhonesKey contextKey = "typedPhones"
	// putReplacedKey holds a *bool that PutAddressObject sets when it replaced a contact
	putReplacedKey contextKey = "putReplaced"
	// deleteIfMatchKey holds the If-Match header of a DELETE, which go-webdav
	// does not hand to DeleteAddressObject
	deleteIfMatchKey contextKey = "deleteIfMatch"
)

// Backend implements the carddav.Backend interface
type Backend struct {
	db       *gorm.DB
	photoDir string
}

// NewBackend creates a new CardDAV backend
func NewBackend(db *gorm.DB, photoDir string) *Backend {
	return &Backend{
		db:       db,
		photoDir: photoDir,
	}
}

// ContextWithUser adds user info to context for the backend
func ContextWithUser(ctx context.Context, userID uint, username string, db *gorm.DB, photoDirPath string) context.Context {
	ctx = context.WithValue(ctx, userIDKey, userID)
	ctx = context.WithValue(ctx, usernameKey, username)
	ctx = context.WithValue(ctx, dbKey, db)
	ctx = context.WithValue(ctx, photoDir, photoDirPath)
	return ctx
}

func (b *Backend) getUserID(ctx context.Context) (uint, error) {
	userID, ok := ctx.Value(userIDKey).(uint)
	if !ok {
		return 0, fmt.Errorf("user not authenticated")
	}
	return userID, nil
}

func (b *Backend) getUsername(ctx context.Context) string {
	username, _ := ctx.Value(usernameKey).(string)
	return username
}

func (b *Backend) getDB(ctx context.Context) *gorm.DB {
	if db, ok := ctx.Value(dbKey).(*gorm.DB); ok {
		return db
	}
	return b.db
}

func (b *Backend) getPhotoDir(ctx context.Context) string {
	if dir, ok := ctx.Value(photoDir).(string); ok {
		return dir
	}
	return b.photoDir
}

// CurrentUserPrincipal returns the current user's principal URL
func (b *Backend) CurrentUserPrincipal(ctx context.Context) (string, error) {
	username := b.getUsername(ctx)
	if username == "" {
		return "", fmt.Errorf("user not authenticated")
	}
	return "/carddav/principals/" + username + "/", nil
}

// AddressBookHomeSetPath returns the path to the address book home set
func (b *Backend) AddressBookHomeSetPath(ctx context.Context) (string, error) {
	username := b.getUsername(ctx)
	if username == "" {
		return "", fmt.Errorf("user not authenticated")
	}
	return "/carddav/addressbooks/" + username + "/", nil
}

// ListAddressBooks returns the list of address books for the current user
func (b *Backend) ListAddressBooks(ctx context.Context) ([]carddav.AddressBook, error) {
	username := b.getUsername(ctx)
	if username == "" {
		return nil, fmt.Errorf("user not authenticated")
	}

	return []carddav.AddressBook{
		{
			Path:        "/carddav/addressbooks/" + username + "/contacts/",
			Name:        "Contacts",
			Description: "Meerkat CRM Contacts",
			SupportedAddressData: []carddav.AddressDataType{
				{ContentType: "text/vcard", Version: "3.0"},
			},
			MaxResourceSize: middleware.DefaultMaxBodySize,
		},
	}, nil
}

// GetAddressBook returns a specific address book
func (b *Backend) GetAddressBook(ctx context.Context, urlPath string) (*carddav.AddressBook, error) {
	username := b.getUsername(ctx)
	if username == "" {
		return nil, fmt.Errorf("user not authenticated")
	}

	expectedPath := "/carddav/addressbooks/" + username + "/contacts/"
	if urlPath != expectedPath && urlPath+"/" != expectedPath {
		return nil, fmt.Errorf("address book not found")
	}

	return &carddav.AddressBook{
		Path:        expectedPath,
		Name:        "Contacts",
		Description: "Meerkat CRM Contacts",
		SupportedAddressData: []carddav.AddressDataType{
			{ContentType: "text/vcard", Version: "3.0"},
		},
		MaxResourceSize: middleware.DefaultMaxBodySize,
	}, nil
}

// ownAddressBook is the caller's one address book collection, without a
// trailing slash.
func (b *Backend) ownAddressBook(ctx context.Context) string {
	return "/carddav/addressbooks/" + b.getUsername(ctx) + "/contacts"
}

// requireOwnAddressBook answers 404 unless urlPath is the caller's own address
// book. Every query is scoped to the caller anyway; this keeps a request under
// another user's path from quietly landing in the caller's own address book.
func (b *Backend) requireOwnAddressBook(ctx context.Context, urlPath string) error {
	if b.getUsername(ctx) == "" || path.Clean(urlPath) != b.ownAddressBook(ctx) {
		return webdav.NewHTTPError(http.StatusNotFound, fmt.Errorf("address book not found"))
	}
	return nil
}

// requireOwnAddressObject answers 404 unless urlPath names an object directly
// inside the caller's own address book.
func (b *Backend) requireOwnAddressObject(ctx context.Context, urlPath string) error {
	if b.getUsername(ctx) == "" || path.Dir(path.Clean(urlPath)) != b.ownAddressBook(ctx) {
		return webdav.NewHTTPError(http.StatusNotFound, fmt.Errorf("contact not found"))
	}
	return nil
}

// CreateAddressBook creates a new address book (not supported - single address book per user)
func (b *Backend) CreateAddressBook(ctx context.Context, addressBook *carddav.AddressBook) error {
	return webdav.NewHTTPError(http.StatusForbidden, fmt.Errorf("creating address books is not supported"))
}

// DeleteAddressBook deletes an address book (not supported)
func (b *Backend) DeleteAddressBook(ctx context.Context, urlPath string) error {
	return webdav.NewHTTPError(http.StatusForbidden, fmt.Errorf("deleting address books is not supported"))
}

// GetAddressObject returns a single address object (contact)
func (b *Backend) GetAddressObject(ctx context.Context, urlPath string, req *carddav.AddressDataRequest) (*carddav.AddressObject, error) {
	userID, err := b.getUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := b.requireOwnAddressObject(ctx, urlPath); err != nil {
		return nil, err
	}

	// Extract UID from path (e.g., /carddav/addressbooks/user/contacts/uid.vcf)
	uid := extractUIDFromPath(urlPath)
	if uid == "" {
		return nil, fmt.Errorf("invalid path")
	}

	db := b.getDB(ctx)

	if group, err := findGroup(db, userID, uid); err == nil {
		return b.groupToAddressObject(ctx, &group)
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	// By the resource's name first, then by ID
	contact, err := findByResourceName(db, userID, uid)
	if err == gorm.ErrRecordNotFound {
		// Paths from before contacts had a vCard UID used the numeric ID. The whole
		// name must be a number: "42f1e0c2-…" is a UID, not contact 42.
		if id, parseErr := strconv.ParseUint(uid, 10, 64); parseErr == nil {
			err = db.Where("user_id = ? AND id = ?", userID, id).First(&contact).Error
		}
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, webdav.NewHTTPError(http.StatusNotFound, fmt.Errorf("contact not found"))
	}
	if err != nil {
		return nil, err
	}

	filter, err := b.getCircleFilter(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !filter.matches(&contact) {
		return nil, webdav.NewHTTPError(http.StatusNotFound, fmt.Errorf("contact not found"))
	}

	return b.contactToAddressObject(ctx, &contact), nil
}

// ListAddressObjects returns all address objects in an address book
func (b *Backend) ListAddressObjects(ctx context.Context, urlPath string, req *carddav.AddressDataRequest) ([]carddav.AddressObject, error) {
	userID, err := b.getUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := b.requireOwnAddressBook(ctx, urlPath); err != nil {
		return nil, err
	}

	contacts, err := b.offeredContacts(ctx, userID)
	if err != nil {
		return nil, err
	}
	objects := make([]carddav.AddressObject, 0, len(contacts))
	for _, contact := range contacts {
		objects = append(objects, *b.contactToAddressObject(ctx, &contact))
	}
	groups, err := b.groups(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, group := range groups {
		object, err := b.groupToAddressObject(ctx, &group)
		if err != nil {
			logger.Warn().Err(err).Msg("CardDAV: a group card is left out of the address book")
			continue
		}
		objects = append(objects, *object)
	}
	return objects, nil
}

// offeredContacts are the user's contacts that the address book hands out.
func (b *Backend) offeredContacts(ctx context.Context, userID uint) ([]models.Contact, error) {
	var contacts []models.Contact
	if err := b.getDB(ctx).Where("user_id = ?", userID).Order("id").Find(&contacts).Error; err != nil {
		return nil, err
	}
	filter, err := b.getCircleFilter(ctx, userID)
	if err != nil {
		return nil, err
	}
	offered := contacts[:0]
	for _, contact := range contacts {
		if filter.matches(&contact) {
			offered = append(offered, contact)
		}
	}
	return offered, nil
}

// findByResourceName finds the contact that a CardDAV path names: the one a
// client stored under this name (VCardExtra.Href), else the one whose vCard UID
// it is. A contact stored under another name is not found by its UID, so that
// every contact has one path.
//
// The UID is looked up first, since it has an index and nearly every contact is
// stored under its UID: a multiget asks once per card. Only a name that is no
// contact's UID is looked for among the stored names, and only in the rows that
// have one.
func findByResourceName(db *gorm.DB, userID uint, name string) (models.Contact, error) {
	var contact models.Contact
	err := db.Where("user_id = ? AND vcard_uid = ?", userID, name).First(&contact).Error
	if err == nil && ResourceName(&contact) == name {
		return contact, nil
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return models.Contact{}, err
	}
	contact = models.Contact{}
	err = db.Where("user_id = ? AND vcard_extra LIKE ?", userID, `%"href"%`).
		Where("CASE WHEN json_valid(vcard_extra) THEN json_extract(vcard_extra, '$.href') END = ?", name).
		First(&contact).Error
	return contact, err
}

// QueryAddressObjects handles REPORT queries
func (b *Backend) QueryAddressObjects(ctx context.Context, urlPath string, query *carddav.AddressBookQuery) ([]carddav.AddressObject, error) {
	objects, err := b.ListAddressObjects(ctx, urlPath, &query.DataRequest)
	if err != nil {
		return nil, err
	}
	if len(query.PropFilters) == 0 {
		// A query without a condition asks for every card. go-webdav tests "any
		// of" by default, which no card passes when there is nothing to test.
		all := *query
		all.FilterTest = carddav.FilterAllOf
		query = &all
	}

	return filterAddressObjects(query, objects)
}

// PutAddressObject creates or updates an address object
func (b *Backend) PutAddressObject(ctx context.Context, urlPath string, card vcard.Card, opts *carddav.PutAddressObjectOptions) (*carddav.AddressObject, error) {
	userID, err := b.getUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err := b.requireOwnAddressObject(ctx, urlPath); err != nil {
		return nil, err
	}

	db := b.getDB(ctx)
	name := extractUIDFromPath(urlPath)
	cardUID := strings.TrimSpace(card.Value(vcard.FieldUID))

	// A group of contacts is no contact: see groups.go.
	if IsGroupCard(card) {
		return b.putGroup(ctx, userID, name, card, opts)
	}
	if _, err := findGroup(db, userID, name); err == nil {
		return nil, carddav.NewPreconditionError(carddav.PreconditionNoUIDConflict)
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	// The path names the resource. Most clients name it after the card's UID,
	// but they need not (RFC 6352, section 5.1): one that does not must find its
	// card again under the name it chose, which is then kept with the contact.
	uid := name
	if uid == "" {
		uid = cardUID
	}

	var contact models.Contact
	isNew := false

	// Try to find existing contact
	if uid != "" {
		contact, err = findByResourceName(db, userID, uid)
		if err == gorm.ErrRecordNotFound {
			isNew = true
		} else if err != nil {
			return nil, err
		}
	} else {
		isNew = true
	}

	// One UID, one resource (RFC 6352, section 6.3.2.1): a card whose UID is that
	// of a contact stored under another name is refused, and so is a new UID for
	// a contact that has one.
	if cardUID != "" && (isNew || cardUID != contact.VCardUID) {
		var taken int64
		if err := db.Model(&models.Contact{}).Where("user_id = ? AND vcard_uid = ?", userID, cardUID).Count(&taken).Error; err != nil {
			return nil, err
		}
		if taken > 0 || !isNew {
			return nil, carddav.NewPreconditionError(carddav.PreconditionNoUIDConflict)
		}
	}

	// A device may still hold a stale copy of a contact that has since left the
	// circle filter. Writing it back would overwrite newer data in Meerkat, so
	// reject it as a conflict; the client re-fetches, gets 404 and drops it.
	// New contacts are always accepted, even when their circles fall outside the
	// filter: they are saved, then drop off the device on its next sync.
	if !isNew {
		filter, err := b.getCircleFilter(ctx, userID)
		if err != nil {
			return nil, err
		}
		if !filter.matches(&contact) {
			return nil, webdav.NewHTTPError(http.StatusPreconditionFailed, fmt.Errorf("contact is not synced to this device"))
		}
	}

	// Conditional writes (RFC 7232): If-Match needs the contact to exist with that ETag,
	// If-None-Match needs it not to exist (a client creating a contact must not overwrite one).
	if opts != nil {
		if isNew && opts.IfMatch.IsSet() {
			return nil, webdav.NewHTTPError(http.StatusPreconditionFailed, fmt.Errorf("resource does not exist"))
		}
		// "If-Match: *" matches any existing contact (RFC 7232). It is checked first because
		// go-webdav's MatchETag answers false for an empty stored ETag before looking at "*".
		if !isNew && opts.IfMatch.IsSet() && !opts.IfMatch.IsWildcard() {
			matched, err := opts.IfMatch.MatchETag(contact.ETag)
			if err != nil || !matched {
				return nil, webdav.NewHTTPError(http.StatusPreconditionFailed, fmt.Errorf("ETag mismatch: resource has been modified"))
			}
		}
		if !isNew && opts.IfNoneMatch.IsSet() {
			if matched, _ := opts.IfNoneMatch.MatchETag(contact.ETag); matched || opts.IfNoneMatch.IsWildcard() {
				return nil, webdav.NewHTTPError(http.StatusPreconditionFailed, fmt.Errorf("resource already exists"))
			}
		}
	}

	// Convert vCard to contact
	before := contact
	updatedContact, photoData, photoMediaType, photoURL := VCardToContact(card, &contact)
	updatedContact.UserID = userID
	if isNew && name != "" && cardUID != "" && name != cardUID {
		setHref(updatedContact, name)
	}

	// Ensure VCardUID is set (RFC 6352 requires every contact to have a UID)
	if updatedContact.VCardUID == "" {
		updatedContact.VCardUID = uid
		if updatedContact.VCardUID == "" {
			updatedContact.VCardUID = card.Value(vcard.FieldUID)
		}
		if updatedContact.VCardUID == "" {
			// Generate a new UUID if none provided
			updatedContact.VCardUID = uuid.New().String()
		}
	}

	// Handle photo if provided (embedded base64)
	oldPhoto, oldThumbnail := updatedContact.Photo, updatedContact.PhotoThumbnailFile
	served := ""
	if len(photoData) > 0 {
		served, _ = readContactPhoto(&before, b.getPhotoDir(ctx))
	}
	// A picture sent back byte for byte as served is kept, not encoded again.
	if len(photoData) > 0 && base64.StdEncoding.EncodeToString(photoData) != served {
		photoPath, thumbnailPath, err := SaveContactPhoto(photoData, photoMediaType, b.getPhotoDir(ctx))
		if err != nil {
			logger.Warn().
				Err(err).
				Str("vcard_uid", updatedContact.VCardUID).
				Str("media_type", photoMediaType).
				Int("photo_size", len(photoData)).
				Msg("CardDAV: failed to save contact photo")
		} else {
			updatedContact.Photo = photoPath
			updatedContact.PhotoThumbnailFile = thumbnailPath
			updatedContact.LegacyThumbnail = "" // the old picture's copy must not outlive it
		}
	} else if photoURL != "" {
		// Handle URL-based photo - fetch and save
		fetchedData, fetchedMediaType, err := fetchPhoto(ctx, photoURL)
		if err != nil {
			logger.Warn().
				Err(err).
				Str("vcard_uid", updatedContact.VCardUID).
				Str("photo_url", photoURL).
				Msg("CardDAV: failed to fetch photo from URL")
		} else if len(fetchedData) > 0 {
			photoPath, thumbnailPath, err := SaveContactPhoto(fetchedData, fetchedMediaType, b.getPhotoDir(ctx))
			if err != nil {
				logger.Warn().
					Err(err).
					Str("vcard_uid", updatedContact.VCardUID).
					Str("photo_url", photoURL).
					Msg("CardDAV: failed to save fetched photo")
			} else if samePhotoFile(b.getPhotoDir(ctx), oldPhoto, photoPath) {
				// The linked picture is the one already stored.
				RemoveContactPhotoFile(b.getPhotoDir(ctx), photoPath, thumbnailPath)
			} else {
				updatedContact.Photo = photoPath
				updatedContact.PhotoThumbnailFile = thumbnailPath
				updatedContact.LegacyThumbnail = ""
			}
		}
	}

	// A device writing back what it was given is no change: saving it would move
	// updated_at and the ETag. A new picture is a change: nothing to compare, and a
	// failing compare would leave its files behind.
	if !isNew && contact.ETag != "" && updatedContact.Photo == oldPhoto {
		same, err := sameContact(db, before, *updatedContact)
		if err != nil {
			return nil, err
		}
		if same {
			if replaced, ok := ctx.Value(putReplacedKey).(*bool); ok {
				*replaced = true
			}
			return b.contactToAddressObject(ctx, &before), nil
		}
	}

	// Save contact
	updatedContact.RevertStaleEmployment = true
	if isNew {
		if err := models.ReleaseDeletedVCardUID(db, userID, updatedContact.VCardUID); err != nil {
			return nil, err
		}
	}
	if err := db.Scopes(models.OmitImmichLink).Save(updatedContact).Error; err != nil {
		if updatedContact.Photo != oldPhoto {
			RemoveContactPhotoFile(b.getPhotoDir(ctx), updatedContact.Photo, updatedContact.PhotoThumbnailFile)
		}
		return nil, err
	}
	if updatedContact.Photo != oldPhoto {
		// The new picture is stored: the old picture's files are unused now.
		RemoveContactPhotoFile(b.getPhotoDir(ctx), oldPhoto, oldThumbnail)
	}

	if replaced, ok := ctx.Value(putReplacedKey).(*bool); ok {
		*replaced = !isNew
	}
	return b.contactToAddressObject(ctx, updatedContact), nil
}

// fetchPhoto is replaced by tests, which cannot reach a local server past the guard.
var fetchPhoto = FetchPhotoFromURL

// samePhotoFile reports whether two stored pictures hold the same bytes.
func samePhotoFile(dir, a, b string) bool {
	if a == "" {
		return false
	}
	first, errFirst := os.ReadFile(filepath.Join(dir, a))
	second, errSecond := os.ReadFile(filepath.Join(dir, b))
	return errFirst == nil && errSecond == nil && bytes.Equal(first, second)
}

// sameContact reports whether saving after would store what before already holds.
// Any difference it cannot rule out counts as a change.
func sameContact(db *gorm.DB, before, after models.Contact) (bool, error) {
	// What a save derives (the primary scalars).
	if err := after.BeforeSave(db); err != nil {
		return false, err
	}
	// The card says nothing about the difference between no list and an empty one.
	for _, c := range []*models.Contact{&before, &after} {
		c.Emails = nilIfEmpty(c.Emails)
		c.Phones = nilIfEmpty(c.Phones)
		c.Addresses = nilIfEmpty(c.Addresses)
		c.URLs = nilIfEmpty(c.URLs)
		c.IMPPs = nilIfEmpty(c.IMPPs)
		c.SocialProfiles = nilIfEmpty(c.SocialProfiles)
		c.Circles = nilIfEmpty(c.Circles)
	}
	return reflect.DeepEqual(before, after), nil
}

func nilIfEmpty[T any](s []T) []T {
	if len(s) == 0 {
		return nil
	}
	return s
}

// DeleteAddressObject deletes an address object (soft delete)
func (b *Backend) DeleteAddressObject(ctx context.Context, urlPath string) error {
	userID, err := b.getUserID(ctx)
	if err != nil {
		return err
	}
	if err := b.requireOwnAddressObject(ctx, urlPath); err != nil {
		return err
	}

	uid := extractUIDFromPath(urlPath)
	if uid == "" {
		return fmt.Errorf("invalid path")
	}

	db := b.getDB(ctx)

	if wasGroup, err := b.deleteGroup(ctx, userID, uid); wasGroup || err != nil {
		return err
	}

	// Only by vCard UID. Reads still accept the legacy numeric-ID path, but a
	// delete must never guess: a client whose UID happens to be the number 42
	// would otherwise delete contact 42. A device holding a legacy path gets a
	// 404 and picks up the UID-based path on its next sync.
	contact, err := findByResourceName(db, userID, uid)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return webdav.NewHTTPError(http.StatusNotFound, fmt.Errorf("contact not found"))
	}
	if err != nil {
		return err
	}

	// A device may still hold a contact that has since left the circle filter.
	// Deleting it there must not delete a contact the device can no longer see.
	filter, err := b.getCircleFilter(ctx, userID)
	if err != nil {
		return err
	}
	if !filter.matches(&contact) {
		return webdav.NewHTTPError(http.StatusNotFound, fmt.Errorf("contact not found"))
	}

	// Conditional delete (RFC 7232): a client that deletes the card it last saw
	// must not delete one that has changed since.
	if ifMatch, _ := ctx.Value(deleteIfMatchKey).(webdav.ConditionalMatch); ifMatch.IsSet() && !ifMatch.IsWildcard() {
		if matched, err := ifMatch.MatchETag(contact.ETag); err != nil || !matched {
			return webdav.NewHTTPError(http.StatusPreconditionFailed, fmt.Errorf("ETag mismatch: resource has been modified"))
		}
	}

	// To the trash: the photo file stays until the contact is purged from there.
	return db.Transaction(func(tx *gorm.DB) error {
		return models.DeleteContactCascade(tx, userID, contact.ID)
	})
}

// circleFilter is the user's choice of which contacts CardDAV clients see: those of
// some circles, and with or without the deceased.
type circleFilter struct {
	mode         string
	circles      []string
	hideDeceased bool
}

func (f *circleFilter) matches(contact *models.Contact) bool {
	if f.hideDeceased && contact.IsDeceased {
		return false
	}
	return models.CircleFilterMatches(f.mode, f.circles, contact.Circles)
}

// loadCircleFilter reads the user's CardDAV circle filter settings
func loadCircleFilter(db *gorm.DB, userID uint) (*circleFilter, error) {
	var user models.User
	if err := db.Select("id", "carddav_circle_mode", "carddav_circles", "carddav_hide_deceased").First(&user, userID).Error; err != nil {
		return nil, err
	}
	return &circleFilter{mode: user.CardDAVCircleMode, circles: user.CardDAVCircles, hideDeceased: user.CardDAVHideDeceased}, nil
}

// getCircleFilter returns the filter cached for this request, loading it on first
// use so a multiget does not re-read it per contact. Without a request cache (as
// when the backend is called directly) it loads the filter each time.
func (b *Backend) getCircleFilter(ctx context.Context, userID uint) (*circleFilter, error) {
	if lazy, ok := ctx.Value(circleFilterKey).(*lazyCircleFilter); ok {
		lazy.once.Do(func() {
			lazy.filter, lazy.err = loadCircleFilter(b.getDB(ctx), userID)
		})
		return lazy.filter, lazy.err
	}
	return loadCircleFilter(b.getDB(ctx), userID)
}

// syncsTypedPhones is SyncsTypedPhones, read once per request: a listing builds every card.
func (b *Backend) syncsTypedPhones(ctx context.Context, userID uint) bool {
	if lazy, ok := ctx.Value(typedPhonesKey).(*lazyTypedPhones); ok {
		lazy.once.Do(func() { lazy.typed = SyncsTypedPhones(b.getDB(ctx), userID) })
		return lazy.typed
	}
	return SyncsTypedPhones(b.getDB(ctx), userID)
}

// contactToAddressObject converts a Contact to a CardDAV AddressObject
func (b *Backend) contactToAddressObject(ctx context.Context, contact *models.Contact) *carddav.AddressObject {
	username := b.getUsername(ctx)
	photoDir := b.getPhotoDir(ctx)

	// The resource's name: the one a client gave it, else the UID
	uid := ResourceName(contact)

	// Generate vCard
	card := SyncCard(contact, photoDir, b.syncsTypedPhones(ctx, contact.UserID))

	return &carddav.AddressObject{
		Path:    "/carddav/addressbooks/" + username + "/contacts/" + uid + ".vcf",
		ModTime: contact.UpdatedAt,
		ETag:    contact.ETag,
		Card:    card,
	}
}

// extractUIDFromPath extracts the UID from a CardDAV path
// e.g., /carddav/addressbooks/user/contacts/uid.vcf -> uid
func extractUIDFromPath(urlPath string) string {
	// Get the last path component
	base := path.Base(urlPath)

	// Remove .vcf extension if present
	base = strings.TrimSuffix(base, ".vcf")

	// Reserved path components that are not UIDs
	reserved := map[string]bool{
		"":             true,
		".":            true,
		"carddav":      true,
		"addressbooks": true,
		"principals":   true,
		"contacts":     true,
	}

	if reserved[base] {
		return ""
	}

	return base
}
