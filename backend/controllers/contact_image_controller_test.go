package controllers

import (
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"meerkat/models"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (f photoFixture) imagesPath(id uint) string { return fmt.Sprintf("/contacts/%d/images", id) }

func (f photoFixture) addImage(t *testing.T, img image.Image) uint {
	t.Helper()
	w := doUpload(t, f.router, f.imagesPath(f.contact.ID), "image", "a.png", encodePNG(t, img))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	return decodeJSON[ImageAdded](t, w).ID
}

func (f photoFixture) images(t *testing.T) ContactImages {
	t.Helper()
	w := doRequest(f.router, http.MethodGet, f.imagesPath(f.contact.ID), nil, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	return decodeJSON[ContactImages](t, w)
}

func (f photoFixture) setProfileImage(t *testing.T, contactID uint, body string) int {
	t.Helper()
	return doRequest(f.router, http.MethodPut, fmt.Sprintf("/contacts/%d/profile_image", contactID), strings.NewReader(body), "application/json").Code
}

func (f photoFixture) assertFiles(t *testing.T) {
	t.Helper()
	contact := f.reload(t)
	want := []string{}
	for _, name := range []string{contact.Photo, contact.PhotoThumbnailFile} {
		if name != "" {
			want = append(want, name)
		}
	}
	var rows []models.Image
	require.NoError(t, f.db.Find(&rows).Error)
	for _, row := range rows {
		want = append(want, row.File)
		if _, err := os.Stat(filepath.Join(f.dir, models.ImageThumbnailFile(row.File))); err == nil {
			want = append(want, models.ImageThumbnailFile(row.File))
		}
	}
	assert.ElementsMatch(t, want, f.files(t), "every file is in use and none is missing")
}

func TestContactImages_ProfilePictureIsCutFromAnImage(t *testing.T) {
	f := setupPhotoFixture(t)
	// The right half is blue.
	img := image.NewRGBA(image.Rect(0, 0, 800, 400))
	for y := range 400 {
		for x := range 800 {
			img.Set(x, y, map[bool]color.Color{true: color.RGBA{B: 255, A: 255}, false: color.RGBA{R: 255, A: 255}}[x >= 400])
		}
	}
	first, second := f.addImage(t, img), f.addImage(t, img)
	assert.Nil(t, f.images(t).ProfileImageID, "an added image does not become the profile picture by itself")
	before := f.reload(t)

	require.Equal(t, http.StatusOK, f.setProfileImage(t, f.contact.ID, fmt.Sprintf(`{"image_id":%d,"crop":{"x":0.55,"y":0.1,"width":0.4}}`, second)))
	got := f.images(t)
	assert.Equal(t, []uint{first, second}, got.ImageIDs)
	assert.Equal(t, second, *got.ProfileImageID)
	contact := f.reload(t)
	assert.NotEqual(t, before.ETag, contact.ETag, "CardDAV clients fetch the new picture")
	file, err := os.Open(filepath.Join(f.dir, contact.Photo))
	require.NoError(t, err)
	defer file.Close()
	avatar, err := jpeg.Decode(file)
	require.NoError(t, err)
	assert.Equal(t, image.Pt(320, 320), avatar.Bounds().Size())
	r, _, b, _ := avatar.At(5, 5).RGBA()
	assert.True(t, b > 0xd000 && r < 0x3000, "cut from the right half")
	f.assertFiles(t)

	// A crop that reaches over the edge, another cut of the same image, then another image.
	for _, body := range []string{
		fmt.Sprintf(`{"image_id":%d,"crop":{"x":1,"y":1,"width":1}}`, second),
		fmt.Sprintf(`{"image_id":%d}`, second),
		fmt.Sprintf(`{"image_id":%d}`, first),
	} {
		require.Equal(t, http.StatusOK, f.setProfileImage(t, f.contact.ID, body))
		assert.Len(t, f.images(t).ImageIDs, 2)
		f.assertFiles(t)
	}

	// Removing the profile picture keeps the image; deleting its image removes both.
	require.Equal(t, http.StatusOK, doRequest(f.router, http.MethodDelete, f.picturePath(f.contact.ID), nil, "").Code)
	assert.Nil(t, f.images(t).ProfileImageID)
	assert.Len(t, f.images(t).ImageIDs, 2)
	require.Equal(t, http.StatusOK, f.setProfileImage(t, f.contact.ID, fmt.Sprintf(`{"image_id":%d}`, first)))
	require.Equal(t, http.StatusOK, doRequest(f.router, http.MethodDelete, fmt.Sprintf("/images/%d", first), nil, "").Code)
	assert.Equal(t, ContactImages{ImageIDs: []uint{second}, Shared: []SharedImage{}}, f.images(t))
	assert.Empty(t, f.reload(t).Photo)
	f.assertFiles(t)
}

func TestContactImages_AReplacedPictureFromElsewhereJoinsTheImages(t *testing.T) {
	f := setupPhotoFixture(t)
	require.Equal(t, http.StatusOK, doUpload(t, f.router, f.picturePath(f.contact.ID), "photo", "p.png", encodePNG(t, sidesAndCenterImage(100, 100))).Code)
	synced := f.reload(t).Photo
	id := f.addImage(t, sidesAndCenterImage(200, 100))
	assert.Nil(t, f.images(t).ProfileImageID)

	require.Equal(t, http.StatusOK, f.setProfileImage(t, f.contact.ID, fmt.Sprintf(`{"image_id":%d}`, id)))
	got := f.images(t)
	require.Len(t, got.ImageIDs, 2)
	var kept models.Image
	require.NoError(t, f.db.First(&kept, got.ImageIDs[1]).Error)
	assert.Equal(t, synced, kept.File)
	f.assertFiles(t)

	// Back to the synced one, and away again: it is kept once.
	require.Equal(t, http.StatusOK, f.setProfileImage(t, f.contact.ID, fmt.Sprintf(`{"image_id":%d}`, kept.ID)))
	require.Equal(t, http.StatusOK, f.setProfileImage(t, f.contact.ID, fmt.Sprintf(`{"image_id":%d}`, id)))
	assert.Len(t, f.images(t).ImageIDs, 2)
	f.assertFiles(t)
}

func TestContactImages_ListsThoseOfNotesAndActivities(t *testing.T) {
	f := setupPhotoFixture(t)
	day := func(d int) time.Time { return time.Date(2026, 5, d, 0, 0, 0, 0, time.UTC) }
	note := models.Note{UserID: f.user.ID, Content: "Lake", Date: day(1), ContactID: &f.contact.ID}
	gone := models.Note{UserID: f.user.ID, Content: "Gone", Date: day(3), ContactID: &f.contact.ID}
	require.NoError(t, f.db.Create(&note).Error)
	require.NoError(t, f.db.Create(&gone).Error)
	activity := models.Activity{UserID: f.user.ID, Title: "Dinner", Date: day(2), Contacts: []models.Contact{f.contact}}
	without := models.Activity{UserID: f.user.ID, Title: "Alone", Date: day(2)}
	require.NoError(t, f.db.Create(&activity).Error)
	require.NoError(t, f.db.Create(&without).Error)
	images := []models.Image{
		{UserID: f.user.ID, NoteID: &note.ID, Position: 1, File: "a.jpg"},
		{UserID: f.user.ID, NoteID: &note.ID, Position: 0, File: "b.jpg"},
		{UserID: f.user.ID, NoteID: &gone.ID, File: "c.jpg"},
		{UserID: f.user.ID, ActivityID: &activity.ID, File: "d.jpg"},
		{UserID: f.user.ID, ActivityID: &without.ID, File: "e.jpg"},
	}
	require.NoError(t, f.db.Create(&images).Error)
	require.NoError(t, f.db.Delete(&gone).Error)

	assert.Equal(t, []SharedImage{
		{ImageID: images[3].ID, Type: "activity", ID: activity.ID, Title: "Dinner", Date: day(2)},
		{ImageID: images[1].ID, Type: "note", ID: note.ID, Title: "Lake", Date: day(1)},
		{ImageID: images[0].ID, Type: "note", ID: note.ID, Title: "Lake", Date: day(1)},
	}, f.images(t).Shared)
	assert.Equal(t, http.StatusNotFound, f.setProfileImage(t, f.contact.ID, fmt.Sprintf(`{"image_id":%d}`, images[0].ID)), "only an image of its own")
}

func TestContactImages_OrderLimitAndOwnership(t *testing.T) {
	f := setupPhotoFixture(t)
	a, b := f.addImage(t, sidesAndCenterImage(60, 60)), f.addImage(t, sidesAndCenterImage(60, 60))
	updated := f.reload(t).UpdatedAt
	w := doRequest(f.router, http.MethodPut, f.imagesPath(f.contact.ID), strings.NewReader(fmt.Sprintf(`{"image_ids":[%d,%d]}`, b, a)), "application/json")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []uint{b, a}, f.images(t).ImageIDs)
	assert.Equal(t, updated, f.reload(t).UpdatedAt, "the contact itself did not change, so nothing syncs")

	for i := range 48 {
		require.NoError(t, f.db.Create(&models.Image{UserID: f.user.ID, ContactID: &f.contact.ID, Position: i + 5, File: "x.jpg"}).Error)
	}
	assert.Equal(t, http.StatusBadRequest, doUpload(t, f.router, f.imagesPath(f.contact.ID), "image", "a.png", encodePNG(t, sidesAndCenterImage(60, 60))).Code)

	assert.Equal(t, http.StatusNotFound, doRequest(f.router, http.MethodGet, f.imagesPath(f.other.ID), nil, "").Code)
	assert.Equal(t, http.StatusNotFound, f.setProfileImage(t, f.other.ID, fmt.Sprintf(`{"image_id":%d}`, a)))
	theirs := models.Image{UserID: f.other.UserID, ContactID: &f.other.ID, File: "secret.jpg"}
	require.NoError(t, f.db.Create(&theirs).Error)
	assert.Equal(t, http.StatusNotFound, f.setProfileImage(t, f.contact.ID, fmt.Sprintf(`{"image_id":%d}`, theirs.ID)))
}
