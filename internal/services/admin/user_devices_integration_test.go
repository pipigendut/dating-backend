package adminsvc

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/rbac"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
)

func (f *fixture) userService() *UserService {
	return NewUserService(impl.NewBackofficeRepository(f.db), impl.NewCatalogRepository(f.db), impl.NewSessionRepo(f.db), impl.NewDeviceRepository(f.db), nil, NewAuditor(impl.NewAuditRepository(f.db)))
}

// signedIn records a device for u with a live refresh token, as a sign-in does.
func (f *fixture) signedIn(u *entities.User, deviceID string, platform entities.Platform, seen time.Time) *entities.Device {
	f.t.Helper()
	push := "push-" + deviceID
	d := &entities.Device{
		UserID: u.ID, DeviceID: deviceID, Platform: platform, DeviceName: deviceID,
		FCMToken: &push, LastLoginAt: seen, LastSeenAt: seen,
	}
	if err := impl.NewDeviceRepository(f.db).SignIn(context.Background(), d); err != nil {
		f.t.Fatal(err)
	}
	token := &entities.RefreshToken{UserID: u.ID, DeviceID: d.ID, TokenHash: uuid.NewString(), ExpiresAt: time.Now().Add(time.Hour)}
	if err := f.db.Create(token).Error; err != nil {
		f.t.Fatal(err)
	}
	return d
}

func (f *fixture) liveTokens(deviceRowID uuid.UUID) int64 {
	f.t.Helper()
	var n int64
	f.db.Model(&entities.RefreshToken{}).Where("device_id = ? AND revoked_at IS NULL", deviceRowID).Count(&n)
	return n
}

func TestAdminSeesAndSignsOutAUsersDevices(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	svc := f.userService()
	mod := f.actorFor(f.admin(f.role(false, rbac.UsersView, rbac.UsersManage)))
	ayu, bima := f.appUser("ayu"), f.appUser("bima")

	now := time.Now()
	old := f.signedIn(ayu, "old-phone", entities.PlatformAndroid, now.Add(-48*time.Hour))
	phone := f.signedIn(ayu, "phone", entities.PlatformIOS, now.Add(-time.Hour))
	web := f.signedIn(ayu, "browser", entities.PlatformWeb, now.Add(-5*time.Minute))
	bimas := f.signedIn(bima, "bima-phone", entities.PlatformIOS, now)

	devices, err := svc.Devices(ctx, ayu.ID)
	if err != nil {
		t.Fatal(err)
	}
	order := []string{}
	for _, d := range devices {
		order = append(order, d.DeviceID)
	}
	if len(order) != 3 || order[0] != "browser" || order[1] != "phone" || order[2] != "old-phone" {
		t.Fatalf("devices listed as %v, want the most recently seen first", order)
	}

	// Another user's device is not this user's to sign out.
	if err := svc.SignOutDevice(ctx, mod, ayu.ID, bimas.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("signing out another user's device: err = %v", err)
	}

	if err := svc.SignOutDevice(ctx, mod, ayu.ID, old.ID); err != nil {
		t.Fatal(err)
	}
	if f.liveTokens(old.ID) != 0 {
		t.Fatal("the signed-out device's session still works")
	}
	if f.liveTokens(phone.ID) != 1 || f.liveTokens(web.ID) != 1 || f.liveTokens(bimas.ID) != 1 {
		t.Fatal("signing out one device ended other sessions")
	}
	devices, _ = svc.Devices(ctx, ayu.ID)
	last := devices[len(devices)-1]
	if last.DeviceID != "old-phone" || last.SignedOutAt == nil || last.FCMToken != nil {
		t.Fatalf("signed-out device listed as %+v; want it last, signed out, without push", last)
	}
	if n := f.auditCount(ActionUserDeviceSignOut, ayu.ID.String()); n != 1 {
		t.Fatalf("audit entries = %d, want 1", n)
	}

	// Signing out a device that is already out changes nothing.
	if err := svc.SignOutDevice(ctx, mod, ayu.ID, old.ID); err != nil || f.auditCount(ActionUserDeviceSignOut, ayu.ID.String()) != 1 {
		t.Fatalf("signing out again: err = %v", err)
	}
}

func TestBanSignsOutEveryDevice(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	svc := f.userService()
	mod := f.actorFor(f.admin(f.role(false, rbac.UsersView, rbac.UsersManage)))
	ayu := f.appUser("ayu")
	f.signedIn(ayu, "phone", entities.PlatformIOS, time.Now())
	f.signedIn(ayu, "browser", entities.PlatformWeb, time.Now())

	if err := svc.Ban(ctx, mod, ayu.ID, "spam"); err != nil {
		t.Fatal(err)
	}
	devices, _ := svc.Devices(ctx, ayu.ID)
	for _, d := range devices {
		if d.SignedOutAt == nil || d.FCMToken != nil {
			t.Fatalf("after a ban %s is listed as signed in", d.DeviceID)
		}
	}
}
