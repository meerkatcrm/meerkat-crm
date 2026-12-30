package controllers

import (
	"encoding/json"
	"errors"
	apperrors "meerkat/errors"
	"meerkat/models"
	"net/http"
	"net/url"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func circleRouter(t *testing.T) (*gorm.DB, *gin.Engine, models.User) {
	t.Helper()
	db := newTestDB(t)
	user := newTestUser(t, db, "host", false)
	router := routerForUser(db, user.ID)
	mountContacts(router)
	return db, router, user
}

func circlesFrom(t *testing.T, router http.Handler) []Circle {
	t.Helper()
	w := doRequest(router, http.MethodGet, "/circles", nil, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var list CircleList
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	return list.Circles
}

func contactInCircles(t *testing.T, db *gorm.DB, userID uint, name string, circles ...string) models.Contact {
	t.Helper()
	contact := models.Contact{UserID: userID, Firstname: name, Circles: circles}
	require.NoError(t, db.Create(&contact).Error)
	return contact
}

func circlesOfContact(t *testing.T, db *gorm.DB, id uint) []string {
	t.Helper()
	var contact models.Contact
	require.NoError(t, db.Unscoped().First(&contact, id).Error)
	return contact.Circles
}

func TestCirclesListCountsContactsAndIncludesEmptyCircles(t *testing.T) {
	db, router, user := circleRouter(t)
	contactInCircles(t, db, user.ID, "Anna", "Family", "Friends")
	contactInCircles(t, db, user.ID, "Ben", "Family")
	archived := contactInCircles(t, db, user.ID, "Cleo", "Family")
	require.NoError(t, db.Model(&archived).Update("archived", true).Error)
	trashed := contactInCircles(t, db, user.ID, "Dan", "Gone")
	require.NoError(t, db.Delete(&trashed).Error)

	w := doJSON(t, router, http.MethodPost, "/circles", map[string]any{"name": " Book club ", "color": "#1976d2", "description": "Monthly"})
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())

	require.Equal(t, []Circle{
		{Name: "Book club", Color: "#1976d2", Description: "Monthly"},
		{Name: "Family", ContactCount: 2},
		{Name: "Friends", ContactCount: 1},
	}, circlesFrom(t, router))

	// The names for the pickers include the empty circle.
	w = doRequest(router, http.MethodGet, "/contacts/circles", nil, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var names []string
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &names))
	require.Equal(t, []string{"Book club", "Family", "Friends"}, names)
}

func TestCircleIsRefusedWhenItExistsOrIsInvalid(t *testing.T) {
	db, router, user := circleRouter(t)
	contactInCircles(t, db, user.ID, "Anna", "Family")

	for name, body := range map[string]map[string]any{
		"a contact is in it, other case": {"name": "family"},
		"no name":                        {"name": "   "},
		"no colour":                      {"name": "New", "color": "blue"},
	} {
		w := doJSON(t, router, http.MethodPost, "/circles", body)
		require.NotEqual(t, http.StatusCreated, w.Code, name)
	}
	require.Len(t, circlesFrom(t, router), 1)
}

func TestCircleUpdateSetsDetailsAndRenamesEverywhere(t *testing.T) {
	db, router, user := circleRouter(t)
	anna := contactInCircles(t, db, user.ID, "Anna", "Work", "Family")
	ben := contactInCircles(t, db, user.ID, "Ben", "family", "Kin")
	trashed := contactInCircles(t, db, user.ID, "Dan", "Family")
	require.NoError(t, db.Delete(&trashed).Error)
	require.NoError(t, db.Model(&models.User{}).Where("id = ?", user.ID).
		Select("CardDAVCircleMode", "CardDAVCircles").
		Updates(models.User{CardDAVCircleMode: models.CircleFilterInclude, CardDAVCircles: []string{"Family", "Work"}}).Error)

	// A colour and a description for a circle that had no row.
	w := doJSON(t, router, http.MethodPut, "/circles", map[string]any{"name": "Work", "color": "#ff0000", "description": "Colleagues"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var circle Circle
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &circle))
	require.Equal(t, Circle{Name: "Work", Color: "#ff0000", Description: "Colleagues", ContactCount: 1}, circle)

	// The name of another circle is taken.
	w = doJSON(t, router, http.MethodPut, "/circles", map[string]any{"name": "Work", "new_name": "FAMILY"})
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	w = doJSON(t, router, http.MethodPut, "/circles", map[string]any{"name": "Nobody", "color": "#000000"})
	require.Equal(t, http.StatusNotFound, w.Code, w.Body.String())

	// "family" is another spelling, a circle of its own: Ben stays in it, and the
	// filter, which compares without regard to case, keeps both names.
	w = doJSON(t, router, http.MethodPut, "/circles", map[string]any{"name": "Family", "new_name": "Relatives", "color": "#00ff00"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, []string{"Work", "Relatives"}, circlesOfContact(t, db, anna.ID))
	require.Equal(t, []string{"family", "Kin"}, circlesOfContact(t, db, ben.ID))
	require.Equal(t, []string{"Relatives"}, circlesOfContact(t, db, trashed.ID))

	var saved models.User
	require.NoError(t, db.First(&saved, user.ID).Error)
	require.Equal(t, []string{"Family", "Work", "Relatives"}, saved.CardDAVCircles)
	require.Equal(t, models.CircleFilterInclude, saved.CardDAVCircleMode)

	require.Equal(t, []Circle{
		{Name: "family", ContactCount: 1},
		{Name: "Kin", ContactCount: 1},
		{Name: "Relatives", Color: "#00ff00", ContactCount: 1},
		{Name: "Work", Color: "#ff0000", Description: "Colleagues", ContactCount: 1},
	}, circlesFrom(t, router))

	// With no other spelling left the filter's name is replaced.
	w = doJSON(t, router, http.MethodPut, "/circles", map[string]any{"name": "Kin", "new_name": "Clan"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, []string{"family", "Clan"}, circlesOfContact(t, db, ben.ID))

	// A change of case alone is a rename too, and keeps the details.
	w = doJSON(t, router, http.MethodPut, "/circles", map[string]any{"name": "work", "new_name": "WORK", "color": "#ff0000", "description": "Colleagues"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, []string{"WORK", "Relatives"}, circlesOfContact(t, db, anna.ID))
	var rows int64
	require.NoError(t, db.Model(&models.Circle{}).Where("user_id = ?", user.ID).Count(&rows).Error)
	require.EqualValues(t, 3, rows)
}

func TestCircleDeleteTakesContactsOutAndKeepsThem(t *testing.T) {
	db, router, user := circleRouter(t)
	anna := contactInCircles(t, db, user.ID, "Anna", "Work", "Family")
	ben := contactInCircles(t, db, user.ID, "Ben", "Family")
	w := doJSON(t, router, http.MethodPut, "/circles", map[string]any{"name": "Family", "color": "#00ff00"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	w = doRequest(router, http.MethodDelete, "/circles?name="+url.QueryEscape("family"), nil, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, []string{"Work"}, circlesOfContact(t, db, anna.ID))
	require.Empty(t, circlesOfContact(t, db, ben.ID))
	require.Equal(t, []Circle{{Name: "Work", ContactCount: 1}}, circlesFrom(t, router))

	w = doRequest(router, http.MethodDelete, "/circles?name=Family", nil, "")
	require.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
}

func TestCirclesOfAnotherUserAreNotSeenOrChanged(t *testing.T) {
	db, router, _ := circleRouter(t)
	other := newTestUser(t, db, "other", false)
	theirs := contactInCircles(t, db, other.ID, "Eve", "Secret")
	require.NoError(t, db.Create(&models.Circle{UserID: other.ID, Name: "Hidden", Color: "#123456"}).Error)

	require.Empty(t, circlesFrom(t, router))
	w := doJSON(t, router, http.MethodPut, "/circles", map[string]any{"name": "Secret", "new_name": "Mine"})
	require.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
	w = doRequest(router, http.MethodDelete, "/circles?name=Hidden", nil, "")
	require.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
	require.Equal(t, []string{"Secret"}, circlesOfContact(t, db, theirs.ID))

	// The same name is free for this user.
	w = doJSON(t, router, http.MethodPost, "/circles", map[string]any{"name": "Hidden"})
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
}

func TestCircleRenameToAnotherSpellingInUseIsRefused(t *testing.T) {
	db, router, user := circleRouter(t)
	anna := contactInCircles(t, db, user.ID, "Anna", "Family")
	ben := contactInCircles(t, db, user.ID, "Ben", "FAMILY")

	// "FAMILY" is a circle of its own here: renaming "Family" to it would merge them.
	w := doJSON(t, router, http.MethodPut, "/circles", map[string]any{"name": "Family", "new_name": "FAMILY"})
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	require.Equal(t, []string{"Family"}, circlesOfContact(t, db, anna.ID))
	require.Equal(t, []string{"FAMILY"}, circlesOfContact(t, db, ben.ID))
}

func TestCircleSpelledTwoWaysCanBeEditedAndKeepsOtherSpellings(t *testing.T) {
	db, router, user := circleRouter(t)
	contactInCircles(t, db, user.ID, "Anna", "Family")
	contactInCircles(t, db, user.ID, "Ben", "family")
	cleo := contactInCircles(t, db, user.ID, "Cleo", "Work", "Friends", "FRIENDS")

	// No rename, so the other spelling is no clash.
	w := doJSON(t, router, http.MethodPut, "/circles", map[string]any{"name": "Family", "color": "#00ff00"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	// Taking Cleo out of one circle leaves her other names alone.
	w = doRequest(router, http.MethodDelete, "/circles?name=Work", nil, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, []string{"Friends", "FRIENDS"}, circlesOfContact(t, db, cleo.ID))
}

func TestCircleDeleteAndRenameLeaveAnotherSpellingAlone(t *testing.T) {
	db, router, user := circleRouter(t)
	anna := contactInCircles(t, db, user.ID, "Anna", "Family")
	ben := contactInCircles(t, db, user.ID, "Ben", "family")
	cleo := contactInCircles(t, db, user.ID, "Cleo", "Team")
	dan := contactInCircles(t, db, user.ID, "Dan", "team")
	w := doJSON(t, router, http.MethodPut, "/circles", map[string]any{"name": "Family", "color": "#00ff00"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	w = doRequest(router, http.MethodDelete, "/circles?name=Family", nil, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Empty(t, circlesOfContact(t, db, anna.ID))
	require.Equal(t, []string{"family"}, circlesOfContact(t, db, ben.ID))

	w = doJSON(t, router, http.MethodPut, "/circles", map[string]any{"name": "Team", "new_name": "Crew"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, []string{"Crew"}, circlesOfContact(t, db, cleo.ID))
	require.Equal(t, []string{"team"}, circlesOfContact(t, db, dan.ID))

	// The other spelling keeps the colour the two shared.
	require.Equal(t, []Circle{
		{Name: "Crew", ContactCount: 1},
		{Name: "family", Color: "#00ff00", ContactCount: 1},
		{Name: "team", ContactCount: 1},
	}, circlesFrom(t, router))
}

func TestCircleNameTakenBetweenCheckAndWriteIsAConflict(t *testing.T) {
	require.Equal(t, http.StatusConflict, circleWriteError(errors.New("UNIQUE constraint failed: circles.user_id, circles.name")).(*apperrors.AppError).HTTPStatus)
}
