package controllers

import (
	"context"
	"errors"
	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/logger"
	"meerkat/models"
	"meerkat/services"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// RegisterActivityOperations adds the activity operations to a, the authenticated API.
func RegisterActivityOperations(a huma.API) {
	tags := []string{"activities"}
	api.Register(a, huma.Operation{
		OperationID: "list-contact-activities", Method: http.MethodGet, Path: "/contacts/{id}/activities",
		Summary: "List the activities a contact took part in", Tags: tags,
	}, listContactActivities)
	api.Register(a, huma.Operation{
		OperationID: "add-contact-to-activities", Method: http.MethodPost, Path: "/contacts/{id}/activities",
		Summary: "Add a contact to existing activities", Tags: tags,
		Description: "The contact joins those who already took part; of the activities themselves only UpdatedAt changes. " +
			"An activity the contact is already in stays as it is. All of them are changed or, on an error, none.",
	}, addContactToActivities)
	api.Register(a, huma.Operation{
		OperationID: "create-activity", Method: http.MethodPost, Path: "/activities",
		Summary: "Add an activity", Tags: tags,
	}, createActivity)
	api.Register(a, huma.Operation{
		OperationID: "list-activities", Method: http.MethodGet, Path: "/activities",
		Summary: "List the activities, the latest first, with search, date range and paging", Tags: tags,
	}, listActivities)
	api.Register(a, huma.Operation{
		OperationID: "get-activity", Method: http.MethodGet, Path: "/activities/{id}",
		Summary: "Get an activity and the contacts who took part", Tags: tags,
	}, getActivity)
	api.Register(a, huma.Operation{
		OperationID: "update-activity", Method: http.MethodPut, Path: "/activities/{id}",
		Summary: "Replace an activity's details", Tags: tags,
		Description: "Every field is replaced: a description, location or end date left out is removed. " +
			"The contacts are the exception; left out, they stay.",
	}, updateActivity)
	api.Register(a, huma.Operation{
		OperationID: "delete-activity", Method: http.MethodDelete, Path: "/activities/{id}",
		Summary: "Delete an activity", Tags: tags,
	}, deleteActivity)
}

// ActivityBody is the request body that creates or replaces an activity.
type ActivityBody struct {
	api.AcceptUnknownFields
	Title       string     `json:"title" validate:"required,min=1,max=200" maxLength:"200"`
	Description string     `json:"description,omitempty" validate:"max=2000" maxLength:"2000"`
	Location    string     `json:"location,omitempty" validate:"max=300" maxLength:"300"`
	Date        time.Time  `json:"date" validate:"required"`
	EndDate     *time.Time `json:"end_date,omitempty" nullable:"true" doc:"Last day of an activity that spans several days. Not before date; on the same day it is dropped."`
	ContactIDs  []uint     `json:"contact_ids" required:"false" maxItems:"1000" doc:"The contacts who took part. On update, left out or null keeps them and an empty list removes them all."`
}

func (b *ActivityBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, b)
}

// ActivityContact is a contact who took part in an activity.
type ActivityContact struct {
	ID        uint     `json:"ID"`
	Firstname string   `json:"firstname"`
	Lastname  string   `json:"lastname"`
	Nickname  string   `json:"nickname"`
	Circles   []string `json:"circles" nullable:"false"`
}

// Activity is something done with one or more contacts.
type Activity struct {
	ID          uint              `json:"ID"`
	CreatedAt   time.Time         `json:"CreatedAt"`
	UpdatedAt   time.Time         `json:"UpdatedAt"`
	Title       string            `json:"title"`
	Description string            `json:"description"`
	Location    string            `json:"location"`
	Date        time.Time         `json:"date"`
	EndDate     *time.Time        `json:"end_date" nullable:"true" doc:"Last day of an activity that spans several days"`
	Image       string            `json:"image" deprecated:"true" doc:"File name of the activity's first image, empty when it has none. Served by GET /activities/{id}/image. Use image_ids."`
	ImageIDs    []uint            `json:"image_ids" nullable:"false" doc:"The activity's images, in order. Served by GET /images/{id}."`
	Contacts    []ActivityContact `json:"contacts,omitempty" nullable:"false" doc:"The contacts who took part. Left out when there are none, and where the list was not asked for."`
}

func toActivity(a models.Activity) Activity {
	activity := Activity{
		ID: a.ID, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
		Title: a.Title, Description: a.Description, Location: a.Location,
		Date: a.Date, EndDate: a.EndDate, Image: a.Image, ImageIDs: mapSlice(a.ImageIDs, same),
	}
	for _, c := range a.Contacts {
		activity.Contacts = append(activity.Contacts, toActivityContact(c))
	}
	return activity
}

func toActivityContact(c models.Contact) ActivityContact {
	return ActivityContact{ID: c.ID, Firstname: c.Firstname, Lastname: c.Lastname, Nickname: c.Nickname, Circles: mapSlice(c.Circles, same)}
}

// ActivitySaved is the response to creating an activity.
type ActivitySaved struct {
	Message  string   `json:"message"`
	Activity Activity `json:"activity"`
}

// ActivityList is the list of a contact's activities.
type ActivityList struct {
	Activities []Activity `json:"activities" nullable:"false"`
}

// ActivityPage is one page of activities.
type ActivityPage struct {
	Activities []Activity `json:"activities" nullable:"false"`
	Total      int64      `json:"total"`
	Page       int        `json:"page"`
	Limit      int        `json:"limit"`
}

type activityBodyInput struct {
	Body ActivityBody
}

type idActivityBodyInput struct {
	ID   uint `path:"id" minimum:"1"`
	Body ActivityBody
}

type listActivitiesInput struct {
	// Strings, so a value that does not parse falls back to its default instead of failing.
	Page     string `query:"page" doc:"Page number, from 1 (default 1)"`
	Limit    string `query:"limit" doc:"Page size, 1 to 100 (default 25)"`
	Include  string `query:"include" doc:"Set to contacts to get each activity's contacts too"`
	Search   string `query:"search" doc:"Words found in the title, description or location, or in the name of a contact who took part"`
	FromDate string `query:"fromDate" doc:"First day, YYYY-MM-DD; ignored when not a date. An activity over several days matches on any of them"`
	ToDate   string `query:"toDate" doc:"Last day, inclusive, YYYY-MM-DD; ignored when not a date"`
}

// activityEndDate is the end date to store for the body, or an error when it is
// before the date.
func activityEndDate(body *ActivityBody) (*time.Time, error) {
	endDate, ok := models.ActivityEndDate(body.Date, body.EndDate)
	if !ok {
		return nil, apperrors.ErrInvalidInput("end_date", "must not be before date")
	}
	return endDate, nil
}

// participantNames loads a contact as an activity shows it.
func participantNames(userID uint) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		return db.Select("ID", "Firstname", "Lastname", "Nickname", "Circles").Where("user_id = ?", userID)
	}
}

// participants loads the caller's contacts with these ids; nil for none. Every id
// has to be one of theirs; one given twice counts once.
func participants(r request, ids []uint) ([]models.Contact, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	var contacts []models.Contact
	if err := r.db.Where("user_id = ? AND id IN ?", r.userID, ids).Find(&contacts).Error; err != nil {
		logger.FromContext(r.c).Error().Err(err).Uints("contact_ids", ids).Msg("Error finding contacts with IDs")
		return nil, apperrors.ErrDatabase("Failed to find contacts").WithError(err)
	}
	if len(contacts) != len(ids) {
		return nil, apperrors.ErrNotFound("One or more contacts")
	}
	return contacts, nil
}

func createActivity(ctx context.Context, in *activityBodyInput) (*out[ActivitySaved], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	endDate, err := activityEndDate(&in.Body)
	if err != nil {
		return nil, err
	}
	contacts, err := participants(r, in.Body.ContactIDs)
	if err != nil {
		return nil, err
	}

	activity := models.Activity{
		UserID: r.userID, Title: in.Body.Title, Date: in.Body.Date, EndDate: endDate,
		Description: in.Body.Description, Location: in.Body.Location, ImageIDs: []uint{},
	}
	// The activity and its participants are saved together or not at all.
	if txErr := r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&activity).Error; err != nil {
			return err
		}
		if len(contacts) == 0 {
			return nil
		}
		return tx.Model(&activity).Association("Contacts").Append(contacts)
	}); txErr != nil {
		logger.FromContext(r.c).Error().Err(txErr).Msg("Error saving activity to database")
		return nil, apperrors.ErrDatabase("Failed to save activity").WithError(txErr)
	}

	go services.TriggerWebhooks(r.db, r.cfg(), r.userID, "activity.created", activity, r.clock())
	return respond(ActivitySaved{Message: "Activity created successfully", Activity: toActivity(activity)}), nil
}

func getActivity(ctx context.Context, in *idInput) (*out[Activity], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	activity, appErr := loadOwned[models.Activity](r.db.Preload("Contacts", participantNames(r.userID)), r.userID, in.ID, "Activity")
	if appErr != nil {
		return nil, appErr
	}
	activities := []models.Activity{activity}
	if err := loadActivityImages(r, activities); err != nil {
		return nil, err
	}
	return respond(toActivity(activities[0])), nil
}

func listActivities(ctx context.Context, in *listActivitiesInput) (*out[ActivityPage], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	pagination := paginationOf(in.Page, in.Limit)
	search := strings.ToLower(strings.TrimSpace(in.Search))

	baseQuery := r.db.Model(&models.Activity{}).Where("activities.user_id = ?", r.userID)
	if from, err := time.Parse("2006-01-02", in.FromDate); err == nil {
		// An activity over several days matches on any of them.
		baseQuery = baseQuery.Where("(activities.date >= ? OR activities.end_date >= ?)", from, from)
	}
	if to, err := time.Parse("2006-01-02", in.ToDate); err == nil {
		baseQuery = baseQuery.Where("activities.date < ?", to.AddDate(0, 0, 1)) // through the whole last day
	}

	if match, ok := ftsMatch(search); ok {
		// The activity's own text, or the name of a contact linked to it
		baseQuery = baseQuery.Where(
			"activities.id IN (SELECT rowid FROM activities_fts WHERE activities_fts MATCH ?)"+
				" OR activities.id IN (SELECT activity_contacts.activity_id FROM activity_contacts"+
				" JOIN contacts ON contacts.id = activity_contacts.contact_id AND contacts.user_id = ? AND contacts.deleted_at IS NULL"+
				" WHERE contacts.id IN (SELECT rowid FROM contacts_fts WHERE contacts_fts MATCH ?))",
			match, r.userID, "{firstname lastname nickname} : ("+match+")")
	} else if search != "" {
		baseQuery = baseQuery.
			Select("DISTINCT activities.*").
			Joins("LEFT JOIN activity_contacts ON activity_contacts.activity_id = activities.id").
			Joins("LEFT JOIN contacts ON contacts.id = activity_contacts.contact_id AND contacts.user_id = ? AND contacts.deleted_at IS NULL", r.userID).
			Where(likeAny(
				"LOWER(activities.title)",
				"LOWER(activities.description)",
				"LOWER(activities.location)",
				"LOWER(COALESCE(contacts.firstname, ''))",
				"LOWER(COALESCE(contacts.lastname, ''))",
				"LOWER(COALESCE(contacts.nickname, ''))",
			), searchArg(search))
	}

	var total int64
	if err := baseQuery.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to count activities").WithError(err)
	}

	query := baseQuery.Session(&gorm.Session{}).
		Order("activities.date DESC, activities.id DESC").
		Limit(pagination.Limit).
		Offset(pagination.Offset)
	if in.Include == "contacts" {
		query = query.Preload("Contacts", participantNames(r.userID))
	}
	var activities []models.Activity
	if err := query.Find(&activities).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve activities").WithError(err)
	}
	if err := loadActivityImages(r, activities); err != nil {
		return nil, err
	}
	return respond(ActivityPage{
		Activities: mapSlice(activities, toActivity), Total: total, Page: pagination.Page, Limit: pagination.Limit,
	}), nil
}

func updateActivity(ctx context.Context, in *idActivityBodyInput) (*out[Activity], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	activity, appErr := loadOwned[models.Activity](r.db.Preload("Contacts", "contacts.user_id = ?", r.userID), r.userID, in.ID, "Activity")
	if appErr != nil {
		return nil, appErr
	}

	activity.Title = in.Body.Title
	activity.Description = in.Body.Description
	activity.Location = in.Body.Location
	activity.Date = in.Body.Date
	if activity.EndDate, err = activityEndDate(&in.Body); err != nil {
		return nil, err
	}
	contacts, err := participants(r, in.Body.ContactIDs)
	if err != nil {
		return nil, err
	}

	// The participants and the activity change together or not at all.
	if err := r.db.Transaction(func(tx *gorm.DB) error {
		// First, so that an activity deleted since it was loaded gets no links.
		if err := updateLoaded(tx, &activity); err != nil {
			return err
		}
		if in.Body.ContactIDs == nil {
			return nil
		}
		// A contact in the trash is no choice in the app, so it stays a participant
		// and is one again when it is restored: only the links to the other
		// contacts are replaced (as for a gift, see updateGift).
		if err := tx.Exec("DELETE FROM activity_contacts WHERE activity_id = ? AND contact_id IN (SELECT id FROM contacts WHERE user_id = ? AND deleted_at IS NULL)", activity.ID, r.userID).Error; err != nil {
			return err
		}
		// Append writes a link for every contact the activity holds, so the ones it
		// was loaded with go first. Omit: the contacts themselves are not saved,
		// which would run each one's hooks.
		activity.Contacts = nil
		return tx.Model(&activity).Omit("Contacts.*").Association("Contacts").Append(contacts)
	}); err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			logger.FromContext(r.c).Error().Err(err).Msg("Error saving activity")
		}
		return nil, saveError(err, "Activity", "Failed to save activity")
	}

	// Reload the activity with its contacts, for the response and the webhook.
	if err := r.db.Preload("Contacts", "contacts.user_id = ?", r.userID).Where("user_id = ?", r.userID).First(&activity, "id = ?", in.ID).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to reload activity").WithError(err)
	}
	activities := []models.Activity{activity}
	if err := loadActivityImages(r, activities); err != nil {
		return nil, err
	}
	activity = activities[0]

	go services.TriggerWebhooks(r.db, r.cfg(), r.userID, "activity.updated", activity, r.clock())
	return respond(toActivity(activity)), nil
}

func deleteActivity(ctx context.Context, in *idInput) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	activity, appErr := loadOwned[models.Activity](r.db, r.userID, in.ID, "Activity")
	if appErr != nil {
		return nil, appErr
	}
	if err := deleteWithImages(r, &activity, models.ImageOfActivity, activity.ID); err != nil {
		return nil, apperrors.ErrDatabase("Failed to delete activity").WithError(err)
	}

	go services.TriggerWebhooks(r.db, r.cfg(), r.userID, "activity.deleted", gin.H{"id": activity.ID}, r.clock())
	return respond(MessageBody{Message: "Activity deleted"}), nil
}

func listContactActivities(ctx context.Context, in *idInput) (*out[ActivityList], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	contact, appErr := loadOwned[models.Contact](r.db, r.userID, in.ID, "Contact")
	if appErr != nil {
		return nil, appErr
	}

	var activities []models.Activity
	if err := r.db.Preload("Contacts", participantNames(r.userID)).
		Model(&models.Activity{}).
		Where("activities.user_id = ?", r.userID).
		Joins("JOIN activity_contacts ON activities.id = activity_contacts.activity_id").
		Where("activity_contacts.contact_id = ?", contact.ID).
		Find(&activities).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve activities for contact").WithError(err)
	}
	if err := loadActivityImages(r, activities); err != nil {
		return nil, err
	}
	return respond(ActivityList{Activities: mapSlice(activities, toActivity)}), nil
}

type contactActivitiesInput struct {
	ID   uint `path:"id" minimum:"1"`
	Body struct {
		api.AcceptUnknownFields
		ActivityIDs []uint `json:"activity_ids" nullable:"false" minItems:"1" maxItems:"100" doc:"The activities the contact took part in too"`
	}
}

// addContactToActivities only adds links. Sending each activity back with a longer
// contact list would undo whatever was changed in it since the caller loaded it.
func addContactToActivities(ctx context.Context, in *contactActivitiesInput) (*out[ActivityList], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	ids := slices.Compact(slices.Sorted(slices.Values(in.Body.ActivityIDs)))

	var activities []models.Activity
	var joined []uint
	if err := r.db.Transaction(func(tx *gorm.DB) error {
		contact, appErr := loadOwned[models.Contact](tx, r.userID, in.ID, "Contact")
		if appErr != nil {
			return appErr
		}
		var found int64
		if err := tx.Model(&models.Activity{}).Where("user_id = ? AND id IN ?", r.userID, ids).Count(&found).Error; err != nil {
			return err
		}
		if found != int64(len(ids)) {
			return apperrors.ErrNotFound("One or more activities")
		}
		for _, id := range ids {
			result := tx.Exec("INSERT INTO activity_contacts (activity_id, contact_id) VALUES (?, ?) ON CONFLICT DO NOTHING", id, contact.ID)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected > 0 {
				joined = append(joined, id)
			}
		}
		if len(joined) > 0 {
			if err := tx.Model(&models.Activity{}).Where("user_id = ? AND id IN ?", r.userID, joined).
				Update("updated_at", r.clock().Now()).Error; err != nil {
				return err
			}
		}
		return tx.Preload("Contacts", "contacts.user_id = ?", r.userID).
			Where("user_id = ? AND id IN ?", r.userID, ids).Order("date DESC, id DESC").Find(&activities).Error
	}); err != nil {
		var appErr *apperrors.AppError
		if errors.As(err, &appErr) {
			return nil, appErr
		}
		logger.FromContext(r.c).Error().Err(err).Msg("Error adding contact to activities")
		return nil, apperrors.ErrDatabase("Failed to add the contact to the activities").WithError(err)
	}
	if err := loadActivityImages(r, activities); err != nil {
		return nil, err
	}

	for _, activity := range activities {
		if slices.Contains(joined, activity.ID) {
			go services.TriggerWebhooks(r.db, r.cfg(), r.userID, "activity.updated", activity, r.clock())
		}
	}
	return respond(ActivityList{Activities: mapSlice(activities, toActivity)}), nil
}
