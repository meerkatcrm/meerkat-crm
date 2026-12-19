package controllers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/logger"
	"meerkat/middleware"
	"meerkat/models"
	"meerkat/services"

	"github.com/danielgtaylor/huma/v2"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// RegisterIcsFeedOperations adds the operations that manage the user's calendar
// feed to a, the authenticated API. The feed itself is ServeIcsFeed.
func RegisterIcsFeedOperations(a huma.API) {
	tags := []string{"calendar feed"}
	api.Register(a, huma.Operation{
		OperationID: "get-ics-feed", Method: http.MethodGet, Path: "/ics-feed",
		Summary: "Whether the user has a calendar feed, and when it was last fetched", Tags: tags,
	}, getIcsFeed)
	api.Register(a, huma.Operation{
		OperationID: "create-ics-feed", Method: http.MethodPost, Path: "/ics-feed",
		Summary:       "Create the calendar feed, or give it a new URL (the old one stops working)",
		DefaultStatus: http.StatusCreated, Tags: tags,
	}, createIcsFeed)
	api.Register(a, huma.Operation{
		OperationID: "delete-ics-feed", Method: http.MethodDelete, Path: "/ics-feed",
		Summary: "Revoke the calendar feed", Tags: tags,
	}, deleteIcsFeed)
}

// IcsFeed is the state of the user's calendar feed. It never holds the feed's URL.
type IcsFeed struct {
	Enabled       bool       `json:"enabled"`
	CreatedAt     *time.Time `json:"created_at" nullable:"true"`
	LastFetchedAt *time.Time `json:"last_fetched_at" nullable:"true" doc:"When a calendar app last read the feed, to the minute."`
}

// IcsFeedCreated is a new feed with the path of its URL, which is not shown again.
type IcsFeedCreated struct {
	IcsFeed IcsFeed `json:"feed"`
	Path    string  `json:"path" doc:"Path of the feed on this server. It holds the secret token."`
}

// icsFetchedThrottle bounds how often a fetch writes last_fetched_at, so a calendar
// app that polls every few minutes costs at most one small write a minute.
const icsFetchedThrottle = time.Minute

// icsTokenPattern matches a base64url-encoded 32-byte token. Anything else cannot
// be a token, so the database is not asked about it.
var icsTokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

func hashIcsToken(token string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
}

func getIcsFeed(ctx context.Context, _ *struct{}) (*out[IcsFeed], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	var feed models.IcsFeed
	err = r.db.Where("user_id = ?", r.userID).First(&feed).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return respond(IcsFeed{}), nil
	}
	if err != nil {
		return nil, apperrors.ErrDatabase("query").WithError(err)
	}
	return respond(IcsFeed{Enabled: true, CreatedAt: &feed.CreatedAt, LastFetchedAt: feed.LastFetchedAt}), nil
}

func createIcsFeed(ctx context.Context, _ *struct{}) (*out[IcsFeedCreated], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, apperrors.ErrInternal("token generation failed")
	}
	token := base64.RawURLEncoding.EncodeToString(raw)

	// One statement, so two requests at once cannot leave two feeds or none.
	now := middleware.RequestNow(r.c)
	feed := models.IcsFeed{UserID: r.userID, TokenHash: hashIcsToken(token), CreatedAt: now, UpdatedAt: now}
	err = r.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"token_hash", "created_at", "updated_at", "last_fetched_at"}),
	}).Create(&feed).Error
	if err != nil {
		return nil, apperrors.ErrDatabase("insert").WithError(err)
	}
	return respond(IcsFeedCreated{
		IcsFeed: IcsFeed{Enabled: true, CreatedAt: &now},
		Path:    "/ics/" + token + ".ics",
	}), nil
}

func deleteIcsFeed(ctx context.Context, _ *struct{}) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	if err := r.db.Where("user_id = ?", r.userID).Delete(&models.IcsFeed{}).Error; err != nil {
		return nil, apperrors.ErrDatabase("delete").WithError(err)
	}
	return respond(MessageBody{Message: "Calendar feed revoked"}), nil
}

// ServeIcsFeed is the public feed (GET /ics/<token>.ics). Calendar apps cannot send
// cookies or headers, so the token is the only credential: a signed-in user, if
// any, is ignored and the data is always the feed owner's. Every bad token gets the
// same 404.
func ServeIcsFeed(c *gin.Context) {
	db := c.MustGet("db").(*gorm.DB)

	c.Header("Referrer-Policy", "no-referrer")
	c.Header("X-Robots-Tag", "noindex")
	notFound := func() {
		c.Header("Cache-Control", "no-store")
		apperrors.AbortWithError(c, apperrors.ErrNotFound("Calendar feed"))
	}

	token, hasSuffix := strings.CutSuffix(c.Param("file"), ".ics")
	if !hasSuffix || !icsTokenPattern.MatchString(token) {
		notFound()
		return
	}
	var feed models.IcsFeed
	if err := db.Where("token_hash = ?", hashIcsToken(token)).First(&feed).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			notFound()
			return
		}
		apperrors.AbortWithError(c, apperrors.ErrDatabase("query").WithError(err))
		return
	}

	body, err := services.BuildICSFeed(db, feed.UserID)
	if err != nil {
		apperrors.AbortWithError(c, apperrors.ErrDatabase("build calendar feed").WithError(err))
		return
	}

	// Stamp the fetch, unless it was stamped within the last minute. A failure only
	// costs the timestamp. In UTC: SQLite compares the stored times as text.
	now := middleware.RequestNow(c).UTC()
	if err := db.Model(&models.IcsFeed{}).
		Where("id = ? AND (last_fetched_at IS NULL OR last_fetched_at < ?)", feed.ID, now.Add(-icsFetchedThrottle)).
		UpdateColumn("last_fetched_at", now).Error; err != nil {
		logger.Warn().Err(err).Uint("ics_feed_id", feed.ID).Msg("Failed to update ics feed last_fetched_at")
	}

	sum := sha256.Sum256([]byte(body))
	etag := fmt.Sprintf(`"%x"`, sum[:16])
	c.Header("ETag", etag)
	c.Header("Cache-Control", "private, max-age=900")
	if strings.Contains(c.GetHeader("If-None-Match"), etag) {
		c.Status(http.StatusNotModified)
		return
	}
	c.Header("Content-Disposition", `inline; filename="meerkat.ics"`)
	c.Data(http.StatusOK, "text/calendar; charset=utf-8", []byte(body))
}
