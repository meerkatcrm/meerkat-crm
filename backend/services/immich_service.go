package services

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"meerkat/carddav"
	"meerkat/clock"
	"meerkat/config"
	"meerkat/immich"
	"meerkat/logger"
	"meerkat/metrics"
	"meerkat/models"

	"gorm.io/gorm"
)

// ImmichSyncStats counts what a sync with Immich did.
type ImmichSyncStats struct {
	Linked            int `json:"linked" doc:"Contacts newly linked to the Immich person of the same name"`
	Photos            int `json:"photos" doc:"Contacts without a photo that got the person's"`
	BirthdaysImported int `json:"birthdays_imported" doc:"Contacts without a birthday that got the person's"`
	BirthdaysExported int `json:"birthdays_exported" doc:"Immich people without a birthday that got the contact's"`
}

// ErrImmichWriteRefused means the API key may read people but not change them.
var ErrImmichWriteRefused = errors.New("immich: the API key may not update people")

// ErrImmichKeyMissing means the connection has no API key left: an
// ENCRYPTION_KEY_RESET deleted it.
var ErrImmichKeyMissing = errors.New("immich: the stored API key is gone")

// ErrImmichNoPicture means the person's picture was asked for and Immich has none.
var ErrImmichNoPicture = errors.New("immich: the person has no picture")

// ImmichSync brings contacts and the Immich people they are linked to in line.
type ImmichSync struct {
	DB            *gorm.DB
	Client        *immich.Client
	PhotoDir      string
	PushBirthdays bool
	Stats         ImmichSyncStats
	// WriteRefused is set when Immich refused a birthday: none is written after that.
	WriteRefused bool
	// pictureErr is the last picture a sync (running) could not fetch, and pictureErrs
	// how many: a few are skipped and told at the end, more than that end the sync.
	running     bool
	pictureErr  error
	pictureErrs int
}

// maxPictureErrors is how many pictures a sync may fail to fetch before it gives up:
// one flaky answer must not stop it, a server that went away must.
const maxPictureErrors = 5

// NewImmichSync builds the sync of a stored connection.
func NewImmichSync(db *gorm.DB, cfg config.Config, conn models.ImmichConnection) (*ImmichSync, error) {
	apiKey, err := DecryptCredential(CredentialKeysOf(cfg), conn.APIKeyEncrypted)
	if err != nil {
		return nil, err
	}
	if apiKey == "" {
		return nil, ErrImmichKeyMissing
	}
	client, err := immich.NewClient(conn.BaseURL, apiKey, cfg.ImmichBlockPrivateURLs)
	if err != nil {
		return nil, err
	}
	return &ImmichSync{DB: db, Client: client, PhotoDir: cfg.ProfilePhotoDir, PushBirthdays: conn.PushBirthdays}, nil
}

// immichName is the form names are compared in: lower case, single spaces.
func immichName(parts ...string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.Join(parts, " ")), " "))
}

// Run links every unlinked contact to the Immich person of the same name, when
// exactly one contact and one person carry that name, and applies every linked person.
func (s *ImmichSync) Run(ctx context.Context, userID uint) error {
	s.running = true
	people, err := s.Client.People(ctx)
	if err != nil {
		return err
	}
	var contacts []models.Contact
	if err := s.DB.Select("id", "firstname", "lastname", "birthday", "photo", "immich_person_id", "immich_unlinked").
		Where("user_id = ?", userID).Find(&contacts).Error; err != nil {
		return err
	}
	linked := map[string]*models.Contact{}
	unlinked := map[string][]*models.Contact{}
	for i := range contacts {
		c := &contacts[i]
		if c.ImmichPersonID != "" {
			linked[c.ImmichPersonID] = c
		} else if !c.ImmichUnlinked { // a link removed by hand is not made again by name
			name := immichName(c.Firstname, c.Lastname)
			unlinked[name] = append(unlinked[name], c)
		}
	}
	namesakes := map[string]int{}
	for _, p := range people {
		namesakes[immichName(p.Name)]++
	}

	for _, p := range people {
		contact := linked[p.ID]
		if name := immichName(p.Name); contact == nil && name != "" && namesakes[name] == 1 && len(unlinked[name]) == 1 {
			// The contacts were read when the sync began: a link made by hand since
			// then, of this contact or to this person, stays.
			result := s.DB.Model(unlinked[name][0]).
				Where("immich_person_id = '' AND NOT immich_unlinked AND NOT EXISTS (SELECT 1 FROM contacts o WHERE o.user_id = ? AND o.immich_person_id = ? AND o.deleted_at IS NULL)", userID, p.ID).
				UpdateColumn("immich_person_id", p.ID)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 1 {
				contact = unlinked[name][0]
				s.Stats.Linked++
			}
		}
		if contact == nil {
			continue
		}
		// The contacts were read when the sync began: one unlinked by hand since then
		// gets nothing from the person any more.
		var still int64
		if err := s.DB.Model(&models.Contact{}).Where("id = ? AND immich_person_id = ?", contact.ID, p.ID).Count(&still).Error; err != nil {
			return err
		}
		if still == 0 {
			continue
		}
		if err := s.Apply(ctx, contact, p, false); err != nil {
			return err
		}
	}
	// Told at the end: photos and birthdays from Immich need no write permission.
	if s.WriteRefused {
		return ErrImmichWriteRefused
	}
	return s.pictureErr
}

// Apply gives the contact the person's photo when it has none (or always, with
// replacePhoto) and the person's birthday when it has none. A contact's full birthday
// goes to a person without one when the connection allows writing to Immich.
// What asks Immich comes first: when that fails, the contact is as it was. The other
// way round is accepted: a birthday already written to Immich stays there when a
// write to the contact then fails.
func (s *ImmichSync) Apply(ctx context.Context, contact *models.Contact, person immich.Person, replacePhoto bool) error {
	var picture []byte
	gotPicture := false
	if contact.Photo == "" || replacePhoto {
		data, _, err := s.Client.Thumbnail(ctx, person.ID)
		// A person whose face picture Immich has not made yet is not a failure, unless
		// the picture is what was asked for.
		if errors.Is(err, immich.ErrNotFound) && replacePhoto {
			return ErrImmichNoPicture
		}
		if err != nil && !errors.Is(err, immich.ErrNotFound) {
			// In a sync a picture that could not be fetched is skipped and told at the
			// end, so the contacts after it still get theirs. A link made by hand fails.
			if s.pictureErrs++; !s.running || replacePhoto || ctx.Err() != nil || s.pictureErrs > maxPictureErrors {
				return err
			}
			s.pictureErr = err
		}
		picture, gotPicture = data, err == nil
	}
	if s.PushBirthdays && !s.WriteRefused && person.BirthDate == "" && contact.Birthday != "" && !strings.HasPrefix(contact.Birthday, "--") {
		// Read again: the contact was read when the sync began, and what is written to
		// Immich cannot be taken back from here.
		var current models.Contact
		if err := s.DB.Select("birthday", "immich_person_id").First(&current, contact.ID).Error; err != nil {
			// Moved to the trash meanwhile: skipped like one unlinked, not a failed sync.
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		contact.Birthday = current.Birthday
		// Unlinked meanwhile: the person gets nothing from this contact.
		if current.ImmichPersonID != person.ID {
			return nil
		}
	}
	if s.PushBirthdays && !s.WriteRefused && person.BirthDate == "" && contact.Birthday != "" && !strings.HasPrefix(contact.Birthday, "--") {
		err := s.Client.SetBirthDate(ctx, person.ID, contact.Birthday)
		switch {
		case errors.Is(err, immich.ErrUnauthorized):
			s.WriteRefused = true
		case errors.Is(err, immich.ErrRejected), errors.Is(err, immich.ErrNotFound):
			// One birthday Immich does not take, or a person deleted there meanwhile,
			// must not stop a sync.
			logger.Warn().Err(err).Uint("contact_id", contact.ID).Msg("Immich did not take a contact's birthday")
		case err != nil:
			return err
		default:
			s.Stats.BirthdaysExported++
		}
	}

	if gotPicture {
		if err := s.setPhoto(contact, picture, replacePhoto); err != nil {
			return err
		}
	}
	if contact.Birthday == "" && person.BirthDate != "" {
		// The primary key alone, so the save hooks stamp a new ETag and touch nothing else.
		// Only while it is still empty: the contact was read when the sync began.
		row := models.Contact{Model: gorm.Model{ID: contact.ID}}
		result := s.DB.Model(&row).Where("birthday = ''").Update("birthday", person.BirthDate)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 1 {
			contact.Birthday = person.BirthDate
			s.Stats.BirthdaysImported++
		}
	}
	return nil
}

// setPhoto stores a person's picture as the contact's photo. A picture that is empty
// or cannot be read is skipped: one bad picture must not stop a sync. When the picture
// was asked for (replace), that is ErrImmichNoPicture.
func (s *ImmichSync) setPhoto(contact *models.Contact, data []byte, replace bool) error {
	if !replace {
		// The contact was read when the sync began: a photo set since then stays.
		var current models.Contact
		err := s.DB.Select("photo").First(&current, contact.ID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && current.Photo != "") {
			return nil // in the trash meanwhile, or has a photo
		}
		if err != nil {
			return err
		}
	}
	// No media type: Immich names none, so the picture's own bytes decide.
	photo, thumbnail, err := carddav.SaveContactPhoto(data, "", s.PhotoDir)
	if err != nil || photo == "" {
		logger.Warn().Err(err).Uint("contact_id", contact.ID).Msg("Skipping an Immich picture that could not be read")
		if replace {
			return ErrImmichNoPicture
		}
		return nil
	}
	if err := replaceContactPhoto(s.DB, s.PhotoDir, contact.ID, photo, thumbnail); err != nil {
		return err
	}
	contact.Photo = photo
	s.Stats.Photos++
	return nil
}

// immichSyncs holds the ids of the users whose connection is held: true by a running
// sync, false by a change to the connection. It is kept in memory, so it holds within
// one process: with several instances on one database, a change made through another
// instance is not kept from running across a sync, and sync_running is that
// instance's view.
var immichSyncs sync.Map

// IsImmichSyncRunning reports whether a sync of the user's connection is running.
func IsImmichSyncRunning(userID uint) bool {
	bySync, held := immichSyncs.Load(userID)
	return held && bySync.(bool)
}

// HoldImmichSync keeps a sync of the user's connection from starting until release
// is called, for a change to the connection, which a sync must not run across. ok is
// false while a sync runs or another change holds it.
func HoldImmichSync(userID uint) (release func(), ok bool) {
	return holdImmich(userID, false)
}

func holdImmich(userID uint, bySync bool) (release func(), ok bool) {
	if _, held := immichSyncs.LoadOrStore(userID, bySync); held {
		return nil, false
	}
	return func() { immichSyncs.Delete(userID) }, true
}

// StartImmichSync runs a sync in the background and stores its outcome on the
// connection. It returns false when one is already running for the user.
func StartImmichSync(db *gorm.DB, cfg config.Config, conn models.ImmichConnection, clk clock.Clock) bool {
	release, ok := holdImmich(conn.UserID, true)
	if !ok {
		return false
	}
	go func() {
		defer release()
		runImmichSync(db, cfg, conn, clk)
	}()
	return true
}

// runImmichSync runs one sync and stores its outcome on the connection. The caller
// holds the user's connection.
func runImmichSync(db *gorm.DB, cfg config.Config, conn models.ImmichConnection, clk clock.Clock) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()

	// Read again now that it is held: the caller's copy may be from before a change,
	// and a sync with it would link contacts to people of the server it named then.
	result := db.Where("id = ?", conn.ID).Limit(1).Find(&conn)
	if result.Error != nil {
		logger.Error().Err(result.Error).Uint("user_id", conn.UserID).Msg("Reading the Immich connection for a sync failed")
		db.Model(&models.ImmichConnection{}).Where("id = ?", conn.ID).
			Updates(map[string]any{"last_synced_at": clk.Now(), "last_sync_error": ImmichErrorMessage(result.Error)})
		return
	}
	if result.RowsAffected == 0 {
		return
	}

	sync, err := NewImmichSync(db, cfg, conn)
	if err == nil {
		err = sync.Run(ctx, conn.UserID)
	}
	outcome := map[string]any{"last_synced_at": clk.Now(), "last_sync_error": "", "last_sync_stats": ""}
	if err != nil {
		logger.Warn().Err(err).Uint("user_id", conn.UserID).Msg("Immich sync failed")
		outcome["last_sync_error"] = ImmichErrorMessage(err)
	}
	if sync != nil {
		stats, _ := json.Marshal(sync.Stats)
		outcome["last_sync_stats"] = string(stats)
	}
	// By id: a connection removed and set up again meanwhile keeps its own state.
	if err := db.Model(&models.ImmichConnection{}).Where("id = ?", conn.ID).Updates(outcome).Error; err != nil {
		logger.Error().Err(err).Msg("Storing the Immich sync outcome failed")
	}
}

// SyncImmichWithRateLimit is the scheduled job: it syncs every user's connection, one
// after the other, behind the shared job lock so rapid restarts or several instances
// do not sync repeatedly.
func SyncImmichWithRateLimit(db *gorm.DB, cfg config.Config, clk clock.Clock) {
	// Demo mode keeps the demo user from writing photos and reaching other servers.
	if cfg.DemoMode {
		return
	}
	minInterval := time.Duration(cfg.ImmichSyncIntervalHours)*time.Hour - 30*time.Minute
	acquired, err := acquireJobLock(db, models.JobNameImmichSync, minInterval, clock.Real().Now())
	if err != nil {
		logger.Error().Err(err).Msg("Error checking Immich sync job lock")
		metrics.JobResult(JobImmichSync, metrics.ResultFailure)
		return
	}
	if !acquired {
		metrics.JobResult(JobImmichSync, metrics.ResultSkipped)
		logger.Info().Msg("Skipping Immich sync job - rate limited")
		return
	}

	var connections []models.ImmichConnection
	loadErr := db.Where("user_id IN (SELECT id FROM users WHERE deleted_at IS NULL)").Find(&connections).Error
	if loadErr != nil {
		logger.Error().Err(loadErr).Msg("Failed to load Immich connections for scheduled sync")
	}
	for _, conn := range connections {
		// A sync the user started is running: that one is enough.
		release, ok := holdImmich(conn.UserID, true)
		if !ok {
			continue
		}
		func() {
			defer release()
			runImmichSync(db, cfg, conn, clk)
		}()
	}

	// A user's failed sync is stored on their connection; the job itself fails only
	// when it could not start.
	if err := releaseJobLock(db, models.JobNameImmichSync, loadErr == nil, clock.Real().Now()); err != nil {
		logger.Error().Err(err).Msg("Error releasing Immich sync job lock")
	}
	if loadErr != nil {
		metrics.JobResult(JobImmichSync, metrics.ResultFailure)
		return
	}
	metrics.JobResult(JobImmichSync, metrics.ResultSuccess)
}

// ImmichErrorMessage is what a user is told about a failed call to Immich. Other
// errors may hold internal detail and are only logged.
func ImmichErrorMessage(err error) string {
	switch {
	case errors.Is(err, ErrImmichKeyMissing):
		return "the stored API key can no longer be read - enter it again with Change API key in the settings"
	case errors.Is(err, context.DeadlineExceeded):
		return "the server did not answer in time"
	case errors.Is(err, ErrImmichNoPicture):
		return "Immich has no usable picture of the person"
	case errors.Is(err, ErrImmichWriteRefused):
		return "the API key may not write birthdays - give it the person.update permission, or turn writing birthdays off"
	case errors.Is(err, immich.ErrInvalidURL):
		return "the URL is invalid"
	case errors.Is(err, immich.ErrUnauthorized):
		return "the API key was refused - check the key and its permissions"
	case errors.Is(err, immich.ErrPrivateAddress):
		return "the URL resolves to a blocked private address"
	case errors.Is(err, immich.ErrNotFound):
		return "the person was not found, or the URL is not an Immich server"
	case errors.Is(err, immich.ErrRedirect):
		return "the server redirects to another address - enter the address it ends up at"
	case errors.Is(err, immich.ErrInvalidData):
		return "the server returned data that could not be parsed"
	case errors.Is(err, immich.ErrUnreachable):
		return "the server could not be reached"
	default:
		return "an unexpected error occurred"
	}
}
