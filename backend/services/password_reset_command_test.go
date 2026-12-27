package services

import (
	"path/filepath"
	"testing"
	"time"

	"meerkat/database"
	"meerkat/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResetPasswordOf(t *testing.T) {
	db, err := database.InitDB(filepath.Join(t.TempDir(), "test.db"), time.Now())
	require.NoError(t, err)
	oldHash, err := HashPassword("the-old-password-123")
	require.NoError(t, err)
	token := "pending"
	alice := models.User{Username: "alice", Email: "alice@example.test", Password: oldHash, PasswordResetTokenHash: &token}
	require.NoError(t, db.Create(&alice).Error)
	// Without an email: the empty identifier below must not find this account
	require.NoError(t, db.Create(&models.User{Username: "sso", Password: ""}).Error)
	now := time.Now()

	for _, identifier := range []string{"Alice", " alice@example.test "} {
		username, password, err := ResetPasswordOf(db, identifier, now)
		require.NoError(t, err, identifier)
		assert.Equal(t, "alice", username)
		assert.Len(t, password, 24)

		var got models.User
		require.NoError(t, db.First(&got, alice.ID).Error)
		assert.NoError(t, got.CheckPassword(password), "the new password signs in")
		assert.Error(t, got.CheckPassword("the-old-password-123"))
		require.NotNil(t, got.PasswordChangedAt)
		assert.WithinDuration(t, now, *got.PasswordChangedAt, time.Second, "older sessions end")
		assert.Nil(t, got.PasswordResetTokenHash, "a pending reset link stops working")
		assert.Equal(t, "alice@example.test", got.Email, "nothing else changes")
	}

	// A user name wins over the same text as the email of an older account
	require.NoError(t, db.Create(&models.User{Username: "alice@example.test", Email: "other@example.test", Password: oldHash}).Error)
	username, _, err := ResetPasswordOf(db, "alice@example.test", now)
	require.NoError(t, err)
	assert.Equal(t, "alice@example.test", username)

	_, _, err = ResetPasswordOf(db, "nobody", now)
	assert.ErrorIs(t, err, ErrNoSuchUser)
	// An account without an email is not found by an empty one
	_, _, err = ResetPasswordOf(db, "", now)
	assert.ErrorIs(t, err, ErrNoSuchUser)
}
