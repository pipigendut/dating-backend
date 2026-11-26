package services

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/providers/faceverify"
	"github.com/pipigendut/dating-backend/internal/providers/storage"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
)

// fakeFaces returns a fixed similarity score.
type fakeFaces struct{ score float64 }

func (f fakeFaces) CompareFaces(context.Context, []byte, []byte) (float64, error) {
	return f.score, nil
}
func (fakeFaces) Close() error { return nil }

// recordingNotifier records the decision notifications that were queued.
type recordingNotifier struct {
	sent []VerificationNotificationPayload
}

func (n *recordingNotifier) TriggerVerificationNotification(_ context.Context, p VerificationNotificationPayload) error {
	n.sent = append(n.sent, p)
	return nil
}

type verificationFixture struct {
	*swipeFixture
	media    *MediaService
	driver   *fakeDriver
	config   *mutableConfig
	faces    *fakeFaces
	svc      *VerificationService
	notifier *recordingNotifier
}

// mutableConfig serves face_verification_mode and the daily limit.
type mutableConfig struct {
	ConfigService
	mode string
}

func (c *mutableConfig) GetString(key, def string) string {
	if key == ConfigFaceVerificationMode {
		return c.mode
	}
	return def
}
func (c *mutableConfig) GetInt(_ string, def int) int { return def }

func newVerificationFixture(t *testing.T, mode string) *verificationFixture {
	t.Helper()
	base := newSwipeFixture(t, 10)
	driver := newFakeDriver("store")
	media := NewMediaService(impl.NewMediaRepository(base.db),
		storage.NewRegistry(&storage.Storage{Name: "store", Bucket: "b", PublicBaseURL: "https://cdn.test", Driver: driver}),
		MediaConfig{PublicStorage: "store", PrivateStorage: "store"})
	cfg := &mutableConfig{mode: mode}
	faces := &fakeFaces{score: 0.9}
	notifier := &recordingNotifier{}
	svc := NewVerificationService(impl.NewUserRepo(base.db), impl.NewVerificationRepository(base.db), media, faceverify.Engines{faceverify.EngineONNX: faces}, nil, cfg, notifier)
	return &verificationFixture{swipeFixture: base, media: media, driver: driver, config: cfg, faces: faces, svc: svc, notifier: notifier}
}

// upload runs the media flow for a user and returns the ready media.
func (f *verificationFixture) upload(owner uuid.UUID, purpose entities.MediaPurpose) *entities.Media {
	f.t.Helper()
	ctx := context.Background()
	ticket, err := f.media.CreateUpload(ctx, &owner, CreateUploadInput{Purpose: purpose, MimeType: "image/jpeg", SizeBytes: int64(len(jpegBytes))})
	if err != nil {
		f.t.Fatal(err)
	}
	f.driver.put(ticket.Media.ObjectKey, "image/jpeg", jpegBytes)
	m, err := f.media.CompleteUpload(ctx, &owner, ticket.Media.ID, MediaMeta{})
	if err != nil {
		f.t.Fatal(err)
	}
	return m
}

// userWithPhoto creates a user with a main profile photo.
func (f *verificationFixture) userWithPhoto(name string) *entities.User {
	f.t.Helper()
	u := f.user(name)
	m := f.upload(u.ID, entities.MediaPurposeProfilePhoto)
	if _, err := f.media.Attach(context.Background(), m.ID, u.ID, entities.MediaPurposeProfilePhoto); err != nil {
		f.t.Fatal(err)
	}
	photo := entities.Photo{UserID: u.ID, MediaID: m.ID, IsMain: true}
	if err := f.db.Omit("Media").Create(&photo).Error; err != nil {
		f.t.Fatal(err)
	}
	return u
}

func (f *verificationFixture) verifiedAt(id uuid.UUID) bool {
	var u entities.User
	f.db.First(&u, "id = ?", id)
	return u.VerifiedAt != nil
}

func TestVerificationAutomaticMode(t *testing.T) {
	ctx := context.Background()

	t.Run("a matching selfie verifies the user immediately", func(t *testing.T) {
		f := newVerificationFixture(t, `"auto_onnx"`)
		u := f.userWithPhoto("auto-match")
		selfie := f.upload(u.ID, entities.MediaPurposeVerificationSelfie)

		req, err := f.svc.Submit(ctx, u.ID, selfie.ID)
		if err != nil {
			t.Fatal(err)
		}
		if req.Mode != entities.VerificationModeAuto || req.Status != entities.VerificationStatusApproved || req.Score == nil {
			t.Fatalf("request = %+v, want auto-approved with a score", req)
		}
		if !f.verifiedAt(u.ID) {
			t.Fatal("the user was not marked verified")
		}
		if len(f.notifier.sent) != 0 {
			t.Fatal("an automatic decision sent a push; the user sees it on screen")
		}
		if _, err := f.svc.Submit(ctx, u.ID, f.upload(u.ID, entities.MediaPurposeVerificationSelfie).ID); !errors.Is(err, ErrAlreadyVerified) {
			t.Fatalf("second submission: err = %v, want ErrAlreadyVerified", err)
		}
	})

	t.Run("a non-matching selfie is rejected with a reason", func(t *testing.T) {
		f := newVerificationFixture(t, "auto") // the value used before engines were named: ONNX
		f.faces.score = 0.1
		u := f.userWithPhoto("auto-mismatch")

		req, err := f.svc.Submit(ctx, u.ID, f.upload(u.ID, entities.MediaPurposeVerificationSelfie).ID)
		if err != nil {
			t.Fatal(err)
		}
		if req.Status != entities.VerificationStatusRejected || req.ReviewNote == "" {
			t.Fatalf("request = %+v, want rejected with a note", req)
		}
		if f.verifiedAt(u.ID) {
			t.Fatal("a rejected user was marked verified")
		}
	})
}

func TestVerificationMatcherUnavailable(t *testing.T) {
	ctx := context.Background()
	f := newVerificationFixture(t, "auto_onnx")
	f.svc.engines[faceverify.EngineONNX] = faceverify.NewLazy(func() (faceverify.Provider, error) {
		return nil, errors.New("ONNX model file not found")
	})
	u := f.userWithPhoto("no-model")

	if _, err := f.svc.Submit(ctx, u.ID, f.upload(u.ID, entities.MediaPurposeVerificationSelfie).ID); !errors.Is(err, ErrFaceVerificationFailed) {
		t.Fatalf("err = %v, want ErrFaceVerificationFailed", err)
	}
	latest, err := f.svc.Latest(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if latest != nil {
		t.Fatalf("a request was recorded although the matcher could not run: %+v", latest)
	}
	if f.verifiedAt(u.ID) {
		t.Fatal("the user was marked verified")
	}
}

func TestVerificationUnknownModeIsManual(t *testing.T) {
	ctx := context.Background()
	f := newVerificationFixture(t, "auto_typo")
	u := f.userWithPhoto("typo")

	req, err := f.svc.Submit(ctx, u.ID, f.upload(u.ID, entities.MediaPurposeVerificationSelfie).ID)
	if err != nil {
		t.Fatal(err)
	}
	if req.Mode != entities.VerificationModeManual || req.Status != entities.VerificationStatusPending {
		t.Fatalf("request = %+v, want pending for an admin", req)
	}
}

func TestVerificationManualMode(t *testing.T) {
	ctx := context.Background()
	f := newVerificationFixture(t, `"manual"`)
	// The reviewer must exist: reviewed_by references admins.
	role := entities.Role{Name: "reviewer-" + uuid.NewString()[:8], IsSuper: true}
	role.ID = uuid.New()
	if err := f.db.Omit("Permissions").Create(&role).Error; err != nil {
		t.Fatal(err)
	}
	reviewer := entities.Admin{Email: uuid.NewString() + "@example.test", Name: "Reviewer", PasswordHash: "x", RoleID: role.ID, IsActive: true}
	reviewer.ID = uuid.New()
	if err := f.db.Omit("Role").Create(&reviewer).Error; err != nil {
		t.Fatal(err)
	}
	admin := reviewer.ID

	u := f.userWithPhoto("manual")
	req, err := f.svc.Submit(ctx, u.ID, f.upload(u.ID, entities.MediaPurposeVerificationSelfie).ID)
	if err != nil {
		t.Fatal(err)
	}
	if req.Mode != entities.VerificationModeManual || req.Status != entities.VerificationStatusPending || req.Score != nil {
		t.Fatalf("request = %+v, want pending with no automatic score", req)
	}
	if f.verifiedAt(u.ID) {
		t.Fatal("verified before review")
	}

	if _, err := f.svc.Submit(ctx, u.ID, f.upload(u.ID, entities.MediaPurposeVerificationSelfie).ID); !errors.Is(err, ErrVerificationPending) {
		t.Fatalf("submitting while one is pending: err = %v", err)
	}

	if _, err := f.svc.Reject(ctx, req.ID, admin, "  "); !errors.Is(err, ErrInvalidVerification) {
		t.Fatalf("rejecting without a reason: err = %v", err)
	}

	approved, err := f.svc.Approve(ctx, req.ID, admin)
	if err != nil {
		t.Fatal(err)
	}
	if approved.Status != entities.VerificationStatusApproved || approved.ReviewedBy == nil || *approved.ReviewedBy != admin {
		t.Fatalf("approved = %+v", approved)
	}
	if !f.verifiedAt(u.ID) {
		t.Fatal("approval did not verify the user")
	}
	if len(f.notifier.sent) != 1 || f.notifier.sent[0].UserID != u.ID || f.notifier.sent[0].Status != "approved" {
		t.Fatalf("notifications after approval = %+v, want one approval for the user", f.notifier.sent)
	}
	if _, err := f.svc.Reject(ctx, req.ID, admin, "changed my mind"); !errors.Is(err, ErrVerificationNotPending) {
		t.Fatalf("deciding twice: err = %v", err)
	}
	if len(f.notifier.sent) != 1 {
		t.Fatalf("a refused second decision sent another notification (%d)", len(f.notifier.sent))
	}

	t.Run("rejection lets the user try again", func(t *testing.T) {
		u2 := f.userWithPhoto("manual-rejected")
		req, err := f.svc.Submit(ctx, u2.ID, f.upload(u2.ID, entities.MediaPurposeVerificationSelfie).ID)
		if err != nil {
			t.Fatal(err)
		}
		rejected, err := f.svc.Reject(ctx, req.ID, admin, "Face not visible")
		if err != nil || rejected.ReviewNote != "Face not visible" {
			t.Fatalf("reject: %+v, %v", rejected, err)
		}
		last := f.notifier.sent[len(f.notifier.sent)-1]
		if last.UserID != u2.ID || last.Status != "rejected" || last.ReviewNote != "Face not visible" {
			t.Fatalf("rejection notification = %+v, want the reason passed on", last)
		}
		if f.verifiedAt(u2.ID) {
			t.Fatal("a rejected user was verified")
		}
		latest, _ := f.svc.Latest(ctx, u2.ID)
		if latest == nil || latest.Status != entities.VerificationStatusRejected {
			t.Fatalf("latest = %+v", latest)
		}
		if _, err := f.svc.Submit(ctx, u2.ID, f.upload(u2.ID, entities.MediaPurposeVerificationSelfie).ID); err != nil {
			t.Fatalf("resubmitting after a rejection: %v", err)
		}
	})
}

func TestVerificationRejectsBadInput(t *testing.T) {
	ctx := context.Background()
	f := newVerificationFixture(t, "manual")

	noPhoto := f.user("no-photo")
	if _, err := f.svc.Submit(ctx, noPhoto.ID, uuid.New()); !errors.Is(err, ErrNoProfilePhoto) {
		t.Fatalf("no profile photo: err = %v", err)
	}

	u := f.userWithPhoto("bad-input")
	other := f.userWithPhoto("someone-else")
	if _, err := f.svc.Submit(ctx, u.ID, f.upload(other.ID, entities.MediaPurposeVerificationSelfie).ID); !errors.Is(err, ErrMediaForbidden) {
		t.Fatalf("someone else's selfie: err = %v", err)
	}
	if _, err := f.svc.Submit(ctx, u.ID, f.upload(u.ID, entities.MediaPurposeProfilePhoto).ID); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("a profile photo instead of a selfie: err = %v", err)
	}
}

func TestVerificationDeleteSelfie(t *testing.T) {
	ctx := context.Background()
	f := newVerificationFixture(t, `"manual"`)
	role := entities.Role{Name: "selfie-" + uuid.NewString()[:8], IsSuper: true}
	role.ID = uuid.New()
	if err := f.db.Omit("Permissions").Create(&role).Error; err != nil {
		t.Fatal(err)
	}
	admin := entities.Admin{Email: uuid.NewString() + "@example.test", Name: "Privacy", PasswordHash: "x", RoleID: role.ID, IsActive: true}
	admin.ID = uuid.New()
	if err := f.db.Omit("Role").Create(&admin).Error; err != nil {
		t.Fatal(err)
	}

	u := f.userWithPhoto("selfie-delete")
	selfie := f.upload(u.ID, entities.MediaPurposeVerificationSelfie)
	req, err := f.svc.Submit(ctx, u.ID, selfie.ID)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := f.svc.DeleteSelfie(ctx, req.ID, admin.ID); !errors.Is(err, ErrVerificationSelfiePending) {
		t.Fatalf("deleting the selfie of a pending request: err = %v, want ErrVerificationSelfiePending", err)
	}
	if _, ok := f.driver.objects[selfie.ObjectKey]; !ok {
		t.Fatal("a refused delete removed the stored selfie")
	}

	if _, err := f.svc.Approve(ctx, req.ID, admin.ID); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.DeleteSelfie(ctx, req.ID, admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.SelfieMediaID != nil || got.SelfieMedia != nil || got.SelfieDeletedAt == nil ||
		got.SelfieDeleter == nil || got.SelfieDeleter.ID != admin.ID {
		t.Fatalf("after delete = %+v, want no selfie and who deleted it", got)
	}
	if got.Status != entities.VerificationStatusApproved || !f.verifiedAt(u.ID) {
		t.Fatal("deleting the selfie changed the decision")
	}
	var n int64
	f.db.Model(&entities.Media{}).Where("id = ?", selfie.ID).Count(&n)
	if n != 0 {
		t.Fatal("the selfie media row is still there")
	}
	if _, ok := f.driver.objects[selfie.ObjectKey]; ok {
		t.Fatal("the stored selfie is still there")
	}

	if _, err := f.svc.DeleteSelfie(ctx, req.ID, admin.ID); !errors.Is(err, ErrVerificationSelfieDeleted) {
		t.Fatalf("deleting twice: err = %v, want ErrVerificationSelfieDeleted", err)
	}
	if _, err := f.svc.DeleteSelfie(ctx, uuid.New(), admin.ID); !errors.Is(err, ErrVerificationNotFound) {
		t.Fatalf("unknown request: err = %v", err)
	}

	deleted, total, err := f.svc.List(ctx, repository.VerificationFilter{UserID: &u.ID, Selfie: "deleted"})
	if err != nil || total != 1 || deleted[0].ID != req.ID {
		t.Fatalf("filter deleted: %d, %v", total, err)
	}
	if _, total, _ := f.svc.List(ctx, repository.VerificationFilter{UserID: &u.ID, Selfie: "kept"}); total != 0 {
		t.Fatalf("filter kept = %d, want 0", total)
	}
}
