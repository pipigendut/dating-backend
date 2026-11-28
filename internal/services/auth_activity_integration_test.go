package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/providers/identity"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
	"gorm.io/gorm"
)

type sessionFixture struct {
	*swipeFixture
	auth    *AuthService
	devices repository.DeviceRepository
	// tokens are the ID tokens the fake Google and Apple accept.
	tokens fakeTokens
}

func newSessionFixture(t *testing.T) *sessionFixture {
	f := newSwipeFixture(t)
	devices := impl.NewDeviceRepository(f.db)
	tokens := fakeTokens{}
	ids := identity.Verifiers{identity.Google: tokens, identity.Apple: tokens}
	return &sessionFixture{
		swipeFixture: f,
		auth:         NewAuthService(impl.NewUserRepo(f.db), impl.NewSessionRepo(f.db), devices, impl.NewEntityRepository(f.db), nil, nil, ids),
		devices:      devices,
		tokens:       tokens,
	}
}

// fakeTokens maps an ID token to the identity it stands for.
type fakeTokens map[string]*identity.Identity

func (f fakeTokens) Verify(_ context.Context, token string) (*identity.Identity, error) {
	if id, ok := f[token]; ok {
		return id, nil
	}
	return nil, identity.ErrInvalidToken
}

func phone(id string) DeviceDTO {
	return DeviceDTO{
		DeviceID: id, Platform: entities.PlatformIOS, DeviceName: "Ayu's iPhone", DeviceModel: "iPhone 15",
		OSVersion: "iOS 18.1", AppVersion: "1.0.0", UserAgent: "Swipee/1.0", FCMToken: "push-" + id, IP: "10.0.0.1",
	}
}

func (f *sessionFixture) device(u *entities.User, id string) *entities.Device {
	f.t.Helper()
	d, err := f.devices.Get(context.Background(), u.ID, id)
	if err != nil {
		f.t.Fatalf("device %s: %v", id, err)
	}
	return d
}

func (f *sessionFixture) signIn(u *entities.User, d DeviceDTO) string {
	f.t.Helper()
	_, refresh, err := f.auth.signIn(u.ID, d)
	if err != nil {
		f.t.Fatal(err)
	}
	return refresh
}

// Signing in (and registering, and refreshing) counts as activity, so new
// users don't look inactive.
func TestSigningInMarksTheUserActive(t *testing.T) {
	f := newSessionFixture(t)
	u := f.user("dana")
	long := time.Now().Add(-30 * 24 * time.Hour)
	f.db.Model(&entities.User{}).Where("id = ?", u.ID).UpdateColumn("last_active_at", long)

	before := time.Now()
	f.signIn(u, phone("phone-1"))

	var got entities.User
	if err := f.db.First(&got, "id = ?", u.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.LastActiveAt.Before(before.Add(-time.Second)) {
		t.Fatalf("last_active_at = %v, want about %v", got.LastActiveAt, before)
	}
}

func TestSignInRecordsTheDevice(t *testing.T) {
	f := newSessionFixture(t)
	u := f.user("ayu")
	f.signIn(u, phone("phone-1"))
	first := f.device(u, "phone-1")
	if first.Platform != entities.PlatformIOS || first.DeviceModel != "iPhone 15" || first.AppVersion != "1.0.0" ||
		first.UserAgent != "Swipee/1.0" || first.LastIP != "10.0.0.1" || first.FCMToken == nil || first.SignedOutAt != nil {
		t.Fatalf("device recorded as %+v", first)
	}

	// Signing in again on the same install updates the same device.
	again := phone("phone-1")
	again.AppVersion, again.IP = "1.1.0", "10.0.0.2"
	f.signIn(u, again)
	second := f.device(u, "phone-1")
	if second.ID != first.ID {
		t.Fatal("signing in again made a second device for the same install")
	}
	if second.AppVersion != "1.1.0" || second.LastIP != "10.0.0.2" || !second.LastLoginAt.After(first.LastLoginAt) {
		t.Fatalf("second sign-in not recorded: %+v", second)
	}
}

func TestSignInMustNameItsPlatform(t *testing.T) {
	f := newSessionFixture(t)
	u := f.user("ayu")
	d := phone("phone-1")
	d.Platform = "windows-phone"
	if _, _, err := f.auth.signIn(u.ID, d); !errors.Is(err, ErrUnknownPlatform) {
		t.Fatalf("err = %v, want ErrUnknownPlatform", err)
	}
	if _, err := f.devices.Get(context.Background(), u.ID, "phone-1"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("a device was recorded anyway: %v", err)
	}
}

func TestRefreshIsBoundToItsDeviceAndWorksOnce(t *testing.T) {
	f := newSessionFixture(t)
	u := f.user("ayu")
	refresh := f.signIn(u, phone("phone-1"))
	f.signIn(u, phone("tablet-1"))
	signedIn := f.device(u, "phone-1")

	// Another of the user's devices cannot use this device's token.
	if _, _, err := f.auth.RefreshToken(refresh, DeviceDTO{DeviceID: "tablet-1"}); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("refresh from another device: err = %v", err)
	}

	time.Sleep(10 * time.Millisecond)
	next, err := func() (string, error) {
		_, r, err := f.auth.RefreshToken(refresh, DeviceDTO{DeviceID: "phone-1", AppVersion: "1.2.0", IP: "10.9.9.9", UserAgent: "Swipee/1.2"})
		return r, err
	}()
	if err != nil {
		t.Fatal(err)
	}
	seen := f.device(u, "phone-1")
	if seen.AppVersion != "1.2.0" || seen.LastIP != "10.9.9.9" || !seen.LastSeenAt.After(signedIn.LastSeenAt) {
		t.Fatalf("refresh not recorded as activity: %+v", seen)
	}
	if !seen.LastLoginAt.Equal(signedIn.LastLoginAt) {
		t.Fatal("a refresh counted as a sign-in")
	}

	if _, _, err := f.auth.RefreshToken(refresh, DeviceDTO{DeviceID: "phone-1"}); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("reusing a refresh token: err = %v", err)
	}
	if _, _, err := f.auth.RefreshToken(next, DeviceDTO{DeviceID: "phone-1"}); err != nil {
		t.Fatalf("the new token does not work: %v", err)
	}
}

func TestLogoutSignsOutOnlyThatDevice(t *testing.T) {
	ctx := context.Background()
	f := newSessionFixture(t)
	u := f.user("ayu")
	phoneToken := f.signIn(u, phone("phone-1"))
	tabletToken := f.signIn(u, phone("tablet-1"))

	if err := f.auth.Logout(u.ID, "phone-1"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.auth.RefreshToken(phoneToken, DeviceDTO{DeviceID: "phone-1"}); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("the signed-out phone still refreshes: %v", err)
	}
	if _, _, err := f.auth.RefreshToken(tabletToken, DeviceDTO{DeviceID: "tablet-1"}); err != nil {
		t.Fatalf("logging out the phone signed out the tablet: %v", err)
	}

	out := f.device(u, "phone-1")
	if out.SignedOutAt == nil || out.FCMToken != nil {
		t.Fatalf("signed-out phone: %+v", out)
	}
	// Its tokens are revoked too, not only refused because it is signed out.
	if live := f.count("SELECT count(*) FROM refresh_tokens WHERE device_id = ? AND revoked_at IS NULL", out.ID); live != 0 {
		t.Fatalf("%d of the phone's refresh tokens still live", live)
	}
	push, err := f.devices.PushDevices(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(push) != 1 || push[0].DeviceID != "tablet-1" {
		t.Fatalf("push goes to %+v, want only the tablet", push)
	}
	if err := f.devices.SetPushToken(ctx, u.ID, "phone-1", ptr("x")); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("a signed-out device took a push token: %v", err)
	}

	// Signing in again brings the phone back.
	f.signIn(u, phone("phone-1"))
	if back := f.device(u, "phone-1"); back.SignedOutAt != nil {
		t.Fatal("signing in again left the phone signed out")
	}
}

func TestLogoutAllSignsOutEveryDevice(t *testing.T) {
	f := newSessionFixture(t)
	u, other := f.user("ayu"), f.user("bima")
	phoneToken := f.signIn(u, phone("phone-1"))
	tabletToken := f.signIn(u, phone("tablet-1"))
	otherToken := f.signIn(other, phone("phone-9"))

	if err := f.auth.LogoutAll(u.ID); err != nil {
		t.Fatal(err)
	}
	for id, token := range map[string]string{"phone-1": phoneToken, "tablet-1": tabletToken} {
		if _, _, err := f.auth.RefreshToken(token, DeviceDTO{DeviceID: id}); !errors.Is(err, ErrInvalidSession) {
			t.Fatalf("%s still refreshes: %v", id, err)
		}
		if f.device(u, id).SignedOutAt == nil {
			t.Fatalf("%s not marked signed out", id)
		}
	}
	if _, _, err := f.auth.RefreshToken(otherToken, DeviceDTO{DeviceID: "phone-9"}); err != nil {
		t.Fatalf("another user was signed out: %v", err)
	}
}

func ptr(s string) *string { return &s }

// Deleting an account signs it out at once, not when its cleanup job runs,
// and push stops for deleted and banned accounts.
func TestGoneAccountsAreSignedOutAndGetNoPush(t *testing.T) {
	ctx := context.Background()
	f := newSessionFixture(t)
	leaving, banned := f.user("leaving"), f.user("banned")
	leavingToken := f.signIn(leaving, phone("phone-1"))
	f.signIn(banned, phone("phone-2"))

	users := NewUserService(impl.NewUserRepo(f.db), impl.NewJobRepository(f.db), impl.NewSessionRepo(f.db), nil, nil, nil, nil)
	if err := users.DeleteAccount(leaving.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.auth.RefreshToken(leavingToken, DeviceDTO{DeviceID: "phone-1"}); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("a deleted account still refreshes: %v", err)
	}

	f.db.Model(&entities.User{}).Where("id = ?", banned.ID).UpdateColumn("status", entities.UserStatusBanned)
	for _, u := range []*entities.User{leaving, banned} {
		push, err := f.devices.PushDevices(ctx, u.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(push) != 0 {
			t.Fatalf("push still goes to %s", u.FullName)
		}
	}
}
