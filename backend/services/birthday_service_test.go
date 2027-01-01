package services

import (
	"fmt"
	"meerkat/models"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGetUpcomingBirthdays_ExcludesDeceasedContact verifies that a contact
// flagged as deceased is excluded from upcoming birthday reminders, mirroring
// the existing archived-contact suppression behavior.
func TestGetUpcomingBirthdays_ExcludesDeceasedContact(t *testing.T) {
	db, _ := setupRouter()

	user := models.User{Username: "deceased-user", Password: "password123", Email: "deceased@example.com"}
	require.NoError(t, db.Create(&user).Error)

	today := time.Now()

	deceased := models.Contact{
		UserID:     user.ID,
		Firstname:  "Deceased",
		Birthday:   fmt.Sprintf("2000-%02d-%02d", today.Month(), today.Day()),
		IsDeceased: true,
	}
	require.NoError(t, db.Create(&deceased).Error)

	alive := models.Contact{
		UserID:    user.ID,
		Firstname: "Alive",
		Birthday:  fmt.Sprintf("2000-%02d-%02d", today.Month(), today.Day()),
	}
	require.NoError(t, db.Create(&alive).Error)

	birthdays, err := GetUpcomingBirthdays(db, user.ID, today)
	require.NoError(t, err)

	names := make([]string, 0, len(birthdays))
	for _, b := range birthdays {
		names = append(names, b.Name)
	}
	assert.Contains(t, names, "Alive")
	assert.NotContains(t, names, "Deceased")
}

// TestGetUpcomingBirthdays_ExcludesRelationshipOfDeceasedContact verifies that
// a relationship's own birthday is suppressed when its parent contact is
// deceased, mirroring the existing archived-parent suppression behavior.
func TestGetUpcomingBirthdays_ExcludesRelationshipOfDeceasedContact(t *testing.T) {
	db, _ := setupRouter()

	user := models.User{Username: "deceased-rel-user", Password: "password123", Email: "deceased-rel@example.com"}
	require.NoError(t, db.Create(&user).Error)

	today := time.Now()

	deceasedParent := models.Contact{
		UserID:     user.ID,
		Firstname:  "DeceasedParent",
		IsDeceased: true,
	}
	require.NoError(t, db.Create(&deceasedParent).Error)

	aliveParent := models.Contact{
		UserID:    user.ID,
		Firstname: "AliveParent",
	}
	require.NoError(t, db.Create(&aliveParent).Error)

	deceasedParentRelationship := models.Relationship{
		UserID:    user.ID,
		Name:      "ChildOfDeceased",
		Type:      "Child",
		ContactID: deceasedParent.ID,
		Birthday:  fmt.Sprintf("2010-%02d-%02d", today.Month(), today.Day()),
	}
	require.NoError(t, db.Create(&deceasedParentRelationship).Error)

	aliveParentRelationship := models.Relationship{
		UserID:    user.ID,
		Name:      "ChildOfAlive",
		Type:      "Child",
		ContactID: aliveParent.ID,
		Birthday:  fmt.Sprintf("2010-%02d-%02d", today.Month(), today.Day()),
	}
	require.NoError(t, db.Create(&aliveParentRelationship).Error)

	birthdays, err := GetUpcomingBirthdays(db, user.ID, today)
	require.NoError(t, err)

	names := make([]string, 0, len(birthdays))
	for _, b := range birthdays {
		names = append(names, b.Name)
	}
	assert.Contains(t, names, "ChildOfAlive")
	assert.NotContains(t, names, "ChildOfDeceased")
}

// TestGetUpcomingBirthdays_KeepsEndedRelationship pins the decision that a
// relationship with an end date (e.g. a former partner) still shows its
// birthday: the relationship ended, the person did not.
func TestGetUpcomingBirthdays_KeepsEndedRelationship(t *testing.T) {
	db, _ := setupRouter()

	user := models.User{Username: "ended-rel-user", Password: "password123", Email: "ended-rel@example.com"}
	require.NoError(t, db.Create(&user).Error)

	today := time.Now()

	parent := models.Contact{UserID: user.ID, Firstname: "Parent"}
	require.NoError(t, db.Create(&parent).Error)

	ended := models.Relationship{
		UserID:    user.ID,
		Name:      "FormerSpouse",
		Type:      "Spouse",
		ContactID: parent.ID,
		Birthday:  fmt.Sprintf("1980-%02d-%02d", today.Month(), today.Day()),
		StartDate: "2005",
		EndDate:   "2015-06",
	}
	require.NoError(t, db.Create(&ended).Error)

	birthdays, err := GetUpcomingBirthdays(db, user.ID, today)
	require.NoError(t, err)

	names := make([]string, 0, len(birthdays))
	for _, b := range birthdays {
		names = append(names, b.Name)
	}
	assert.Contains(t, names, "FormerSpouse")
}

// TestGetUpcomingBirthdays_ExcludesSelfContact verifies that the contact marked as the user
// themself ("me") is left out of upcoming birthdays, while birthdays of their relationships
// (e.g. a child without a contact of their own) still show.
func TestGetUpcomingBirthdays_ExcludesSelfContact(t *testing.T) {
	db, _ := setupRouter()

	user := models.User{Username: "self-user", Password: "password123", Email: "self@example.com"}
	require.NoError(t, db.Create(&user).Error)

	today := time.Now()
	birthday := fmt.Sprintf("2000-%02d-%02d", today.Month(), today.Day())

	me := models.Contact{UserID: user.ID, Firstname: "Me", Birthday: birthday}
	require.NoError(t, db.Create(&me).Error)
	friend := models.Contact{UserID: user.ID, Firstname: "Friend", Birthday: birthday}
	require.NoError(t, db.Create(&friend).Error)
	require.NoError(t, db.Create(&models.Relationship{UserID: user.ID, ContactID: me.ID, Name: "Kid", Type: "child", Birthday: birthday}).Error)

	names := func() []string {
		birthdays, err := GetUpcomingBirthdays(db, user.ID, today)
		require.NoError(t, err)
		names := make([]string, 0, len(birthdays))
		for _, b := range birthdays {
			names = append(names, b.Name)
		}
		return names
	}

	// Without a self contact, nothing changes.
	assert.Subset(t, names(), []string{"Me", "Friend", "Kid"})

	require.NoError(t, db.Model(&user).Update("self_contact_id", me.ID).Error)
	got := names()
	assert.NotContains(t, got, "Me")
	assert.Contains(t, got, "Friend")
	assert.Contains(t, got, "Kid")
}

// A contact without a person name shows its organization, or else its email.
func TestGetUpcomingBirthdays_EmailOnlyContactFallsBackToEmail(t *testing.T) {
	db, _ := setupRouter()

	user := models.User{Username: "emailonly-user", Password: "password123", Email: "owner@example.com"}
	require.NoError(t, db.Create(&user).Error)

	today := time.Now()
	birthday := fmt.Sprintf("2000-%02d-%02d", today.Month(), today.Day())
	emailOnly := models.Contact{UserID: user.ID, Email: "only@example.com", Birthday: birthday}
	require.NoError(t, db.Create(&emailOnly).Error)
	orgOnly := models.Contact{UserID: user.ID, Organization: "Acme Corp", Email: "acme@example.com", Birthday: birthday}
	require.NoError(t, db.Create(&orgOnly).Error)

	birthdays, err := GetUpcomingBirthdays(db, user.ID, today)
	require.NoError(t, err)
	names := make([]string, 0, len(birthdays))
	for _, b := range birthdays {
		names = append(names, b.Name)
	}
	assert.Contains(t, names, "only@example.com")
	assert.Contains(t, names, "Acme Corp")
	assert.NotContains(t, names, "")
}

// TestGetUpcomingBirthdays_CircleFilter verifies the user's birthday filter: contacts
// outside it are left out, name-only relationship birthdays are never filtered.
func TestGetUpcomingBirthdays_CircleFilter(t *testing.T) {
	today := time.Now()
	birthday := fmt.Sprintf("2000-%02d-%02d", today.Month(), today.Day())

	tests := []struct {
		mode    string
		circles []string
		want    []string
	}{
		{models.CircleFilterAll, nil, []string{"Friend", "Kid", "Loner", "Niece"}},
		{models.CircleFilterInclude, []string{"friends"}, []string{"Friend", "Niece"}},
		{models.CircleFilterExclude, []string{"Kids"}, []string{"Friend", "Loner", "Niece"}},
	}
	for i, tt := range tests {
		t.Run(tt.mode, func(t *testing.T) {
			db, _ := setupRouter()

			user := models.User{
				Username: fmt.Sprintf("filter-user-%d", i), Password: "password123", Email: fmt.Sprintf("filter%d@example.com", i),
				BirthdayCircleMode: tt.mode, BirthdayCircles: tt.circles,
			}
			require.NoError(t, db.Create(&user).Error)

			kid := models.Contact{UserID: user.ID, Firstname: "Kid", Birthday: birthday, Circles: []string{"Kids"}}
			for _, c := range []*models.Contact{
				{UserID: user.ID, Firstname: "Friend", Birthday: birthday, Circles: []string{"Friends"}},
				&kid,
				{UserID: user.ID, Firstname: "Loner", Birthday: birthday},
			} {
				require.NoError(t, db.Create(c).Error)
			}
			// A name-only relationship of a filtered-out contact still shows.
			require.NoError(t, db.Create(&models.Relationship{UserID: user.ID, Name: "Niece", Type: "Child", ContactID: kid.ID, Birthday: birthday}).Error)

			birthdays, err := GetUpcomingBirthdays(db, user.ID, today)
			require.NoError(t, err)

			names := make([]string, 0, len(birthdays))
			for _, b := range birthdays {
				names = append(names, b.Name)
			}
			assert.ElementsMatch(t, tt.want, names)
		})
	}
}

// A birthday on 29 February falls on 28 February in a year without one, as it does for
// birthday reminders and in the calendar feed.
func TestDaysUntilBirthday_LeapDay(t *testing.T) {
	tests := []struct {
		today string
		want  int
	}{
		{"2027-02-27", 1},
		{"2027-02-28", 0},
		{"2027-03-01", 365}, // 29 February 2028
		{"2028-02-28", 1},
		{"2028-02-29", 0},
		{"2028-03-01", 364}, // 28 February 2029
	}
	for _, tt := range tests {
		t.Run(tt.today, func(t *testing.T) {
			now, err := time.Parse(time.DateOnly, tt.today)
			require.NoError(t, err)
			for _, birthday := range []string{"1996-02-29", "--02-29"} {
				assert.Equal(t, tt.want, DaysUntilBirthday(birthday, now), birthday)
			}
		})
	}
}
