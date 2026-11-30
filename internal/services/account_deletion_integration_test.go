package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/providers/identity"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
)

// orderFor puts a paid-for order in the ledger of u.
func (f *swipeFixture) orderFor(u *entities.User) *entities.Order {
	f.t.Helper()
	sfx := uuid.NewString()[:8]
	item, amount := "crush", 1
	product := &entities.Product{Code: "crush_" + sfx, Name: "crush", Kind: entities.ProductConsumable, ItemType: &item, Amount: &amount, Price: 1, Currency: "IDR", IsActive: true}
	prov := &entities.PaymentProvider{Code: "p_" + sfx, Name: "p", Kind: entities.ProviderGateway}
	method := &entities.PaymentMethod{Code: "m_" + sfx, Name: "m", MethodGroup: entities.MethodGroupQRIS, Platforms: entities.Platforms{entities.PlatformWeb}}
	for _, row := range []any{product, prov, method} {
		if err := f.db.Create(row).Error; err != nil {
			f.t.Fatal(err)
		}
	}
	if err := f.db.Create(&entities.ProviderMethod{ProviderID: prov.ID, MethodID: method.ID, ProviderChannel: "qris"}).Error; err != nil {
		f.t.Fatal(err)
	}
	order := &entities.Order{
		Number: "SWP-D-" + sfx, UserID: u.ID, ProductID: product.ID, Product: entities.ProductSnapshot{Code: product.Code}, Amount: 1, Currency: "IDR",
		MethodID: method.ID, ProviderID: prov.ID, Platform: entities.PlatformWeb, Status: entities.OrderPending, Environment: entities.EnvSandbox,
	}
	if err := f.db.Omit("Method", "Provider").Create(order).Error; err != nil {
		f.t.Fatal(err)
	}
	return order
}

// Deleting an account wipes what identifies the person at once, keeps what
// others and the books still need, and frees the email (and the Google
// account) for a brand-new account.
func TestDeletingAnAccountAnonymizesIt(t *testing.T) {
	ctx := context.Background()
	s := newSessionFixture(t)
	v := newVerificationFixture(t, "manual")
	users := NewUserService(impl.NewUserRepo(s.db), impl.NewJobRepository(s.db), nil, v.media, nil, nil)

	email := uniqueEmail("leaving")
	sub := "g-" + uuid.NewString()[:8]
	u := s.registerWithGoogle(sub, email)
	refresh := s.signIn(u, phone("phone-"+sub))

	// A profile with everything: a photo, interests, settings, a selfie under
	// review, an order, a pending email code, a ban.
	photo := v.upload(u.ID, entities.MediaPurposeProfilePhoto)
	if _, err := v.media.Attach(ctx, photo.ID, u.ID, entities.MediaPurposeProfilePhoto); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Omit("Media").Create(&entities.Photo{UserID: u.ID, MediaID: photo.ID, IsMain: true}).Error; err != nil {
		t.Fatal(err)
	}
	interest := entities.MasterInterest{Name: "hiking-" + sub, IsActive: true}
	setting := entities.NotificationSetting{Type: "type-" + sub, Title: "t"}
	for _, row := range []any{&interest, &setting} {
		if err := s.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	lat, lng := -6.2, 106.8
	s.db.Exec("INSERT INTO user_interests (user_id, interest_id) VALUES (?, ?)", u.ID, interest.ID)
	s.db.Create(&entities.UserNotificationSetting{UserID: u.ID, NotificationSettingID: setting.ID, IsEnable: true})
	s.db.Model(&entities.User{}).Where("id = ?", u.ID).Updates(map[string]any{
		"bio": "about me", "latitude": lat, "longitude": lng, "location_city": "Jakarta", "status": entities.UserStatusBanned, "banned_at": time.Now(),
	})
	selfie := v.upload(u.ID, entities.MediaPurposeVerificationSelfie)
	request, err := v.svc.Submit(ctx, u.ID, selfie.ID)
	if err != nil {
		t.Fatal(err)
	}
	order := s.orderFor(u)
	s.db.Create(&entities.EmailCode{ID: uuid.New(), CreatedAt: time.Now(), Email: email, Purpose: entities.EmailCodeSignUp, CodeHash: "x", ExpiresAt: time.Now().Add(time.Hour)})

	if err := users.DeleteAccount(u.ID); err != nil {
		t.Fatal(err)
	}

	var gone entities.User
	if err := s.db.Unscoped().First(&gone, "id = ?", u.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gone.DeletedAt == nil || !gone.DeletedAt.Valid {
		t.Fatal("the account is not soft-deleted")
	}
	if gone.Email != nil || gone.FullName != impl.DeletedUserName || gone.Bio != "" || !gone.DateOfBirth.IsZero() ||
		gone.Latitude != nil || gone.Longitude != nil || gone.LocationCity != "" || gone.GenderID != nil {
		t.Fatalf("personal data kept: %+v", gone)
	}
	for table, where := range map[string]string{
		"photos": "user_id", "user_interests": "user_id", "user_notification_settings": "user_id",
		"auth_providers": "user_id", "devices": "user_id", "refresh_tokens": "user_id",
	} {
		if n := s.count("SELECT count(*) FROM "+table+" WHERE "+where+" = ?", u.ID); n != 0 {
			t.Errorf("%d rows left in %s", n, table)
		}
	}
	if n := s.count("SELECT count(*) FROM email_codes WHERE email = ?", email); n != 0 {
		t.Error("the email's codes were kept")
	}
	if n := s.count("SELECT count(*) FROM media WHERE id = ?", photo.ID); n != 0 {
		t.Error("the profile photo's media was kept")
	}
	if _, ok := v.driver.objects[photo.ObjectKey]; ok {
		t.Error("the profile photo's file was kept")
	}
	if _, _, err := s.auth.RefreshToken(refresh, DeviceDTO{DeviceID: "phone-" + sub}); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("a session of the deleted account still works: %v", err)
	}
	// Kept: the selfie (admins delete it by hand), its request, the order.
	if n := s.count("SELECT count(*) FROM media WHERE id = ?", selfie.ID); n != 1 {
		t.Error("the verification selfie was deleted")
	}
	if n := s.count("SELECT count(*) FROM verification_requests WHERE id = ? AND selfie_media_id = ?", request.ID, selfie.ID); n != 1 {
		t.Error("the verification request lost its selfie")
	}
	if n := s.count("SELECT count(*) FROM orders WHERE id = ? AND user_id = ?", order.ID, u.ID); n != 1 {
		t.Error("the order left the ledger")
	}

	// The same email and Google account sign up again: a new account, with
	// nothing of the old one and no ban.
	again := s.registerWithGoogle(sub, email)
	if again.ID == u.ID || again.EntityID == u.EntityID {
		t.Fatal("signing up again brought back the deleted account")
	}
	if again.Status != entities.UserStatusActive || again.BannedAt != nil || again.Bio != "" || again.Latitude != nil || len(again.Photos) != 0 || len(again.Interests) != 0 {
		t.Fatalf("the new account carries the old one: %+v", again)
	}
	if n := s.count("SELECT count(*) FROM auth_providers WHERE provider_user_id = ? AND user_id = ?", sub, again.ID); n != 1 {
		t.Fatal("the Google account is not linked to the new account")
	}

	// Likewise for an email sign-up.
	emailOnly := uniqueEmail("password")
	first := s.registerWithPassword(emailOnly)
	if err := users.DeleteAccount(first.ID); err != nil {
		t.Fatal(err)
	}
	if second := s.registerWithPassword(emailOnly); second.ID == first.ID {
		t.Fatal("the email sign-up brought back the deleted account")
	}
}

// A deleted account is gone from discovery and likes at once, before its
// cleanup job has run, and from chats once it has.
func TestDeletedAccountLeavesEveryList(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t)
	users := NewUserService(impl.NewUserRepo(f.db), impl.NewJobRepository(f.db), nil, nil, nil, nil)
	lat, lng := 48.85, 2.35
	viewer, leaving, staying, matched := f.user("viewer"), f.user("leaving"), f.user("staying"), f.user("matched")
	f.db.Model(&entities.User{}).Where("id IN ?", []uuid.UUID{viewer.ID, leaving.ID, staying.ID}).Updates(map[string]any{"latitude": lat, "longitude": lng})
	for _, liker := range []*entities.User{leaving, staying} {
		if _, err := f.swipe(liker, liker.EntityID, viewer.EntityID, entities.SwipeDirectionLike); err != nil {
			t.Fatal(err)
		}
	}
	// Past the delay before a like is shown.
	f.db.Exec("UPDATE swipes SET created_at = created_at - interval '2 hours', updated_at = updated_at - interval '2 hours' WHERE swiped_entity_id = ?", viewer.EntityID)
	f.chatWith(leaving, matched, leaving.EntityID, matched.EntityID, "hello")

	if err := users.DeleteAccount(leaving.ID); err != nil {
		t.Fatal(err)
	}

	candidates, err := f.svc.GetSwipeUserCandidates(ctx, viewer.ID, SwipeFilter{SwiperEntityID: viewer.EntityID}, 50)
	if err != nil {
		t.Fatal(err)
	}
	shown := map[uuid.UUID]bool{}
	for _, c := range candidates {
		shown[c.Entity.ID] = true
	}
	if shown[leaving.EntityID] || !shown[staying.EntityID] {
		t.Fatalf("discovery shows %v: want staying, not the deleted account", shown)
	}
	f.subs.seeLikes[viewer.ID] = true
	likes, err := f.svc.GetIncomingLikes(ctx, viewer.ID, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[uuid.UUID]bool{}
	for _, l := range likes {
		listed[l.Entity.ID] = true
	}
	if listed[leaving.EntityID] || !listed[staying.EntityID] {
		t.Fatalf("likes listed %v: want staying's, not the deleted account's", listed)
	}

	f.cleanUpAccount(leaving)
	chats := impl.NewChatRepository(f.db)
	convs, err := chats.GetUserConversations(ctx, matched.ID, 50, nil)
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := chats.GetNewMatches(ctx, matched.ID, 50, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range append(convs, fresh...) {
		for _, p := range c.Participants {
			if p.UserID == leaving.ID {
				t.Fatal("the deleted account is still in a chat list")
			}
		}
	}
}

// Sign-ups are for adults, whichever way they come.
func TestRegistrationRefusesUnderage(t *testing.T) {
	ctx := context.Background()
	f := newSessionFixture(t)
	today := time.Now()
	young := RegistrationProfile{FullName: "Kid", DateOfBirth: time.Date(today.Year()-17, today.Month(), today.Day(), 0, 0, 0, 0, time.UTC).Format(time.DateOnly)}
	adult := RegistrationProfile{FullName: "Adult", DateOfBirth: time.Date(today.Year()-18, today.Month(), today.Day(), 0, 0, 0, 0, time.UTC).Format(time.DateOnly)}

	email := uniqueEmail("kid")
	reg := RegisterEmailDTO{Email: email, Password: "password123", EmailToken: emailToken(t, email), Profile: young, Device: phone("kid")}
	if _, _, _, err := f.auth.RegisterEmail(reg); !errors.Is(err, ErrUnderage) {
		t.Fatalf("an email sign-up at 17: %v, want ErrUnderage", err)
	}
	if n := f.count("SELECT count(*) FROM users WHERE email = ?", email); n != 0 {
		t.Fatal("the refused sign-up created an account")
	}
	reg.Profile.DateOfBirth = time.Now().AddDate(0, 0, 1).Format(time.DateOnly)
	if _, _, _, err := f.auth.RegisterEmail(reg); !errors.Is(err, ErrInvalidDateOfBirth) {
		t.Fatalf("a date of birth tomorrow: %v, want ErrInvalidDateOfBirth", err)
	}
	reg.Profile = adult
	if _, _, _, err := f.auth.RegisterEmail(reg); err != nil {
		t.Fatalf("an email sign-up on the 18th birthday: %v", err)
	}

	sub := "g-kid-" + uuid.NewString()[:8]
	res, err := f.auth.ProviderSignIn(ctx, identity.Google, f.googleToken(sub, uniqueEmail("gkid")), phone("gkid"))
	if err != nil || res.Signup == nil {
		t.Fatalf("starting a Google sign-up: %v %+v", err, res)
	}
	dto := ProviderRegisterDTO{SignupToken: res.Signup.Token, Profile: young, Device: phone("gkid")}
	if _, _, _, err := f.auth.ProviderRegister(ctx, identity.Google, dto); !errors.Is(err, ErrUnderage) {
		t.Fatalf("a Google sign-up at 17: %v, want ErrUnderage", err)
	}

	// Nor can a profile edit make an account underage.
	u := f.user("editor")
	users := NewUserService(impl.NewUserRepo(f.db), impl.NewJobRepository(f.db), nil, nil, nil, nil)
	if err := users.UpdateProfile(u.ID, UpdateProfileRequest{DateOfBirth: &young.DateOfBirth}); !errors.Is(err, ErrUnderage) {
		t.Fatalf("editing the date of birth to 17: %v, want ErrUnderage", err)
	}
}
