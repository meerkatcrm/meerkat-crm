package controllers

import (
	"context"
	"errors"
	"meerkat/api"
	apperrors "meerkat/errors"
	"meerkat/models"
	"meerkat/services"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"gorm.io/gorm"
)

// RegisterCircleOperations adds the circle operations to a, the authenticated API.
// A circle is named in the body or the query, not the path: its name is free text.
func RegisterCircleOperations(a huma.API) {
	tags := []string{"circles"}
	api.Register(a, huma.Operation{
		OperationID: "list-circle-details", Method: http.MethodGet, Path: "/circles",
		Summary: "List the circles with their colour, description and number of contacts", Tags: tags,
		Description: "A circle exists when a contact is in it, or when it was created here. GET /contacts/circles lists the names only.",
	}, listCircleDetails)
	api.Register(a, huma.Operation{
		OperationID: "create-circle", Method: http.MethodPost, Path: "/circles", DefaultStatus: http.StatusCreated,
		Summary: "Create a circle that no contact is in yet", Tags: tags,
	}, createCircle)
	api.Register(a, huma.Operation{
		OperationID: "update-circle", Method: http.MethodPut, Path: "/circles",
		Summary: "Set a circle's colour and description, and rename it", Tags: tags,
		Description: "The colour and the description are replaced. With new_name the circle is renamed on every " +
			"contact and in the circle filters of the CardDAV server and the birthdays.",
	}, updateCircle)
	api.Register(a, huma.Operation{
		OperationID: "delete-circle", Method: http.MethodDelete, Path: "/circles",
		Summary: "Delete a circle and take every contact out of it", Tags: tags,
		Description: "The contacts themselves are kept.",
	}, deleteCircle)
}

// Circle is a circle of contacts.
type Circle struct {
	Name         string `json:"name"`
	Color        string `json:"color" doc:"A hex colour such as #1976d2; empty when the circle has none"`
	Description  string `json:"description"`
	ContactCount int    `json:"contact_count" doc:"The contacts in the circle; archived ones and those in the trash are not counted"`
}

// CircleList is the list of the user's circles.
type CircleList struct {
	Circles []Circle `json:"circles" nullable:"false"`
}

// CircleBody is the request body that creates a circle.
type CircleBody struct {
	api.AcceptUnknownFields
	Name        string `json:"name" validate:"required,min=1,max=100" maxLength:"100"`
	Color       string `json:"color,omitempty" validate:"omitempty,hexcolor" maxLength:"9" doc:"A hex colour such as #1976d2"`
	Description string `json:"description,omitempty" validate:"max=2000" maxLength:"2000"`
}

func (b *CircleBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	// Trimmed first, so a name of spaces is refused as a missing one.
	b.Name = strings.TrimSpace(b.Name)
	b.Color = strings.TrimSpace(b.Color)
	return api.ValidateBody(prefix, b)
}

// CircleUpdateBody is the request body that changes a circle.
type CircleUpdateBody struct {
	api.AcceptUnknownFields
	Name        string `json:"name" validate:"required,min=1,max=100" maxLength:"100" doc:"The circle to change. Compared without regard to case"`
	NewName     string `json:"new_name,omitempty" validate:"max=100" maxLength:"100" doc:"Renames the circle; left out, it keeps its name"`
	Color       string `json:"color,omitempty" validate:"omitempty,hexcolor" maxLength:"9" doc:"A hex colour such as #1976d2; left out, the circle has none"`
	Description string `json:"description,omitempty" validate:"max=2000" maxLength:"2000"`
}

func (b *CircleUpdateBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	b.Name = strings.TrimSpace(b.Name)
	b.NewName = strings.TrimSpace(b.NewName)
	b.Color = strings.TrimSpace(b.Color)
	return api.ValidateBody(prefix, b)
}

type circleBodyInput struct {
	Body CircleBody
}

type circleUpdateInput struct {
	Body CircleUpdateBody
}

type circleNameInput struct {
	Name string `query:"name" required:"true" minLength:"1" maxLength:"100" doc:"The circle to delete. Compared without regard to case"`
}

// circlesOf returns the user's circles, sorted by name: every name a contact outside
// the trash is in, and every circle with a row of its own. Names on contacts that
// differ only in case stay separate entries, as the contact list filters by the
// exact name; they share the colour and description.
func circlesOf(db *gorm.DB, userID uint) ([]Circle, *apperrors.AppError) {
	type countedCircle struct {
		Name  string
		Count int
	}
	var counted []countedCircle
	if err := db.Raw(`SELECT json_each.value AS name,
	                         SUM(CASE WHEN COALESCE(contacts.archived, 0) THEN 0 ELSE 1 END) AS count
	                  FROM contacts, json_each(contacts.circles)
	                  WHERE contacts.user_id = ? AND contacts.deleted_at IS NULL
	                  GROUP BY json_each.value`, userID).Scan(&counted).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve circles").WithError(err)
	}
	var rows []models.Circle
	if err := db.Where("user_id = ?", userID).Find(&rows).Error; err != nil {
		return nil, apperrors.ErrDatabase("Failed to retrieve circles").WithError(err)
	}
	circles := make([]Circle, 0, len(counted)+len(rows))
	for _, c := range counted {
		circle := Circle{Name: c.Name, ContactCount: c.Count}
		if i := slices.IndexFunc(rows, func(row models.Circle) bool { return strings.EqualFold(row.Name, c.Name) }); i >= 0 {
			circle.Color, circle.Description = rows[i].Color, rows[i].Description
		}
		circles = append(circles, circle)
	}
	for _, row := range rows {
		if !slices.ContainsFunc(counted, func(c countedCircle) bool { return strings.EqualFold(c.Name, row.Name) }) {
			circles = append(circles, Circle{Name: row.Name, Color: row.Color, Description: row.Description})
		}
	}
	sort.SliceStable(circles, func(i, j int) bool {
		a, b := strings.ToLower(circles[i].Name), strings.ToLower(circles[j].Name)
		if a != b {
			return a < b
		}
		return circles[i].Name < circles[j].Name
	})
	return circles, nil
}

// findCircle returns the circle of that name, compared without regard to case.
func findCircle(circles []Circle, name string) (Circle, bool) {
	// The exact name first: two names that differ only in case can both be on contacts.
	if i := slices.IndexFunc(circles, func(c Circle) bool { return c.Name == name }); i >= 0 {
		return circles[i], true
	}
	if i := slices.IndexFunc(circles, func(c Circle) bool { return strings.EqualFold(c.Name, name) }); i >= 0 {
		return circles[i], true
	}
	return Circle{}, false
}

func listCircleDetails(ctx context.Context, _ *struct{}) (*out[CircleList], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	circles, appErr := circlesOf(r.db, r.userID)
	if appErr != nil {
		return nil, appErr
	}
	return respond(CircleList{Circles: circles}), nil
}

func createCircle(ctx context.Context, in *circleBodyInput) (*out[Circle], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	circles, appErr := circlesOf(r.db, r.userID)
	if appErr != nil {
		return nil, appErr
	}
	if _, exists := findCircle(circles, in.Body.Name); exists {
		return nil, apperrors.ErrAlreadyExists("Circle")
	}
	row := models.Circle{UserID: r.userID, Name: in.Body.Name, Color: in.Body.Color, Description: in.Body.Description}
	if err := r.db.Create(&row).Error; err != nil {
		return nil, circleWriteError(err)
	}
	return respond(Circle{Name: row.Name, Color: row.Color, Description: row.Description}), nil
}

func updateCircle(ctx context.Context, in *circleUpdateInput) (*out[Circle], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	circles, appErr := circlesOf(r.db, r.userID)
	if appErr != nil {
		return nil, appErr
	}
	circle, found := findCircle(circles, in.Body.Name)
	if !found {
		return nil, apperrors.ErrNotFound("Circle")
	}
	name := circle.Name
	if in.Body.NewName != "" {
		name = in.Body.NewName
	}
	// Another circle already has the new name. A change of case alone is no clash,
	// unless contacts are in a circle of that other spelling: the rename would
	// merge the two. Without a rename there is nothing to clash with.
	if name != circle.Name && slices.ContainsFunc(circles, func(c Circle) bool { return c.Name != circle.Name && strings.EqualFold(c.Name, name) }) {
		return nil, apperrors.ErrAlreadyExists("Circle")
	}

	// Contacts are in another spelling of the name too: a circle of its own, which a
	// rename leaves as it is, with the colour and description the two share.
	renamed := name != circle.Name
	twin := otherSpelling(circles, circle.Name)

	var changed []models.Contact
	err = r.db.Transaction(func(tx *gorm.DB) error {
		var err error
		if renamed {
			if changed, err = rewriteCircle(tx, r.userID, circle.Name, name); err != nil {
				return err
			}
			if err := renameInCircleFilters(tx, r.userID, circle.Name, name, twin); err != nil {
				return err
			}
		}
		// One row holds the colour and description, whatever the case of the name was.
		var rows []models.Circle
		if err := tx.Where("user_id = ?", r.userID).Find(&rows).Error; err != nil {
			return err
		}
		rows = slices.DeleteFunc(rows, func(row models.Circle) bool { return !strings.EqualFold(row.Name, circle.Name) })
		if len(rows) == 0 || (renamed && twin) {
			return tx.Create(&models.Circle{UserID: r.userID, Name: name, Color: in.Body.Color, Description: in.Body.Description}).Error
		}
		return tx.Model(&rows[0]).Select("name", "color", "description", "updated_at").
			Updates(models.Circle{Name: name, Color: in.Body.Color, Description: in.Body.Description}).Error
	})
	if err != nil {
		return nil, circleWriteError(err)
	}
	notifyContactsUpdated(r, changed)

	circles, appErr = circlesOf(r.db, r.userID)
	if appErr != nil {
		return nil, appErr
	}
	saved, _ := findCircle(circles, name)
	return respond(saved), nil
}

func deleteCircle(ctx context.Context, in *circleNameInput) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	circles, appErr := circlesOf(r.db, r.userID)
	if appErr != nil {
		return nil, appErr
	}
	circle, found := findCircle(circles, strings.TrimSpace(in.Name))
	if !found {
		return nil, apperrors.ErrNotFound("Circle")
	}
	var changed []models.Contact
	err = r.db.Transaction(func(tx *gorm.DB) error {
		var err error
		if changed, err = rewriteCircle(tx, r.userID, circle.Name, ""); err != nil {
			return err
		}
		var rows []models.Circle
		if err := tx.Where("user_id = ?", r.userID).Find(&rows).Error; err != nil {
			return err
		}
		// The colour and description stay with another spelling that is still in use.
		if otherSpelling(circles, circle.Name) {
			return nil
		}
		for i := range rows {
			if strings.EqualFold(rows[i].Name, circle.Name) {
				if err := tx.Delete(&rows[i]).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, circleWriteError(err)
	}
	notifyContactsUpdated(r, changed)
	return respond(MessageBody{Message: "Circle deleted"}), nil
}

// otherSpelling reports whether the list has a circle whose name differs from name
// only in case.
func otherSpelling(circles []Circle, name string) bool {
	return slices.ContainsFunc(circles, func(c Circle) bool { return c.Name != name && strings.EqualFold(c.Name, name) })
}

// rewriteCircle renames the circle on every contact of the user that is in it, or
// takes them out of it when to is empty. Only the exact spelling is changed: a
// name that differs in case is another circle on the circles page.
// Contacts in the trash are changed too, so that restoring one does not bring an old
// name back. It returns the changed contacts that are not in the trash.
func rewriteCircle(tx *gorm.DB, userID uint, from, to string) ([]models.Contact, error) {
	var contacts []models.Contact
	if err := tx.Unscoped().Omit(legacyThumbnailColumn).
		Where("user_id = ? AND EXISTS (SELECT 1 FROM json_each(contacts.circles) WHERE json_each.value = ?)", userID, from).
		Find(&contacts).Error; err != nil {
		return nil, err
	}
	var changed []models.Contact
	for i := range contacts {
		contact := &contacts[i]
		if !slices.Contains(contact.Circles, from) {
			continue
		}
		// A rename keeps the circle's place in the contact's list. The other names
		// stay as they are, also those that differ only in case.
		circles := make([]string, 0, len(contact.Circles))
		placed := false
		for _, c := range contact.Circles {
			if c != from {
				circles = append(circles, c)
			} else if to != "" && !placed {
				circles = append(circles, to)
				placed = true
			}
		}
		contact.Circles = circles
		// Only the bulk columns are written, as in a bulk update: the hooks still run.
		if err := tx.Unscoped().Model(contact).Select(bulkColumns).Updates(contact).Error; err != nil {
			return nil, err
		}
		if !contact.DeletedAt.Valid {
			changed = append(changed, *contact)
		}
	}
	return changed, nil
}

// renameInCircleFilters renames the circle in the user's circle filters, so the
// CardDAV server and the birthdays keep the contacts they had. A filter compares
// without regard to case, so with keep (contacts are in another spelling of from)
// the old name stays and the new one is added.
func renameInCircleFilters(tx *gorm.DB, userID uint, from, to string, keep bool) error {
	var user models.User
	if err := tx.First(&user, userID).Error; err != nil {
		return err
	}
	var columns []string
	for _, f := range []circleFilter{carddavCircleFilter, birthdayCircleFilter} {
		_, circles := f.fields(&user)
		if !containsCircle(*circles, from) {
			continue
		}
		renamed := make([]string, 0, len(*circles))
		for _, c := range *circles {
			if strings.EqualFold(c, from) && !keep {
				c = to
			}
			if !containsCircle(renamed, c) {
				renamed = append(renamed, c)
			}
		}
		if !containsCircle(renamed, to) {
			renamed = append(renamed, to)
		}
		*circles = renamed
		columns = append(columns, f.circlesField)
	}
	if len(columns) == 0 {
		return nil
	}
	return tx.Model(&user).Select(columns).Updates(&user).Error
}

// notifyContactsUpdated sends contact.updated for contacts a circle change touched.
func notifyContactsUpdated(r request, contacts []models.Contact) {
	if len(contacts) == 0 {
		return
	}
	db, cfg, clk, userID := r.db, r.cfg(), r.clock(), r.userID
	go func() {
		for _, contact := range contacts {
			services.TriggerWebhooks(db, cfg, userID, "contact.updated", contact, clk)
		}
	}()
}

func circleWriteError(err error) error {
	var ae *apperrors.AppError
	if errors.As(err, &ae) {
		return ae
	}
	// Another request took the name between the check and the write.
	if strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return apperrors.ErrAlreadyExists("Circle")
	}
	return apperrors.ErrDatabase("Failed to save circle").WithError(err)
}
