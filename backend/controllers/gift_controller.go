package controllers

import (
	"context"
	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/models"
	"meerkat/services"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// RegisterGiftOperations adds the gift operations to a, the authenticated API.
func RegisterGiftOperations(a huma.API) {
	tags := []string{"gifts"}
	api.Register(a, huma.Operation{
		OperationID: "list-contact-gifts", Method: http.MethodGet, Path: "/contacts/{id}/gifts",
		Summary: "List a contact's gift ideas and the gifts given to and received from them", Tags: tags,
	}, listContactGifts)
	api.Register(a, huma.Operation{
		OperationID: "create-gift", Method: http.MethodPost, Path: "/gifts",
		Summary: "Add a gift idea or a gift given or received", Tags: tags,
	}, createGift)
	api.Register(a, huma.Operation{
		OperationID: "get-gift", Method: http.MethodGet, Path: "/gifts/{id}",
		Summary: "Get a gift and its contacts", Tags: tags,
	}, getGift)
	api.Register(a, huma.Operation{
		OperationID: "update-gift", Method: http.MethodPut, Path: "/gifts/{id}",
		Summary: "Replace a gift's details and contacts", Tags: tags,
		Description: "Every field is replaced: a description, link or date left out is removed. The contacts are " +
			"replaced too, except that a contact in the trash keeps its link until it is restored.",
	}, updateGift)
	api.Register(a, huma.Operation{
		OperationID: "delete-gift", Method: http.MethodDelete, Path: "/gifts/{id}",
		Summary: "Delete a gift", Tags: tags,
	}, deleteGift)
}

// GiftBody is the request body that creates or replaces a gift.
type GiftBody struct {
	api.AcceptUnknownFields
	Title       string `json:"title" validate:"required,min=1,max=200" maxLength:"200"`
	Description string `json:"description,omitempty" validate:"max=2000" maxLength:"2000"`
	URL         string `json:"url,omitempty" validate:"max=2000,safeurl" maxLength:"2000" doc:"A link to the gift, such as a shop page"`
	Status      string `json:"status" validate:"required,oneof=idea given received" enum:"idea,given,received" doc:"idea: something to give the contacts; given: given to them; received: received from them"`
	Date        string `json:"date,omitempty" validate:"omitempty,partialdate" doc:"When it was given or received, or the occasion an idea is for: YYYY, YYYY-MM or YYYY-MM-DD"`
	ContactIDs  []uint `json:"contact_ids" nullable:"false" validate:"required,min=1" minItems:"1" maxItems:"1000" doc:"The contacts the gift is for or from"`
}

func (b *GiftBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	// Trimmed first, so a title of spaces is refused as a missing one.
	b.Title = strings.TrimSpace(b.Title)
	b.URL = strings.TrimSpace(b.URL)
	return api.ValidateBody(prefix, b)
}

// Gift is a gift idea, or a gift given or received.
type Gift struct {
	ID          uint              `json:"ID"`
	CreatedAt   time.Time         `json:"CreatedAt"`
	UpdatedAt   time.Time         `json:"UpdatedAt"`
	Title       string            `json:"title"`
	Description string            `json:"description"`
	URL         string            `json:"url"`
	Status      string            `json:"status" enum:"idea,given,received"`
	Date        string            `json:"date" doc:"YYYY, YYYY-MM or YYYY-MM-DD; empty when not known"`
	Contacts    []ActivityContact `json:"contacts" nullable:"false" doc:"The contacts the gift is for or from"`
}

func toGift(g models.Gift) Gift {
	return Gift{
		ID: g.ID, CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt,
		Title: g.Title, Description: g.Description, URL: g.URL, Status: g.Status, Date: g.Date,
		Contacts: mapSlice(g.Contacts, toActivityContact),
	}
}

// GiftList is the list of a contact's gifts.
type GiftList struct {
	Gifts []Gift `json:"gifts" nullable:"false"`
}

type giftBodyInput struct {
	Body GiftBody
}

type idGiftBodyInput struct {
	ID   uint `path:"id" minimum:"1"`
	Body GiftBody
}

func applyGiftBody(gift *models.Gift, body *GiftBody) {
	gift.Title = body.Title
	gift.Description = body.Description
	gift.URL = body.URL
	gift.Status = body.Status
	gift.Date = body.Date
}

// loadGift loads a gift of the caller's with its contacts.
func loadGift(r request, id uint) (models.Gift, *apperrors.AppError) {
	return loadOwned[models.Gift](r.db.Preload("Contacts", participantNames(r.userID)), r.userID, id, "Gift")
}

func listContactGifts(ctx context.Context, in *idInput) (*out[GiftList], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	contact, appErr := loadOwned[models.Contact](r.db, r.userID, in.ID, "Contact")
	if appErr != nil {
		return nil, appErr
	}
	var gifts []models.Gift
	if err := r.db.Preload("Contacts", participantNames(r.userID)).
		Where("gifts.user_id = ? AND gifts.id IN (SELECT gift_id FROM gift_contacts WHERE contact_id = ?)", r.userID, contact.ID).
		Order("gifts.date DESC, gifts.id DESC").
		Find(&gifts).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve gifts").WithError(err)
	}
	return respond(GiftList{Gifts: mapSlice(gifts, toGift)}), nil
}

func createGift(ctx context.Context, in *giftBodyInput) (*out[Gift], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	contacts, err := participants(r, in.Body.ContactIDs)
	if err != nil {
		return nil, err
	}
	gift := models.Gift{UserID: r.userID}
	applyGiftBody(&gift, &in.Body)
	// The gift and its contacts are saved together or not at all.
	if err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&gift).Error; err != nil {
			return err
		}
		return tx.Model(&gift).Omit("Contacts.*").Association("Contacts").Append(contacts)
	}); err != nil {
		return nil, apperrors.ErrDatabase("Failed to save gift").WithError(err)
	}
	saved := toGift(gift)
	go services.TriggerWebhooks(r.db, r.cfg(), r.userID, "gift.created", saved, r.clock())
	return respond(saved), nil
}

func getGift(ctx context.Context, in *idInput) (*out[Gift], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	gift, appErr := loadGift(r, in.ID)
	if appErr != nil {
		return nil, appErr
	}
	return respond(toGift(gift)), nil
}

func updateGift(ctx context.Context, in *idGiftBodyInput) (*out[Gift], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	gift, appErr := loadOwned[models.Gift](r.db, r.userID, in.ID, "Gift")
	if appErr != nil {
		return nil, appErr
	}
	contacts, err := participants(r, in.Body.ContactIDs)
	if err != nil {
		return nil, err
	}
	applyGiftBody(&gift, &in.Body)
	// The contacts and the gift change together or not at all.
	if err := r.db.Transaction(func(tx *gorm.DB) error {
		// First, so that a gift deleted since it was loaded gets no links.
		if err := updateLoaded(tx, &gift); err != nil {
			return err
		}
		// A contact in the trash is no choice in the app, so the gift stays theirs:
		// only the links to the other contacts are replaced.
		if err := tx.Exec("DELETE FROM gift_contacts WHERE gift_id = ? AND contact_id IN (SELECT id FROM contacts WHERE user_id = ? AND deleted_at IS NULL)", gift.ID, r.userID).Error; err != nil {
			return err
		}
		return tx.Model(&gift).Omit("Contacts.*").Association("Contacts").Append(contacts)
	}); err != nil {
		return nil, saveError(err, "Gift", "Failed to save gift")
	}
	gift, appErr = loadGift(r, in.ID)
	if appErr != nil {
		return nil, appErr
	}
	saved := toGift(gift)
	go services.TriggerWebhooks(r.db, r.cfg(), r.userID, "gift.updated", saved, r.clock())
	return respond(saved), nil
}

func deleteGift(ctx context.Context, in *idInput) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	gift, appErr := loadOwned[models.Gift](r.db, r.userID, in.ID, "Gift")
	if appErr != nil {
		return nil, appErr
	}
	// A deleted gift is not brought back: its row and its links to contacts are removed.
	if err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("DELETE FROM gift_contacts WHERE gift_id = ?", gift.ID).Error; err != nil {
			return err
		}
		return tx.Unscoped().Delete(&gift).Error
	}); err != nil {
		return nil, apperrors.ErrDatabase("Failed to delete gift").WithError(err)
	}
	go services.TriggerWebhooks(r.db, r.cfg(), r.userID, "gift.deleted", gin.H{"id": gift.ID}, r.clock())
	return respond(MessageBody{Message: "Gift deleted"}), nil
}
