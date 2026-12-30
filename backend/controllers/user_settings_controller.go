package controllers

import (
	"context"
	"errors"
	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/middleware"
	"meerkat/models"
	"meerkat/phone"
	"meerkat/services"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// RegisterUserSettingsOperations adds the operations on the caller's own account and
// preferences to a, the authenticated API.
func RegisterUserSettingsOperations(a huma.API) {
	tags := []string{"user settings"}
	api.Register(a, huma.Operation{
		OperationID: "get-current-user", Method: http.MethodGet, Path: "/users/me",
		Summary: "Get the signed-in user and their preferences", Tags: tags,
	}, getCurrentUser)
	api.Register(a, huma.Operation{
		OperationID: "change-password", Method: http.MethodPost, Path: "/users/change-password",
		Summary: "Change the password", Tags: tags,
		Description: "Needs the current password. Refused in demo mode.",
	}, changePassword)
	api.Register(a, huma.Operation{
		OperationID: "update-language", Method: http.MethodPatch, Path: "/users/language",
		Summary: "Set the language of the interface and emails", Tags: tags,
	}, updateLanguage)
	api.Register(a, huma.Operation{
		OperationID: "update-date-format", Method: http.MethodPatch, Path: "/users/date-format",
		Summary: "Set how dates are shown", Tags: tags,
	}, updateDateFormat)
	api.Register(a, huma.Operation{
		OperationID: "get-default-country", Method: http.MethodGet, Path: "/users/default-country",
		Summary: "Get the default phone country and the countries to choose from", Tags: tags,
	}, getDefaultCountry)
	api.Register(a, huma.Operation{
		OperationID: "update-default-country", Method: http.MethodPatch, Path: "/users/default-country",
		Summary: "Set the default phone country", Tags: tags,
		Description: "Phone numbers without a country code are read in it. Numbers already converted do not change.",
	}, updateDefaultCountry)
	api.Register(a, huma.Operation{
		OperationID: "get-custom-field-names", Method: http.MethodGet, Path: "/users/custom-fields",
		Summary: "List the names of the custom contact fields", Tags: tags,
	}, getCustomFieldNames)
	api.Register(a, huma.Operation{
		OperationID: "update-custom-field-names", Method: http.MethodPatch, Path: "/users/custom-fields",
		Summary: "Replace the names of the custom contact fields", Tags: tags,
		Description: "A contact keeps the values of a field whose name is removed; they are no longer shown.",
	}, updateCustomFieldNames)
	api.Register(a, huma.Operation{
		OperationID: "get-enabled-contact-fields", Method: http.MethodGet, Path: "/users/enabled-contact-fields",
		Summary: "List which optional contact fields are shown", Tags: tags,
	}, getEnabledContactFields)
	api.Register(a, huma.Operation{
		OperationID: "update-enabled-contact-fields", Method: http.MethodPatch, Path: "/users/enabled-contact-fields",
		Summary: "Set which optional contact fields are shown", Tags: tags,
	}, updateEnabledContactFields)
	api.Register(a, huma.Operation{
		OperationID: "update-contact-field-display", Method: http.MethodPatch, Path: "/users/contact-field-display",
		Summary: "Set whether a contact's empty fields are hidden", Tags: tags,
	}, updateContactFieldDisplay)
	api.Register(a, huma.Operation{
		OperationID: "update-hidden-contact-tabs", Method: http.MethodPatch, Path: "/users/hidden-contact-tabs",
		Summary: "Set which optional tabs of a contact's page are hidden", Tags: tags,
		Description: "A hidden tab keeps its data. Read the setting from GET /users/me.",
	}, updateHiddenContactTabs)
	api.Register(a, huma.Operation{
		OperationID: "update-mcp", Method: http.MethodPatch, Path: "/users/mcp",
		Summary: "Turn the MCP endpoint on or off", Tags: tags,
		Description: "While off, which is the default, POST /mcp refuses the user's API tokens. Needs the session: an API token cannot let itself in.",
		Security:    []map[string][]string{{"sessionCookie": {}}},
	}, updateMCP)
	api.Register(a, huma.Operation{
		OperationID: "update-carddav-deceased", Method: http.MethodPatch, Path: "/users/carddav-deceased",
		Summary: "Set whether the CardDAV server leaves deceased contacts out", Tags: tags,
		Description: "While on, a deceased contact is not in the address book the user's devices sync, and a device that has it removes it at its next sync. The contact stays in Meerkat.",
	}, updateCardDAVDeceased)
	api.Register(a, huma.Operation{
		OperationID: "set-self-contact", Method: http.MethodPut, Path: "/users/self-contact",
		Summary: "Mark a contact as the user themself", Tags: tags,
		Description: "There is one such contact at most: marking one takes the mark off any other.",
	}, setSelfContact)
	api.Register(a, huma.Operation{
		OperationID: "clear-self-contact", Method: http.MethodDelete, Path: "/users/self-contact",
		Summary: "Take the mark off the contact that is the user themself", Tags: tags,
		Description: "The contact stays as it is.",
	}, clearSelfContact)

	for _, f := range []circleFilter{carddavCircleFilter, birthdayCircleFilter} {
		api.Register(a, huma.Operation{
			OperationID: "get-" + f.name + "-circle-filter", Method: http.MethodGet, Path: "/users/" + f.name + "-circle-filter",
			Summary: "Get which circles " + f.limits, Tags: tags,
		}, func(ctx context.Context, _ *struct{}) (*out[CircleFilter], error) { return f.get(ctx) })
		api.Register(a, huma.Operation{
			OperationID: "update-" + f.name + "-circle-filter", Method: http.MethodPatch, Path: "/users/" + f.name + "-circle-filter",
			Summary: "Set which circles " + f.limits, Tags: tags,
		}, func(ctx context.Context, in *struct{ Body CircleFilterBody }) (*out[CircleFilter], error) {
			return f.update(ctx, &in.Body)
		})
	}
}

// CurrentUser is the signed-in user with their preferences.
type CurrentUser struct {
	ID                     uint      `json:"id"`
	Username               string    `json:"username"`
	Email                  string    `json:"email"`
	Language               string    `json:"language"`
	DateFormat             string    `json:"date_format"`
	DefaultCountry         *string   `json:"default_country" nullable:"true" doc:"The default phone country; null when never chosen, empty when chosen to be none"`
	IsAdmin                bool      `json:"is_admin"`
	CreatedAt              time.Time `json:"created_at"`
	UpdatedAt              time.Time `json:"updated_at"`
	CustomFieldNames       []string  `json:"custom_field_names" nullable:"false"`
	EnabledContactFields   []string  `json:"enabled_contact_fields" nullable:"true" doc:"The optional contact fields that are shown; null when never set, which means the default set"`
	HideEmptyContactFields bool      `json:"hide_empty_contact_fields"`
	HiddenContactTabs      []string  `json:"hidden_contact_tabs" nullable:"false" doc:"The optional tabs of a contact's page that are switched off"`
	SelfContactID          *uint     `json:"self_contact_id" nullable:"true" doc:"The contact marked as the user themself"`
	MCPEnabled             bool      `json:"mcp_enabled" doc:"Whether the MCP endpoint answers the user's API tokens"`
	CardDAVHideDeceased    bool      `json:"carddav_hide_deceased" doc:"Whether the built-in CardDAV server leaves deceased contacts out"`
	DemoMode               bool      `json:"demo_mode" doc:"The server refuses uploads and password changes in demo mode"`
}

// currentUser loads the caller's user row. Without one the session is of a deleted
// account.
func currentUser(r request) (models.User, error) {
	var user models.User
	if err := r.db.First(&user, r.userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return user, apperrors.ErrNotFound("User")
		}
		return user, apperrors.ErrDatabase("query user").WithError(err)
	}
	return user, nil
}

func getCurrentUser(ctx context.Context, _ *struct{}) (*out[CurrentUser], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	user, err := currentUser(r)
	if err != nil {
		return nil, err
	}
	return respond(CurrentUser{
		ID: user.ID, Username: user.Username, Email: user.Email, Language: user.Language, DateFormat: user.DateFormat,
		DefaultCountry: user.DefaultCountry,
		IsAdmin:        user.IsAdmin, CreatedAt: user.CreatedAt, UpdatedAt: user.UpdatedAt,
		CustomFieldNames: mapSlice(user.CustomFieldNames, same), EnabledContactFields: user.EnabledContactFields,
		HideEmptyContactFields: user.HideEmptyContactFields, HiddenContactTabs: mapSlice(user.HiddenContactTabs, same),
		SelfContactID: user.SelfContactID, MCPEnabled: user.MCPEnabled, CardDAVHideDeceased: user.CardDAVHideDeceased,
		DemoMode: r.cfg().DemoMode,
	}), nil
}

// updateOwnColumns writes columns of the caller's user row. The caller is identified
// by id: the username in a session token goes stale when an admin renames the account,
// and API tokens carry none. Writing only these columns also never rewrites the
// password hash or reset token with a stale copy.
func updateOwnColumns(r request, values map[string]any) error {
	result := r.db.Model(&models.User{}).Where("id = ?", r.userID).Updates(values)
	if result.Error != nil {
		return apperrors.ErrDatabase("update user").WithError(result.Error)
	}
	if result.RowsAffected == 0 {
		return apperrors.ErrUnauthorized("Authentication required")
	}
	return nil
}

// LanguageBody is the request body that sets the language.
type LanguageBody struct {
	api.AcceptUnknownFields
	Language string `json:"language" validate:"required,oneof=en de it es fr zh" enum:"en,de,it,es,fr,zh"`
}

func (b *LanguageBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, b)
}

// LanguageSaved is the response to setting the language.
type LanguageSaved struct {
	Message  string `json:"message"`
	Language string `json:"language"`
}

func updateLanguage(ctx context.Context, in *struct{ Body LanguageBody }) (*out[LanguageSaved], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	if err := updateOwnColumns(r, map[string]any{"language": in.Body.Language}); err != nil {
		return nil, err
	}
	return respond(LanguageSaved{Message: "Language updated successfully", Language: in.Body.Language}), nil
}

// DateFormatBody is the request body that sets the date format.
type DateFormatBody struct {
	api.AcceptUnknownFields
	DateFormat string `json:"date_format" validate:"required,oneof=eu us iso" enum:"eu,us,iso" doc:"eu: 31.12.2026, us: 12/31/2026, iso: 2026-12-31"`
}

func (b *DateFormatBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, b)
}

// DateFormatSaved is the response to setting the date format.
type DateFormatSaved struct {
	Message    string `json:"message"`
	DateFormat string `json:"date_format"`
}

func updateDateFormat(ctx context.Context, in *struct{ Body DateFormatBody }) (*out[DateFormatSaved], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	if err := updateOwnColumns(r, map[string]any{"date_format": in.Body.DateFormat}); err != nil {
		return nil, err
	}
	return respond(DateFormatSaved{Message: "Date format updated successfully", DateFormat: in.Body.DateFormat}), nil
}

// DefaultCountrySettings is the default phone country and what it can be set to.
type DefaultCountrySettings struct {
	DefaultCountry *string  `json:"default_country" nullable:"true" doc:"null when never chosen, empty when chosen to be none"`
	Countries      []string `json:"countries" nullable:"false"`
}

func getDefaultCountry(ctx context.Context, _ *struct{}) (*out[DefaultCountrySettings], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	user, err := currentUser(r)
	if err != nil {
		return nil, err
	}
	return respond(DefaultCountrySettings{DefaultCountry: user.DefaultCountry, Countries: phone.Regions()}), nil
}

// DefaultCountryBody is the request body that sets the default phone country.
type DefaultCountryBody struct {
	api.AcceptUnknownFields
	DefaultCountry string `json:"default_country" doc:"Two-letter country code, or empty for none"`
}

func (b *DefaultCountryBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	if b.DefaultCountry == "" || phone.IsRegion(b.DefaultCountry) {
		return nil
	}
	return []error{&huma.ErrorDetail{Location: prefix.With("default_country"),
		Message: "must be a two-letter country code or empty", Value: b.DefaultCountry}}
}

// DefaultCountrySaved is the response to setting the default phone country.
type DefaultCountrySaved struct {
	Message        string `json:"message"`
	DefaultCountry string `json:"default_country"`
}

func updateDefaultCountry(ctx context.Context, in *struct{ Body DefaultCountryBody }) (*out[DefaultCountrySaved], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	if err := updateOwnColumns(r, map[string]any{"default_country": in.Body.DefaultCountry}); err != nil {
		return nil, err
	}
	if _, err := services.RecomputePhones(r.db, r.userID); err != nil {
		return nil, apperrors.ErrDatabase("recompute phone numbers").WithError(err)
	}
	return respond(DefaultCountrySaved{Message: "Default country updated successfully", DefaultCountry: in.Body.DefaultCountry}), nil
}

// CustomFieldNamesBody is the request body that replaces the custom field names.
type CustomFieldNamesBody struct {
	api.AcceptUnknownFields
	Names []string `json:"names" required:"false" validate:"dive,max=100" doc:"The names, in the order they are shown. Each at most 100 characters"`
}

func (b *CustomFieldNamesBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, b)
}

// CustomFieldNames is the names of the user's custom contact fields.
type CustomFieldNames struct {
	CustomFieldNames []string `json:"custom_field_names" nullable:"false"`
}

// CustomFieldNamesSaved is the response to replacing the custom field names.
type CustomFieldNamesSaved struct {
	Message          string   `json:"message"`
	CustomFieldNames []string `json:"custom_field_names" nullable:"false"`
}

func getCustomFieldNames(ctx context.Context, _ *struct{}) (*out[CustomFieldNames], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	user, err := currentUser(r)
	if err != nil {
		return nil, err
	}
	return respond(CustomFieldNames{CustomFieldNames: mapSlice(user.CustomFieldNames, same)}), nil
}

func updateCustomFieldNames(ctx context.Context, in *struct{ Body CustomFieldNamesBody }) (*out[CustomFieldNamesSaved], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	user, err := currentUser(r)
	if err != nil {
		return nil, err
	}
	user.CustomFieldNames = in.Body.Names
	if err := r.db.Model(&user).Select("CustomFieldNames").Updates(&user).Error; err != nil {
		return nil, apperrors.ErrDatabase("update user").WithError(err)
	}
	return respond(CustomFieldNamesSaved{
		Message: "Custom field names updated successfully", CustomFieldNames: mapSlice(user.CustomFieldNames, same),
	}), nil
}

// EnabledContactFieldsBody is the request body that sets which optional contact
// fields are shown.
type EnabledContactFieldsBody struct {
	api.AcceptUnknownFields
	Fields []string `json:"fields" required:"false" validate:"dive,max=50" doc:"The fields to show. Left out or null means the default set"`
}

func (b *EnabledContactFieldsBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, b)
}

// EnabledContactFields is which optional contact fields are shown.
type EnabledContactFields struct {
	EnabledContactFields []string `json:"enabled_contact_fields" nullable:"true" doc:"null when never set, which means the default set"`
}

// EnabledContactFieldsSaved is the response to setting the shown contact fields.
type EnabledContactFieldsSaved struct {
	Message              string   `json:"message"`
	EnabledContactFields []string `json:"enabled_contact_fields" nullable:"true"`
}

func getEnabledContactFields(ctx context.Context, _ *struct{}) (*out[EnabledContactFields], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	user, err := currentUser(r)
	if err != nil {
		return nil, err
	}
	return respond(EnabledContactFields{EnabledContactFields: user.EnabledContactFields}), nil
}

func updateEnabledContactFields(ctx context.Context, in *struct{ Body EnabledContactFieldsBody }) (*out[EnabledContactFieldsSaved], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	user, err := currentUser(r)
	if err != nil {
		return nil, err
	}
	user.EnabledContactFields = in.Body.Fields
	// Only this column, so the password hash and OIDC fields are never rewritten.
	if err := r.db.Model(&user).Select("EnabledContactFields").Updates(&user).Error; err != nil {
		return nil, apperrors.ErrDatabase("update user").WithError(err)
	}
	return respond(EnabledContactFieldsSaved{
		Message: "Enabled contact fields updated successfully", EnabledContactFields: user.EnabledContactFields,
	}), nil
}

// ContactFieldDisplayBody is the request body that sets whether empty contact fields
// are hidden.
type ContactFieldDisplayBody struct {
	api.AcceptUnknownFields
	HideEmptyContactFields bool `json:"hide_empty_contact_fields"`
}

// ContactFieldDisplaySaved is the response to setting whether empty fields are hidden.
type ContactFieldDisplaySaved struct {
	Message                string `json:"message"`
	HideEmptyContactFields bool   `json:"hide_empty_contact_fields"`
}

func updateContactFieldDisplay(ctx context.Context, in *struct{ Body ContactFieldDisplayBody }) (*out[ContactFieldDisplaySaved], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	hide := in.Body.HideEmptyContactFields
	if err := updateOwnColumns(r, map[string]any{"hide_empty_contact_fields": hide}); err != nil {
		return nil, err
	}
	return respond(ContactFieldDisplaySaved{Message: "Contact field display updated successfully", HideEmptyContactFields: hide}), nil
}

// HiddenContactTabsBody is the request body that sets which optional tabs of a
// contact's page are hidden. A new optional tab is added to the enum here and to
// OPTIONAL_CONTACT_TABS in the frontend.
type HiddenContactTabsBody struct {
	api.AcceptUnknownFields
	Tabs []string `json:"tabs" validate:"max=20,dive,oneof=employment_history gifts" doc:"The tabs to hide; an empty list shows all of them"`
}

func (b *HiddenContactTabsBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, b)
}

// HiddenContactTabs is which optional tabs of a contact's page are hidden.
type HiddenContactTabs struct {
	HiddenContactTabs []string `json:"hidden_contact_tabs" nullable:"false"`
}

func updateHiddenContactTabs(ctx context.Context, in *struct{ Body HiddenContactTabsBody }) (*out[HiddenContactTabs], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	user, err := currentUser(r)
	if err != nil {
		return nil, err
	}
	user.HiddenContactTabs = mapSlice(in.Body.Tabs, same)
	// Only this column, so the password hash and OIDC fields are never rewritten.
	if err := r.db.Model(&user).Select("HiddenContactTabs").Updates(&user).Error; err != nil {
		return nil, apperrors.ErrDatabase("update user").WithError(err)
	}
	return respond(HiddenContactTabs{HiddenContactTabs: user.HiddenContactTabs}), nil
}

// MCPBody is the request body that turns the MCP endpoint on or off.
type MCPBody struct {
	api.AcceptUnknownFields
	MCPEnabled bool `json:"mcp_enabled"`
}

// MCPSaved is the response to turning the MCP endpoint on or off.
type MCPSaved struct {
	MCPEnabled bool `json:"mcp_enabled"`
}

func updateMCP(ctx context.Context, in *struct{ Body MCPBody }) (*out[MCPSaved], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	if r.c.GetBool("isAPIToken") {
		return nil, apperrors.ErrForbidden("The MCP server is turned on and off in the web app, not with an API token")
	}
	if err := updateOwnColumns(r, map[string]any{"mcp_enabled": in.Body.MCPEnabled}); err != nil {
		return nil, err
	}
	return respond(MCPSaved{MCPEnabled: in.Body.MCPEnabled}), nil
}

// CardDAVDeceasedBody is the request body that sets whether the built-in CardDAV server
// leaves deceased contacts out of the address book it shows the user's devices.
type CardDAVDeceasedBody struct {
	api.AcceptUnknownFields
	HideDeceased bool `json:"hide_deceased"`
}

// CardDAVDeceasedSaved is the response to setting it.
type CardDAVDeceasedSaved struct {
	HideDeceased bool `json:"hide_deceased"`
}

func updateCardDAVDeceased(ctx context.Context, in *struct{ Body CardDAVDeceasedBody }) (*out[CardDAVDeceasedSaved], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	if err := updateOwnColumns(r, map[string]any{"carddav_hide_deceased": in.Body.HideDeceased}); err != nil {
		return nil, err
	}
	return respond(CardDAVDeceasedSaved{HideDeceased: in.Body.HideDeceased}), nil
}

// SelfContactBody is the request body that marks a contact as the user themself.
// Taking the mark off is a DELETE, so a body without contact_id is refused.
type SelfContactBody struct {
	api.AcceptUnknownFields
	ContactID uint `json:"contact_id" validate:"required,min=1" minimum:"1"`
}

func (b *SelfContactBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, b)
}

// SelfContact is the contact marked as the user themself.
type SelfContact struct {
	SelfContactID *uint `json:"self_contact_id" nullable:"true" doc:"null when no contact is marked"`
}

func setSelfContact(ctx context.Context, in *struct{ Body SelfContactBody }) (*out[SelfContact], error) {
	return writeSelfContact(ctx, &in.Body.ContactID)
}

func clearSelfContact(ctx context.Context, _ *struct{}) (*out[SelfContact], error) {
	return writeSelfContact(ctx, nil)
}

// writeSelfContact sets or clears the "me" mark. The id lives on the user row, so
// marking a contact moves the mark off any other one.
func writeSelfContact(ctx context.Context, contactID *uint) (*out[SelfContact], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	err = r.db.Transaction(func(tx *gorm.DB) error {
		if contactID != nil {
			if _, appErr := loadOwned[models.Contact](tx, r.userID, *contactID, "Contact"); appErr != nil {
				return appErr
			}
		}
		r.db = tx
		return updateOwnColumns(r, map[string]any{"self_contact_id": contactID})
	})
	if err != nil {
		var appErr *apperrors.AppError
		if !errors.As(err, &appErr) {
			return nil, apperrors.ErrDatabase("update user").WithError(err)
		}
		return nil, appErr
	}
	return respond(SelfContact{SelfContactID: contactID}), nil
}

// circleFilter is one of the user's circle filters: where it is served, and the User
// fields it is stored in.
type circleFilter struct {
	name, limits            string
	modeField, circlesField string
	fields                  func(*models.User) (mode *string, circles *[]string)
}

var (
	carddavCircleFilter = circleFilter{
		"carddav", "the built-in CardDAV server shows the user's devices", "CardDAVCircleMode", "CardDAVCircles",
		func(u *models.User) (*string, *[]string) { return &u.CardDAVCircleMode, &u.CardDAVCircles },
	}
	birthdayCircleFilter = circleFilter{
		"birthday", "the upcoming birthdays come from", "BirthdayCircleMode", "BirthdayCircles",
		func(u *models.User) (*string, *[]string) { return &u.BirthdayCircleMode, &u.BirthdayCircles },
	}
)

// CircleFilterBody is the request body that sets a circle filter.
type CircleFilterBody struct {
	api.AcceptUnknownFields
	Mode    string   `json:"mode" validate:"required,oneof=all include exclude" enum:"all,include,exclude" doc:"all: every contact; include: only the contacts in these circles; exclude: all but those"`
	Circles []string `json:"circles" required:"false" maxItems:"200" validate:"max=200,dive,max=100" doc:"Needed, with at least one circle, unless mode is all. Compared without regard to case"`
}

func (b *CircleFilterBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, b)
}

// CircleFilter limits something to the contacts of some circles.
type CircleFilter struct {
	Mode    string   `json:"mode" enum:"all,include,exclude"`
	Circles []string `json:"circles" nullable:"false"`
}

func (f circleFilter) get(ctx context.Context) (*out[CircleFilter], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	user, err := currentUser(r)
	if err != nil {
		return nil, err
	}
	mode, circles := f.fields(&user)
	if *mode == "" {
		*mode = models.CircleFilterAll
	}
	return respond(CircleFilter{Mode: *mode, Circles: mapSlice(*circles, same)}), nil
}

func (f circleFilter) update(ctx context.Context, body *CircleFilterBody) (*out[CircleFilter], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	// Circles match case-insensitively, so "Family" and "family" are one entry.
	circles := []string{}
	for _, circle := range body.Circles {
		circle = strings.TrimSpace(circle)
		if circle != "" && !slices.ContainsFunc(circles, func(c string) bool { return strings.EqualFold(c, circle) }) {
			circles = append(circles, circle)
		}
	}
	// An empty include list would let nothing through (an empty address book on every
	// device); an empty exclude list is just "all" under another name. Both are almost
	// certainly mistakes.
	if body.Mode != models.CircleFilterAll && len(circles) == 0 {
		return nil, apperrors.ErrInvalidInput("circles", "Select at least one circle")
	}
	// "all" ignores the list, so don't store one that would look meaningful.
	if body.Mode == models.CircleFilterAll {
		circles = []string{}
	}

	var user models.User
	user.ID = r.userID
	mode, stored := f.fields(&user)
	*mode, *stored = body.Mode, circles
	result := r.db.Model(&user).Select(f.modeField, f.circlesField).Updates(&user)
	if result.Error != nil {
		return nil, apperrors.ErrDatabase("update user").WithError(result.Error)
	}
	if result.RowsAffected == 0 {
		return nil, apperrors.ErrUnauthorized("Authentication required")
	}
	return respond(CircleFilter{Mode: body.Mode, Circles: circles}), nil
}

// ChangePasswordBody is the request body that changes the password.
type ChangePasswordBody struct {
	api.AcceptUnknownFields
	CurrentPassword string `json:"current_password" validate:"required"`
	NewPassword     string `json:"new_password" validate:"required,min=8,strong_password" minLength:"8" doc:"At least 8 characters and not easy to guess. It has to differ from the current one"`
}

func (b *ChangePasswordBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, b)
}

func changePassword(ctx context.Context, in *struct{ Body ChangePasswordBody }) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	if r.cfg().DemoMode {
		return nil, apperrors.ErrForbidden("Password changes are disabled in demo mode")
	}

	var user models.User
	if err := r.db.First(&user, r.userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrUnauthorized("Authentication required")
		}
		return nil, apperrors.ErrDatabase("query user").WithError(err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(in.Body.CurrentPassword)); err != nil {
		return nil, apperrors.ErrInvalidInput("current_password", "Current password is incorrect")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(in.Body.NewPassword)); err == nil {
		return nil, apperrors.ErrInvalidInput("new_password", "New password must differ from current password")
	}

	hashedPassword, err := services.HashPassword(in.Body.NewPassword)
	if err != nil {
		if errors.Is(err, services.ErrPasswordTooLong) {
			return nil, apperrors.ErrValidation(err.Error())
		}
		return nil, apperrors.ErrInternal("Could not hash password").WithError(err)
	}

	user.Password = hashedPassword
	passwordChangedAt := r.clock().Now()
	user.PasswordChangedAt = &passwordChangedAt
	user.PasswordResetTokenHash = nil
	user.PasswordResetExpiresAt = nil
	user.PasswordResetRequestedAt = nil
	if err := r.db.Save(&user).Error; err != nil {
		return nil, apperrors.ErrDatabase("update user").WithError(err)
	}
	cfg := r.cfg()
	middleware.RenewSessionAfterPasswordChange(r.c, &cfg, user)
	return respond(MessageBody{Message: "Password updated successfully"}), nil
}
