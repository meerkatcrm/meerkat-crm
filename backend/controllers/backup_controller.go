package controllers

import (
	"context"
	"errors"
	"meerkat/api"
	"meerkat/clock"
	apperrors "meerkat/errors"
	"meerkat/logger"
	"meerkat/services"
	"net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/gin-gonic/gin"
)

// RegisterBackupOperations adds the operations on the server's backups to a, the
// administrators' API. A backup holds every user's data, which is why API tokens
// are refused there. Downloading one is not an operation: see DownloadBackup.
func RegisterBackupOperations(a huma.API) {
	tags := []string{"backups"}
	api.Register(a, huma.Operation{
		OperationID: "list-backups", Method: http.MethodGet, Path: "/admin/backups",
		Summary: "List the server's backups, newest first, with the schedule", Tags: tags,
	}, listBackups)
	api.Register(a, huma.Operation{
		OperationID: "create-backup", Method: http.MethodPost, Path: "/admin/backups", DefaultStatus: http.StatusCreated,
		Summary: "Make a backup now and delete the oldest beyond the retention count", Tags: tags,
	}, createBackup)
	api.Register(a, huma.Operation{
		OperationID: "delete-backup", Method: http.MethodDelete, Path: "/admin/backups/{id}",
		Summary: "Delete one backup", Tags: tags,
	}, deleteBackup)
}

// Backup is one backup file on the server.
type Backup struct {
	ID        uint64    `json:"id" doc:"The UTC second it was made in, as a number: 20261219023000"`
	Name      string    `json:"name" doc:"The file's name in the backup directory"`
	Size      int64     `json:"size" doc:"Bytes"`
	CreatedAt time.Time `json:"created_at"`
}

// Backups is the list of backups with the settings of the daily one.
type Backups struct {
	Backups        []Backup `json:"backups" nullable:"false"`
	Enabled        bool     `json:"enabled" doc:"Whether a backup is made every day (BACKUP_ENABLED)"`
	Time           string   `json:"time" doc:"Time of day of the daily backup (BACKUP_TIME)"`
	Timezone       string   `json:"timezone" doc:"The timezone of that time (REMINDER_TIMEZONE)"`
	RetentionCount int      `json:"retention_count" doc:"How many backups are kept (BACKUP_RETENTION_COUNT)"`
	Directory      string   `json:"directory" doc:"Where the backups are stored on the server (BACKUP_DIR)"`
}

type backupIDInput struct {
	ID uint64 `path:"id" minimum:"1"`
}

func backupOf(b services.BackupInfo) Backup {
	return Backup{ID: b.ID, Name: b.Name, Size: b.Size, CreatedAt: b.CreatedAt}
}

func listBackups(ctx context.Context, _ *struct{}) (*out[Backups], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	cfg := r.cfg()
	list, err := services.ListBackups(cfg.BackupDir)
	if err != nil {
		return nil, apperrors.ErrInternal("Failed to list the backups").WithError(err)
	}
	body := Backups{
		Backups: make([]Backup, len(list)), Enabled: cfg.BackupEnabled, Time: cfg.BackupTime,
		Timezone: cfg.ReminderTimezone, RetentionCount: cfg.BackupRetentionCount, Directory: cfg.BackupDir,
	}
	for i, b := range list {
		body.Backups[i] = backupOf(b)
	}
	return respond(body), nil
}

func createBackup(ctx context.Context, _ *struct{}) (*out[Backup], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	cfg := r.cfg()
	liftWriteDeadline(r.c)
	// The wall clock, not the request's: FAKE_NOW must not date a real file.
	b, err := services.RunBackup(r.db, cfg.BackupDir, cfg.ProfilePhotoDir, cfg.BackupRetentionCount, clock.Real().Now())
	log := logger.FromContext(r.c)
	if b.ID == 0 {
		return nil, apperrors.ErrInternal("Failed to create the backup").WithError(err)
	}
	if err != nil {
		log.Warn().Err(err).Msg("Failed to delete old backups")
	}
	log.Info().Str("backup", b.Name).Int64("bytes", b.Size).Msg("Backup created")
	return respond(backupOf(b)), nil
}

func deleteBackup(ctx context.Context, in *backupIDInput) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	if err := services.DeleteBackup(r.cfg().BackupDir, in.ID); errors.Is(err, services.ErrBackupNotFound) {
		return nil, apperrors.ErrNotFound("Backup")
	} else if err != nil {
		return nil, apperrors.ErrInternal("Failed to delete the backup").WithError(err)
	}
	logger.FromContext(r.c).Info().Uint64("backup", in.ID).Msg("Backup deleted")
	return respond(MessageBody{Message: "Backup deleted"}), nil
}

// liftWriteDeadline lets the answer take as long as it needs: making or sending a
// backup with many photos outlasts the server's write timeout.
func liftWriteDeadline(c *gin.Context) {
	if err := http.NewResponseController(c.Writer).SetWriteDeadline(time.Time{}); err != nil {
		logger.FromContext(c).Warn().Err(err).Msg("Cannot lift the write timeout: a long backup request may be cut off")
	}
}

// DownloadBackup sends a backup file. It is a plain Gin handler, as it answers
// with a file and not JSON.
func DownloadBackup(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64) // the numeric id guard ran before
	path, name, err := services.BackupPath(currentConfig(c).BackupDir, id)
	if err != nil {
		apperrors.AbortWithError(c, apperrors.ErrNotFound("Backup"))
		return
	}
	liftWriteDeadline(c)
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.FileAttachment(path, name)
}
