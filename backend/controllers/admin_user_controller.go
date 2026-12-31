package controllers

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"meerkat/api"
	"meerkat/carddav"
	apperrors "meerkat/errors"
	"meerkat/middleware"
	"meerkat/models"
	"meerkat/services"

	"github.com/danielgtaylor/huma/v2"
	"gorm.io/gorm"
)

// RegisterAdminUserOperations adds the user management and the reminder trigger to a,
// the administrators' API.
func RegisterAdminUserOperations(a huma.API) {
	tags := []string{"admin"}
	api.Register(a, huma.Operation{
		OperationID: "list-users", Method: http.MethodGet, Path: "/admin/users",
		Summary: "List the server's users, by id", Tags: tags,
	}, listUsers)
	api.Register(a, huma.Operation{
		OperationID: "get-user", Method: http.MethodGet, Path: "/admin/users/{id}",
		Summary: "Get a user", Tags: tags,
	}, getUser)
	api.Register(a, huma.Operation{
		OperationID: "update-user", Method: http.MethodPatch, Path: "/admin/users/{id}",
		Summary: "Change a user's name, email, password or admin status", Tags: tags,
		Description: "Only the fields sent change. Answers 403 for taking the admin status from yourself or from the last admin.",
	}, updateUser)
	api.Register(a, huma.Operation{
		OperationID: "delete-user", Method: http.MethodDelete, Path: "/admin/users/{id}",
		Summary: "Delete a user with all their data", Tags: tags,
		Description: "Answers 403 for deleting yourself or the last admin.",
	}, deleteUser)
	api.Register(a, huma.Operation{
		OperationID: "trigger-reminders", Method: http.MethodPost, Path: "/admin/trigger-reminders",
		Summary: "Send the reminder emails now", Tags: tags,
		Description: "Runs the daily reminder job for every user, outside its schedule.",
	}, triggerReminders)
}

// AdminUser is a user as an administrator sees them, without the password.
type AdminUser struct {
	ID         uint      `json:"id"`
	Username   string    `json:"username"`
	Email      string    `json:"email"`
	Language   string    `json:"language"`
	DateFormat string    `json:"date_format"`
	IsAdmin    bool      `json:"is_admin"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func toAdminUser(user models.User) AdminUser {
	return AdminUser{
		ID: user.ID, Username: user.Username, Email: user.Email, Language: user.Language,
		DateFormat: user.DateFormat, IsAdmin: user.IsAdmin, CreatedAt: user.CreatedAt, UpdatedAt: user.UpdatedAt,
	}
}

// AdminUserPage is one page of the server's users.
type AdminUserPage struct {
	Users      []AdminUser `json:"users" nullable:"false"`
	Total      int64       `json:"total"`
	Page       int         `json:"page"`
	Limit      int         `json:"limit"`
	TotalPages int         `json:"total_pages"`
}

// AdminUserBody is the request body that changes a user. A field left out stays as
// it is.
type AdminUserBody struct {
	api.AcceptUnknownFields
	Username *string `json:"username,omitempty" nullable:"true" validate:"omitempty,min=1,max=50,no_at_sign" maxLength:"50" doc:"Stored in lower case; no @"`
	Email    *string `json:"email,omitempty" nullable:"true" validate:"omitempty,email" doc:"Stored in lower case"`
	Password *string `json:"password,omitempty" nullable:"true" validate:"omitempty,min=8,strong_password" doc:"At least 8 characters, and strong enough"`
	IsAdmin  *bool   `json:"is_admin,omitempty" nullable:"true"`
}

func (b *AdminUserBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return api.ValidateBody(prefix, b)
}

type adminUserBodyInput struct {
	ID   uint `path:"id" minimum:"1"`
	Body AdminUserBody
}

type adminUserListInput struct {
	Page  string `query:"page" doc:"Page number, from 1 (default 1)"`
	Limit string `query:"limit" doc:"Page size, 1 to 100 (default 25)"`
}

// anyUser loads a user of any account, or the 404 to answer with.
func anyUser(r request, id uint) (models.User, error) {
	var user models.User
	if err := r.db.First(&user, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return user, apperrors.ErrNotFound("User")
		}
		return user, apperrors.ErrDatabase("get user").WithError(err)
	}
	return user, nil
}

// lastAdmin reports whether the server has no more than one administrator.
func lastAdmin(r request) (bool, error) {
	var count int64
	if err := r.db.Model(&models.User{}).Where("is_admin = ?", true).Count(&count).Error; err != nil {
		return false, apperrors.ErrDatabase("count admins").WithError(err)
	}
	return count <= 1, nil
}

func triggerReminders(ctx context.Context, _ *struct{}) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	if err := services.SendReminders(r.db, r.cfg(), r.clock()); err != nil {
		return nil, apperrors.ErrInternal("Failed to send reminder emails").WithError(err)
	}
	return respond(MessageBody{Message: "Reminder emails sent successfully"}), nil
}

func listUsers(ctx context.Context, in *adminUserListInput) (*out[AdminUserPage], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	pagination := paginationOf(in.Page, in.Limit)

	var total int64
	if err := r.db.Model(&models.User{}).Count(&total).Error; err != nil {
		return nil, apperrors.ErrDatabase("count users").WithError(err)
	}
	var users []models.User
	if err := r.db.Order("id ASC").Offset(pagination.Offset).Limit(pagination.Limit).Find(&users).Error; err != nil {
		return nil, apperrors.ErrDatabase("list users").WithError(err)
	}

	totalPages := int(total) / pagination.Limit
	if int(total)%pagination.Limit > 0 {
		totalPages++
	}
	return respond(AdminUserPage{
		Users: mapSlice(users, toAdminUser), Total: total,
		Page: pagination.Page, Limit: pagination.Limit, TotalPages: totalPages,
	}), nil
}

func getUser(ctx context.Context, in *idInput) (*out[AdminUser], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	user, err := anyUser(r, in.ID)
	if err != nil {
		return nil, err
	}
	return respond(toAdminUser(user)), nil
}

func updateUser(ctx context.Context, in *adminUserBodyInput) (*out[AdminUser], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	body := in.Body
	user, err := anyUser(r, in.ID)
	if err != nil {
		return nil, err
	}

	if body.IsAdmin != nil && !*body.IsAdmin {
		if user.ID == r.userID {
			return nil, apperrors.ErrForbidden("Cannot remove your own admin status")
		}
		if user.IsAdmin {
			last, err := lastAdmin(r)
			if err != nil {
				return nil, err
			}
			if last {
				return nil, apperrors.ErrForbidden("Cannot remove the last admin")
			}
		}
	}

	if body.Username != nil {
		user.Username = strings.ToLower(*body.Username)
	}
	if body.Email != nil {
		user.Email = strings.ToLower(*body.Email)
	}
	if body.Password != nil {
		hashedPassword, err := services.HashPassword(*body.Password)
		if errors.Is(err, services.ErrPasswordTooLong) {
			return nil, apperrors.ErrValidation(err.Error())
		} else if err != nil {
			return nil, apperrors.ErrInternal("Could not hash password").WithError(err)
		}
		user.Password = hashedPassword
		passwordChangedAt := middleware.RequestNow(r.c)
		user.PasswordChangedAt = &passwordChangedAt
	}
	if body.IsAdmin != nil {
		user.IsAdmin = *body.IsAdmin
	}

	if err := r.db.Save(&user).Error; err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return nil, apperrors.ErrAlreadyExists("User").WithDetails("field", "username or email").WithError(err)
		}
		return nil, apperrors.ErrDatabase("update user").WithError(err)
	}
	if body.Password != nil && user.ID == r.userID {
		cfg := r.cfg()
		middleware.RenewSessionAfterPasswordChange(r.c, &cfg, user)
	}
	return respond(toAdminUser(user)), nil
}

// deleteUser deletes a user and all their data.
func deleteUser(ctx context.Context, in *idInput) (*out[MessageBody], error) {
	r, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	if in.ID == r.userID {
		return nil, apperrors.ErrForbidden("Cannot delete your own account")
	}
	user, err := anyUser(r, in.ID)
	if err != nil {
		return nil, err
	}
	if user.IsAdmin {
		last, err := lastAdmin(r)
		if err != nil {
			return nil, err
		}
		if last {
			return nil, apperrors.ErrForbidden("Cannot delete the last admin")
		}
	}

	// Delete user's data in a transaction
	var imageFiles []string
	err = r.db.Transaction(func(tx *gorm.DB) error {
		userID := in.ID

		// Delete the images, before what they belong to
		var err error
		if imageFiles, err = models.DeleteImages(tx, userID, "1 = 1"); err != nil {
			return err
		}

		// Delete reminders
		if err := tx.Where("user_id = ?", userID).Delete(&models.Reminder{}).Error; err != nil {
			return err
		}

		// Delete reminder completions
		if err := tx.Where("user_id = ?", userID).Delete(&models.ReminderCompletion{}).Error; err != nil {
			return err
		}

		// Delete notes
		if err := tx.Where("user_id = ?", userID).Delete(&models.Note{}).Error; err != nil {
			return err
		}

		// Delete activity_contacts associations (many-to-many)
		if err := tx.Exec("DELETE FROM activity_contacts WHERE activity_id IN (SELECT id FROM activities WHERE user_id = ?)", userID).Error; err != nil {
			return err
		}

		// Delete activities
		if err := tx.Where("user_id = ?", userID).Delete(&models.Activity{}).Error; err != nil {
			return err
		}

		// Delete gifts and their links to contacts
		if err := tx.Exec("DELETE FROM gift_contacts WHERE gift_id IN (SELECT id FROM gifts WHERE user_id = ?)", userID).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", userID).Delete(&models.Gift{}).Error; err != nil {
			return err
		}

		if err := tx.Where("user_id = ?", userID).Delete(&models.Circle{}).Error; err != nil {
			return err
		}

		// Delete what the CardDAV server keeps for the user's clients
		if err := tx.Where("user_id = ?", userID).Delete(&models.CardDAVGroup{}).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", userID).Delete(&models.CardDAVSyncState{}).Error; err != nil {
			return err
		}

		// Delete employment history
		if err := tx.Where("user_id = ?", userID).Delete(&models.EmploymentHistory{}).Error; err != nil {
			return err
		}

		if err := tx.Where("user_id = ?", userID).Delete(&models.LifeEvent{}).Error; err != nil {
			return err
		}

		// Delete relationships
		if err := tx.Where("user_id = ?", userID).Delete(&models.Relationship{}).Error; err != nil {
			return err
		}

		// Delete contacts
		if err := tx.Where("user_id = ?", userID).Delete(&models.Contact{}).Error; err != nil {
			return err
		}

		// Delete API tokens
		if err := tx.Where("user_id = ?", userID).Delete(&models.ApiToken{}).Error; err != nil {
			return err
		}

		// Delete queued emails: they hold the user's address and may hold a reset link
		if err := tx.Where("user_id = ?", userID).Delete(&models.EmailOutbox{}).Error; err != nil {
			return err
		}

		// Delete webhook deliveries, which only reference the webhook
		if err := tx.Unscoped().Where("webhook_id IN (SELECT id FROM webhooks WHERE user_id = ?)", userID).Delete(&models.WebhookDelivery{}).Error; err != nil {
			return err
		}

		// Delete integrations for good: these rows hold stored credentials and secrets
		for _, model := range []any{
			&models.Webhook{},
			&models.CalendarEventLink{},
			&models.CalendarSubscription{},
			&models.CardDAVContactLink{},
			&models.CardDAVConnection{},
			&models.CardDAVSync{},
			&models.ContactDuplicateDismissal{},
			&models.DeviceAuthRequest{},
			&models.IcsFeed{},
			&models.ImmichConnection{},
		} {
			if err := tx.Unscoped().Where("user_id = ?", userID).Delete(model).Error; err != nil {
				return err
			}
		}

		// Delete user for good: a soft-deleted row would keep the UNIQUE username, email and OIDC subject taken
		if err := tx.Unscoped().Delete(&user).Error; err != nil {
			return err
		}

		return nil
	})

	if err != nil {
		return nil, apperrors.ErrDatabase("delete user").WithError(err)
	}
	carddav.RemoveContactPhotoFile(r.cfg().ProfilePhotoDir, imageFiles...)
	return respond(MessageBody{Message: "User deleted successfully"}), nil
}
