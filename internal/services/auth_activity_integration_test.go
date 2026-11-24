package services

import (
	"testing"
	"time"

	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
)

// Signing in (and registering, and refreshing, which share the same path)
// counts as activity; before, only swiping did, so new users looked inactive.
func TestSigningInMarksTheUserActive(t *testing.T) {
	f := newSwipeFixture(t, 10)
	u := f.user("dana")
	long := time.Now().Add(-30 * 24 * time.Hour)
	f.db.Model(&entities.User{}).Where("id = ?", u.ID).UpdateColumn("last_active_at", long)

	auth := NewAuthService(impl.NewUserRepo(f.db), impl.NewSessionRepo(f.db), impl.NewEntityRepository(f.db), nil, nil)
	before := time.Now()
	if _, _, err := auth.generateTokensAndDevice(u.ID, DeviceDTO{DeviceID: "phone-1"}); err != nil {
		t.Fatal(err)
	}

	var got entities.User
	if err := f.db.First(&got, "id = ?", u.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.LastActiveAt.Before(before.Add(-time.Second)) {
		t.Fatalf("last_active_at = %v, want about %v", got.LastActiveAt, before)
	}
}
