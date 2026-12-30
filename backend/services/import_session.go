package services

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"maps"
	"meerkat/carddav"
	"meerkat/clock"
	"meerkat/config"
	apperrors "meerkat/errors"
	"meerkat/models"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

// sessionExpiry is how long an in-progress import wizard session is kept server-side.
const sessionExpiry = 15 * time.Minute

// A session holds the parsed upload (up to the upload limit, and more once parsed)
// in memory until it expires. One import wizard needs one; these bound what repeated
// uploads can pile up, per user and on the instance.
const (
	maxImportSessionsPerUser = 3
	maxImportSessions        = 50
)

// importSessionData holds the server-side state for an in-progress import wizard.
// Sessions are kept in memory only (not persisted) and are lost on restart.
type importSessionData struct {
	session     models.ImportSession
	rows        [][]string       // CSV rows (nil for VCF imports)
	importType  string           // "csv" or "vcf"
	vcfContacts []VCFContactData // VCF parsed contacts (nil for CSV imports)
	csvContacts []models.Contact // CSV contacts built during preview (nil for VCF imports)
	confirming  bool             // a confirm is writing this session's rows; guarded by the manager's lock
}

// ImportSessionManager owns the lifecycle of in-progress import sessions: creation,
// retrieval/validation, preview generation, confirmation, and expiry. It is the single
// owner of import state so controllers only need to validate input and delegate.
type ImportSessionManager struct {
	mu       sync.RWMutex
	sessions map[string]*importSessionData
	clock    atomic.Pointer[clock.Clock]
}

// ImportSessionNotFound is the message of the error both import session stores (CSV/vCard and
// Monica) give for an unknown session id. The route invariant tests look for it to find the
// routes keyed by a session.
const ImportSessionNotFound = "Import session expired or not found"

// NewImportSessionManager creates an empty session manager.
func NewImportSessionManager() *ImportSessionManager {
	m := &ImportSessionManager{sessions: make(map[string]*importSessionData)}
	m.SetClock(clock.Real())
	return m
}

// SetClock replaces the clock the manager reads for session expiry (set once at startup).
func (m *ImportSessionManager) SetClock(c clock.Clock) { m.clock.Store(&c) }

func (m *ImportSessionManager) now() time.Time { return (*m.clock.Load()).Now() }

// generateSessionID creates a random session ID.
func generateSessionID() string {
	bytes := make([]byte, 16)
	rand.Read(bytes)
	return hex.EncodeToString(bytes)
}

// avoidVCardUIDCollision mints a fresh VCardUID for contact if its current one is
// already taken by another row for this user (soft-deleted tombstone or live
// contact). Called before creating a contact via the "add" action: choosing "add"
// is an explicit request for a separate contact, so it must not collide with the
// unique (user_id, vcard_uid) index the deleted/live row is still holding.
func avoidVCardUIDCollision(tx *gorm.DB, userID uint, contact *models.Contact, log *zerolog.Logger) {
	if contact.VCardUID == "" {
		return
	}
	var collision models.Contact
	if err := tx.Unscoped().
		Where("user_id = ? AND vcard_uid = ?", userID, contact.VCardUID).
		First(&collision).Error; err == nil {
		originalUID := contact.VCardUID
		contact.VCardUID = uuid.New().String()
		log.Debug().
			Str("original_vcard_uid", originalUID).
			Str("new_vcard_uid", contact.VCardUID).
			Uint("held_by_contact_id", collision.ID).
			Bool("held_by_deleted_contact", collision.DeletedAt.Valid).
			Msg("Imported vCard UID already in use, minted a fresh one for the new contact")
	}
}

// CleanupExpired removes expired import sessions. Safe to call from a goroutine.
func (m *ImportSessionManager) CleanupExpired() {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now()
	for id, data := range m.sessions {
		if now.After(data.session.ExpiresAt) {
			delete(m.sessions, id)
		}
	}
}

// get retrieves and validates an import session, enforcing ownership and expiry.
func (m *ImportSessionManager) get(sessionID string, userID uint) (*importSessionData, *apperrors.AppError) {
	m.mu.RLock()
	sessionData, exists := m.sessions[sessionID]
	m.mu.RUnlock()

	if !exists {
		return nil, apperrors.ErrNotFound(ImportSessionNotFound)
	}

	if sessionData.session.UserID != userID {
		return nil, apperrors.ErrUnauthorized("Session does not belong to current user")
	}

	if m.now().After(sessionData.session.ExpiresAt) {
		m.mu.Lock()
		delete(m.sessions, sessionID)
		m.mu.Unlock()
		return nil, apperrors.ErrNotFound("Import session expired")
	}

	return sessionData, nil
}

// claim is get for a confirm: it also marks the session as being written, so that a
// second confirm of the same session (a double click, a client retrying a slow
// request) is refused instead of importing every row again. The returned release
// frees the session for another attempt; after a successful import the session is
// deleted and release changes nothing.
func (m *ImportSessionManager) claim(sessionID string, userID uint) (*importSessionData, func(), *apperrors.AppError) {
	sessionData, err := m.get(sessionID, userID)
	if err != nil {
		return nil, nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sessions[sessionID] != sessionData {
		return nil, nil, apperrors.ErrNotFound(ImportSessionNotFound)
	}
	if sessionData.confirming {
		return nil, nil, apperrors.ErrConflict("This import is already running")
	}
	sessionData.confirming = true
	return sessionData, func() {
		m.mu.Lock()
		sessionData.confirming = false
		m.mu.Unlock()
	}, nil
}

// Delete removes a session, typically after a completed import.
func (m *ImportSessionManager) Delete(sessionID string) {
	m.mu.Lock()
	delete(m.sessions, sessionID)
	m.mu.Unlock()
}

// makeRoom drops sessions so that one more for userID stays within the limits: the
// user's oldest first, then the oldest of anyone. A session whose confirm is
// writing is never dropped. The caller holds the lock.
func (m *ImportSessionManager) makeRoom(userID uint) {
	dropOldest := func(mine bool) bool {
		var oldest *importSessionData
		for _, data := range m.sessions {
			if data.confirming || (mine && data.session.UserID != userID) {
				continue
			}
			if oldest == nil || data.session.CreatedAt.Before(oldest.session.CreatedAt) {
				oldest = data
			}
		}
		if oldest == nil {
			return false
		}
		delete(m.sessions, oldest.session.ID)
		return true
	}
	own := 0
	for _, data := range m.sessions {
		if data.session.UserID == userID {
			own++
		}
	}
	for ; own >= maxImportSessionsPerUser && dropOldest(true); own-- {
	}
	for len(m.sessions) >= maxImportSessions && dropOldest(false) {
	}
}

// CreateCSVSession stores a freshly parsed CSV upload and returns its session ID.
func (m *ImportSessionManager) CreateCSVSession(userID uint, headers []string, rows [][]string) string {
	sessionID := generateSessionID()
	now := m.now()

	m.mu.Lock()
	m.makeRoom(userID)
	m.sessions[sessionID] = &importSessionData{
		session: models.ImportSession{
			ID:        sessionID,
			UserID:    userID,
			Headers:   headers,
			Rows:      rows,
			CreatedAt: now,
			ExpiresAt: now.Add(sessionExpiry),
		},
		rows:       rows,
		importType: "csv",
	}
	m.mu.Unlock()

	return sessionID
}

// CreateVCFSession stores a freshly parsed VCF upload (whose preview is computed at
// upload time) and returns its session ID.
func (m *ImportSessionManager) CreateVCFSession(userID uint, vcfContacts []VCFContactData, previews []models.ImportRowPreview) string {
	sessionID := generateSessionID()
	now := m.now()

	m.mu.Lock()
	m.makeRoom(userID)
	m.sessions[sessionID] = &importSessionData{
		session: models.ImportSession{
			ID:            sessionID,
			UserID:        userID,
			CreatedAt:     now,
			ExpiresAt:     now.Add(sessionExpiry),
			PreviewRows:   previews,
			PreviewCached: true,
		},
		importType:  "vcf",
		vcfContacts: vcfContacts,
	}
	m.mu.Unlock()

	return sessionID
}

// PreviewCSV applies mappings to a CSV session, caches the built contacts and preview
// rows for the confirm step, and returns the preview response.
func (m *ImportSessionManager) PreviewCSV(db *gorm.DB, userID uint, req models.ImportPreviewRequest) (*models.ImportPreviewResponse, *apperrors.AppError) {
	sessionData, err := m.get(req.SessionID, userID)
	if err != nil {
		return nil, err
	}

	contacts, previews, stats, genErr := GenerateCSVPreview(db, userID, sessionData.rows, sessionData.session.Headers, req.Mappings)
	if genErr != nil {
		return nil, apperrors.ErrDatabase("Failed to preview the import").WithError(genErr)
	}

	// Cache preview data and built contacts in the session for the confirm step.
	m.mu.Lock()
	if sd, exists := m.sessions[req.SessionID]; exists {
		sd.session.Mappings = req.Mappings
		sd.session.PreviewRows = previews
		sd.session.PreviewCached = true
		sd.csvContacts = contacts
	}
	m.mu.Unlock()

	return &models.ImportPreviewResponse{
		SessionID:      req.SessionID,
		Rows:           previews,
		TotalRows:      len(previews),
		ValidRows:      stats.ValidCount,
		DuplicateCount: stats.DuplicateCount,
		ErrorCount:     stats.ErrorCount,
	}, nil
}

// rejectInvalidRow records a row that failed validation as skipped: the client's action
// cannot force it in. It returns false for a valid row.
func rejectInvalidRow(result *models.ImportResult, preview models.ImportRowPreview) bool {
	if len(preview.ValidationErrors) == 0 {
		return false
	}
	result.RejectInvalidRow(&preview)
	return true
}

// Confirm executes a CSV or VCF import using the per-row actions in req, then deletes
// the session. Photo processing is handled separately by ConfirmVCF.
func (m *ImportSessionManager) Confirm(db *gorm.DB, userID uint, req models.ImportConfirmRequest, log *zerolog.Logger) (*models.ImportResult, *apperrors.AppError) {
	sessionData, release, sessErr := m.claim(req.SessionID, userID)
	if sessErr != nil {
		return nil, sessErr
	}
	defer release()

	if !sessionData.session.PreviewCached {
		return nil, apperrors.ErrInvalidInput("session", "Please generate a preview first")
	}

	actionMap := buildActionMap(req.Actions)
	result := models.ImportResult{Errors: []string{}}
	assigned := CleanCircles(req.Circles)
	isVCFImport := sessionData.importType == "vcf"

	region, err := models.DefaultRegion(db, userID)
	if err != nil {
		return nil, apperrors.ErrDatabase("Failed to import").WithError(err)
	}

	txErr := db.Transaction(func(tx *gorm.DB) error {
		for _, preview := range sessionData.session.PreviewRows {
			action := actionMap[preview.RowIndex]
			if action == "" {
				action = "skip"
			}

			result.TotalProcessed++

			if action != "skip" && rejectInvalidRow(&result, preview) {
				continue
			}

			switch action {
			case "skip":
				result.SkipRow(&preview)

			case "add":
				var contact models.Contact
				if isVCFImport {
					contact = *sessionData.vcfContacts[preview.RowIndex].Contact
				} else {
					contact = sessionData.csvContacts[preview.RowIndex]
				}
				contact.UserID = userID
				contact.Circles = AddCircles(contact.Circles, assigned)
				avoidVCardUIDCollision(tx, userID, &contact, log)

				if err := tx.Create(&contact).Error; err != nil {
					result.FailRow(&preview, fmt.Sprintf("Failed to create contact: %v", err))
				} else {
					result.Created++
					if isVCFImport {
						sessionData.vcfContacts[preview.RowIndex].Contact.ID = contact.ID
					}
				}

			case "update":
				if preview.DuplicateMatch == nil {
					result.FailRow(&preview, "Cannot update - no existing contact found")
					continue
				}

				var existing models.Contact
				if err := tx.Unscoped().Where("user_id = ?", userID).First(&existing, preview.DuplicateMatch.ExistingContactID).Error; err != nil {
					result.FailRow(&preview, fmt.Sprintf("Failed to fetch existing contact: %v", err))
					continue
				}
				// A matched vcard_uid can point at a contact in the trash (re-importing a
				// previously deleted vCard): restore it, with what was deleted with it.
				if existing.DeletedAt.Valid {
					restored, err := models.RestoreContactCascade(tx, userID, existing.ID)
					if err != nil {
						result.FailRow(&preview, fmt.Sprintf("Failed to restore deleted contact: %v", err))
						continue
					}
					existing = *restored
				}

				importType := "CSV"
				if isVCFImport {
					importType = "VCF"
				}
				var incoming *models.Contact
				if isVCFImport {
					incoming = sessionData.vcfContacts[preview.RowIndex].Contact
				} else {
					csvContact := sessionData.csvContacts[preview.RowIndex]
					incoming = &csvContact
				}

				parsed := preview.ParsedContact
				if !isVCFImport {
					_, labels := buildContactFromRow(userID, sessionData.session.Headers, sessionData.rows[preview.RowIndex], sessionData.session.Mappings)
					KeepCSVUnlistedValues(&existing, incoming, labels, region)
				}
				if !isVCFImport && len(incoming.Addresses) > 0 {
					parsed = maps.Clone(parsed)
					parsed["address"] = incoming.Address // the note records the merged address, not the row's fragment
				}

				if err := CreateMergeNote(tx, userID, existing.ID, &existing, parsedWithAssignedCircles(parsed, &existing, incoming, assigned), importType); err != nil {
					log.Warn().Err(err).Uint("contact_id", existing.ID).Msg("Failed to create merge note")
				}

				MergeImportedContact(&existing, incoming)
				existing.Circles = AddCircles(existing.Circles, assigned)

				if err := tx.Scopes(models.OmitImmichLink).Save(&existing).Error; err != nil {
					result.FailRow(&preview, fmt.Sprintf("Failed to update contact: %v", err))
				} else {
					result.Updated++
					if isVCFImport {
						sessionData.vcfContacts[preview.RowIndex].Contact.ID = existing.ID
					}
				}
			}
		}

		return nil
	})

	if txErr != nil {
		return nil, apperrors.ErrDatabase("Import failed").WithError(txErr)
	}

	m.Delete(req.SessionID)

	log.Info().
		Str("session_id", req.SessionID).
		Str("import_type", sessionData.importType).
		Int("created", result.Created).
		Int("updated", result.Updated).
		Int("skipped", result.Skipped).
		Int("errors", len(result.Errors)).
		Msg("Import completed")

	return &result, nil
}

// photoTask queues photo processing for a contact, deferred until after the import
// transaction commits since it involves file I/O and network requests.
type photoTask struct {
	rowIndex       int
	contactID      uint
	photoData      []byte
	photoMediaType string
	photoURL       string // URL to fetch photo from (if not embedded)
}

// ConfirmVCF executes a VCF import with photo processing, then deletes the session.
func (m *ImportSessionManager) ConfirmVCF(db *gorm.DB, userID uint, req models.ImportConfirmRequest, cfg *config.Config, log *zerolog.Logger) (*models.ImportResult, *apperrors.AppError) {
	sessionData, release, sessErr := m.claim(req.SessionID, userID)
	if sessErr != nil {
		return nil, sessErr
	}
	defer release()

	if sessionData.importType != "vcf" {
		return nil, apperrors.ErrInvalidInput("session", "This endpoint is only for VCF imports")
	}

	if !sessionData.session.PreviewCached {
		return nil, apperrors.ErrInvalidInput("session", "Please generate a preview first")
	}

	actionMap := buildActionMap(req.Actions)
	result := models.ImportResult{Errors: []string{}}
	assigned := CleanCircles(req.Circles)
	var photoTasks []photoTask

	txErr := db.Transaction(func(tx *gorm.DB) error {
		for _, preview := range sessionData.session.PreviewRows {
			action := actionMap[preview.RowIndex]
			if action == "" {
				action = "skip"
			}

			result.TotalProcessed++

			if action != "skip" && rejectInvalidRow(&result, preview) {
				continue
			}

			vcfData := sessionData.vcfContacts[preview.RowIndex]

			switch action {
			case "skip":
				result.SkipRow(&preview)

			case "add":
				contact := *vcfData.Contact
				contact.UserID = userID
				contact.Circles = AddCircles(contact.Circles, assigned)
				avoidVCardUIDCollision(tx, userID, &contact, log)

				if err := tx.Create(&contact).Error; err != nil {
					result.FailRow(&preview, fmt.Sprintf("Failed to create contact: %v", err))
				} else {
					result.Created++
					// Queue photo processing (either embedded data or URL)
					if len(vcfData.PhotoData) > 0 || vcfData.PhotoURL != "" {
						photoTasks = append(photoTasks, photoTask{
							rowIndex:       preview.RowIndex,
							contactID:      contact.ID,
							photoData:      vcfData.PhotoData,
							photoMediaType: vcfData.PhotoMediaType,
							photoURL:       vcfData.PhotoURL,
						})
					}
				}

			case "update":
				if preview.DuplicateMatch == nil {
					result.FailRow(&preview, "Cannot update - no existing contact found")
					continue
				}

				var existing models.Contact
				if err := tx.Unscoped().Where("user_id = ?", userID).First(&existing, preview.DuplicateMatch.ExistingContactID).Error; err != nil {
					result.FailRow(&preview, fmt.Sprintf("Failed to fetch existing contact: %v", err))
					continue
				}
				// A matched vcard_uid can point at a contact in the trash (re-importing a
				// previously deleted vCard): restore it, with what was deleted with it.
				if existing.DeletedAt.Valid {
					restored, err := models.RestoreContactCascade(tx, userID, existing.ID)
					if err != nil {
						result.FailRow(&preview, fmt.Sprintf("Failed to restore deleted contact: %v", err))
						continue
					}
					existing = *restored
				}

				if err := CreateMergeNote(tx, userID, existing.ID, &existing, parsedWithAssignedCircles(preview.ParsedContact, &existing, vcfData.Contact, assigned), "VCF"); err != nil {
					log.Warn().Err(err).Uint("contact_id", existing.ID).Msg("Failed to create merge note")
				}

				MergeImportedContact(&existing, vcfData.Contact)
				existing.Circles = AddCircles(existing.Circles, assigned)

				if err := tx.Scopes(models.OmitImmichLink).Save(&existing).Error; err != nil {
					result.FailRow(&preview, fmt.Sprintf("Failed to update contact: %v", err))
				} else {
					result.Updated++
					// The card's anniversary, which a new contact gets as a life event.
					if err := addMissingLifeEvents(tx, userID, existing.ID, vcfData.Contact.LifeEvents); err != nil {
						log.Warn().Err(err).Uint("contact_id", existing.ID).Msg("Failed to add life events")
					}
					// Queue photo processing only if contact doesn't already have a photo
					if existing.Photo == "" && (len(vcfData.PhotoData) > 0 || vcfData.PhotoURL != "") {
						photoTasks = append(photoTasks, photoTask{
							rowIndex:       preview.RowIndex,
							contactID:      existing.ID,
							photoData:      vcfData.PhotoData,
							photoMediaType: vcfData.PhotoMediaType,
							photoURL:       vcfData.PhotoURL,
						})
					}
				}
			}
		}

		return nil
	})

	if txErr != nil {
		return nil, apperrors.ErrDatabase("Import failed").WithError(txErr)
	}

	// The rows are committed: drop the session now, so a client that timed out
	// while the photos below download cannot confirm it a second time.
	m.Delete(req.SessionID)

	// Process photos outside the transaction (file I/O and network requests).
	for _, task := range photoTasks {
		var photoData []byte
		var mediaType string

		if len(task.photoData) > 0 {
			// Use embedded photo data
			photoData = task.photoData
			mediaType = task.photoMediaType
		} else if task.photoURL != "" {
			// Fetch photo from URL
			var err error
			photoData, mediaType, err = carddav.FetchPhotoFromURL(context.Background(), task.photoURL)
			if err != nil {
				log.Warn().Err(err).Uint("contact_id", task.contactID).Str("photo_url", task.photoURL).Msg("Failed to fetch photo from URL")
				result.Errors = append(result.Errors, fmt.Sprintf("Row %d: The contact was imported, but its photo could not be downloaded", task.rowIndex+1))
				continue
			}
		}

		if len(photoData) == 0 {
			continue
		}

		photoPath, thumbnailPath, err := carddav.SaveContactPhoto(photoData, mediaType, cfg.ProfilePhotoDir)
		if err != nil {
			log.Warn().Err(err).Uint("contact_id", task.contactID).Msg("Failed to save imported photo")
			result.Errors = append(result.Errors, fmt.Sprintf("Row %d: The contact was imported, but its photo could not be saved", task.rowIndex+1))
			continue
		}

		if err := replaceContactPhoto(db, cfg.ProfilePhotoDir, task.contactID, photoPath, thumbnailPath); err != nil {
			log.Warn().Err(err).Uint("contact_id", task.contactID).Msg("Failed to update contact with photo")
		}
	}

	log.Info().
		Str("session_id", req.SessionID).
		Int("created", result.Created).
		Int("updated", result.Updated).
		Int("skipped", result.Skipped).
		Int("photos_processed", len(photoTasks)).
		Int("errors", len(result.Errors)).
		Msg("VCF import completed")

	return &result, nil
}

// parsedWithAssignedCircles returns the parsed row the merge note compares against,
// with its circles set to what the contact ends up with once the circles chosen for
// the whole import are added, so the note records those too. Without assigned
// circles it returns parsed unchanged.
func parsedWithAssignedCircles(parsed map[string]interface{}, existing, incoming *models.Contact, assigned []string) map[string]interface{} {
	if len(assigned) == 0 {
		return parsed
	}
	base := existing.Circles
	if len(incoming.Circles) > 0 { // MergeImportedContact takes the file's circles when it has any
		base = incoming.Circles
	}
	out := make(map[string]interface{}, len(parsed)+1)
	for k, v := range parsed {
		out[k] = v
	}
	out["circles"] = strings.Join(AddCircles(base, assigned), ", ")
	return out
}

// buildActionMap indexes per-row import actions by row index.
func buildActionMap(actions []models.RowImportAction) map[int]string {
	actionMap := make(map[int]string, len(actions))
	for _, action := range actions {
		actionMap[action.RowIndex] = action.Action
	}
	return actionMap
}

// addMissingLifeEvents gives a contact those of events it does not have yet: an import
// only adds, and one with the same type and date is already there.
func addMissingLifeEvents(tx *gorm.DB, userID, contactID uint, events []models.LifeEvent) error {
	for _, e := range events {
		var existing int64
		if err := tx.Model(&models.LifeEvent{}).
			Where("user_id = ? AND contact_id = ? AND type = ? AND date = ?", userID, contactID, e.Type, e.Date).
			Count(&existing).Error; err != nil {
			return err
		}
		if existing > 0 {
			continue
		}
		event := models.LifeEvent{UserID: userID, ContactID: contactID, Type: e.Type, Date: e.Date, Note: e.Note}
		if err := tx.Omit("Contact").Create(&event).Error; err != nil {
			return err
		}
	}
	return nil
}
