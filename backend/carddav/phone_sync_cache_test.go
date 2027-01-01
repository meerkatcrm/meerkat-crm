package carddav

import (
	"context"
	"testing"

	"meerkat/models"
)

// A listing reads the phone setting once, not once per card.
func TestPhoneSyncSettingReadOncePerRequest(t *testing.T) {
	_, ctx, db := setupCircleFilterBackend(t, models.CircleFilterInclude, []string{"Family"})
	b := NewBackend(db, t.TempDir())
	ctx = context.WithValue(ctx, typedPhonesKey, &lazyTypedPhones{})
	if b.syncsTypedPhones(ctx, 1) {
		t.Fatal("typed by default")
	}
	if err := db.Model(&models.User{}).Where("id = ?", 1).Update("phone_sync_typed", true).Error; err != nil {
		t.Fatal(err)
	}
	if b.syncsTypedPhones(ctx, 1) {
		t.Error("read again within the request")
	}
	if !b.syncsTypedPhones(context.Background(), 1) {
		t.Error("a new request does not see the change")
	}
}
