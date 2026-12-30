package controllers

import (
	"context"
	"errors"
	"net/http"
	"reflect"

	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/services"

	"github.com/danielgtaylor/huma/v2"
	"gorm.io/gorm"
)

func registerPhoneReviewOperations(a huma.API, tags []string) {
	api.Register(a, huma.Operation{
		OperationID: "list-phone-reviews", Method: http.MethodGet, Path: "/contacts/phone-reviews",
		Summary: "List the phone numbers waiting for a decision", Tags: tags,
		Description: "A number without a country code, read in the default country, or two entries " +
			"with the same number and different labels (proposed equals value).",
	}, listPhoneReviews)
	api.Register(a, huma.Operation{
		OperationID: "accept-phone-review", Method: http.MethodPost, Path: "/contacts/phone-reviews/accept",
		Summary: "Convert a number to the proposed one, or settle a duplicate", Tags: tags,
		Description: "keep_both keeps the other entries with the same number; without it they are merged into this one.",
	}, acceptPhoneReview)
	api.Register(a, huma.Operation{
		OperationID: "reject-phone-review", Method: http.MethodPost, Path: "/contacts/phone-reviews/reject",
		Summary: "Keep a number as typed", Tags: tags,
		Description: "The proposal is not offered again for the same country.",
	}, rejectPhoneReview)
}

// PhoneReviewDecision rejects the proposal for one entry.
type PhoneReviewDecision struct {
	api.AcceptUnknownFields
	services.PhoneDecision
}

// PhoneReviewAcceptance accepts it.
type PhoneReviewAcceptance struct {
	api.AcceptUnknownFields
	services.PhoneAcceptance
}

// PhoneReviewList is the numbers waiting for a decision. It describes itself, because
// huma would call a list that is the whole response body nullable.
type PhoneReviewList []services.PhoneReview

func (PhoneReviewList) Schema(r huma.Registry) *huma.Schema {
	return &huma.Schema{Type: huma.TypeArray, Items: r.Schema(reflect.TypeFor[services.PhoneReview](), true, "PhoneReview")}
}

func listPhoneReviews(ctx context.Context, _ *struct{}) (*out[PhoneReviewList], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	items, err := services.PhoneReviews(r.db, r.userID)
	if err != nil {
		return nil, apperrors.ErrDatabase("Failed to list phone reviews").WithError(err)
	}
	return respond(PhoneReviewList(items)), nil
}

func acceptPhoneReview(ctx context.Context, in *struct{ Body PhoneReviewAcceptance }) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	contact, err := services.AcceptPhoneReview(r.db, r.userID, in.Body.PhoneAcceptance)
	if err != nil {
		return nil, phoneReviewError(err, "Failed to accept phone review")
	}
	go services.TriggerWebhooks(r.db, r.cfg(), r.userID, "contact.updated", contact, r.clock())
	return respond(MessageBody{Message: "Phone number updated"}), nil
}

func rejectPhoneReview(ctx context.Context, in *struct{ Body PhoneReviewDecision }) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	if err := services.RejectPhoneReview(r.db, r.userID, in.Body.PhoneDecision); err != nil {
		return nil, phoneReviewError(err, "Failed to reject phone review")
	}
	return respond(MessageBody{Message: "Phone number kept as typed"}), nil
}

func phoneReviewError(err error, message string) error {
	if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, services.ErrNoPhoneReview) {
		return apperrors.ErrNotFound("Phone review")
	}
	if errors.Is(err, services.ErrPhoneReviewChanged) {
		return apperrors.ErrConflict("The number has changed, reload the list")
	}
	return apperrors.ErrDatabase(message).WithError(err)
}
