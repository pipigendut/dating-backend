package adminsvc

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/rbac"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
	"github.com/pipigendut/dating-backend/internal/services"
)

// fakeMediaStore attaches media rows from the database and records which
// files were deleted, without a storage.
type fakeMediaStore struct {
	mediaStore
	f       *fixture
	deleted map[uuid.UUID]bool
}

func (m *fakeMediaStore) MediaURL(media *entities.Media) string {
	return "https://cdn.example.test/" + media.ID.String()
}

func (m *fakeMediaStore) Delete(_ context.Context, media *entities.Media) error {
	m.deleted[media.ID] = true
	return nil
}

func (m *fakeMediaStore) AttachForAdmin(_ context.Context, id uuid.UUID, purpose entities.MediaPurpose) (*entities.Media, error) {
	var media entities.Media
	if err := m.f.db.First(&media, "id = ?", id).Error; err != nil {
		return nil, services.ErrMediaNotFound
	}
	if media.Purpose != purpose {
		return nil, services.ErrInvalidMedia
	}
	return &media, nil
}

func (f *fixture) announcementService() (*AnnouncementService, *fakeMediaStore) {
	media := &fakeMediaStore{f: f, deleted: map[uuid.UUID]bool{}}
	return NewAnnouncementService(impl.NewAnnouncementRepository(f.db), media, NewAuditor(impl.NewAuditRepository(f.db))), media
}

func (f *fixture) uploaded(purpose entities.MediaPurpose) uuid.UUID {
	f.t.Helper()
	m := &entities.Media{Purpose: purpose, Kind: entities.MediaKindImage, Visibility: entities.MediaVisibilityPublic, Status: entities.MediaStatusReady, MimeType: "image/png"}
	if err := f.db.Create(m).Error; err != nil {
		f.t.Fatal(err)
	}
	return m.ID
}

func validAnnouncement() SaveAnnouncementInput {
	return SaveAnnouncementInput{
		Title: " Speed dating is here ", Body: " Join us on Saturday. ",
		CTALabel: " See events ", CTATarget: " app://events ", Priority: 5, IsActive: true,
	}
}

func TestAdminAnnouncementValidation(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	svc, _ := f.announcementService()
	admin := f.actorFor(f.admin(f.role(false, rbac.AnnouncementsView, rbac.AnnouncementsManage)))
	start := time.Now().Truncate(time.Second)

	for name, mutate := range map[string]func(*SaveAnnouncementInput){
		"no title":            func(in *SaveAnnouncementInput) { in.Title = "  " },
		"a long title":        func(in *SaveAnnouncementInput) { in.Title = strings.Repeat("é", 81) },
		"a long body":         func(in *SaveAnnouncementInput) { in.Body = strings.Repeat("a", 501) },
		"a label alone":       func(in *SaveAnnouncementInput) { in.CTATarget = "" },
		"a target alone":      func(in *SaveAnnouncementInput) { in.CTALabel = " " },
		"a long label":        func(in *SaveAnnouncementInput) { in.CTALabel = strings.Repeat("a", 31) },
		"an unknown app page": func(in *SaveAnnouncementInput) { in.CTATarget = "app://settings" },
		"the id placeholder":  func(in *SaveAnnouncementInput) { in.CTATarget = "app://event/{id}" },
		"a bad event id":      func(in *SaveAnnouncementInput) { in.CTATarget = "app://event/123" },
		"an upper case id": func(in *SaveAnnouncementInput) {
			in.CTATarget = "app://event/" + strings.ToUpper(uuid.NewString())
		},
		"an http url":         func(in *SaveAnnouncementInput) { in.CTATarget = "http://example.com" },
		"a url without host":  func(in *SaveAnnouncementInput) { in.CTATarget = "https://" },
		"a javascript url":    func(in *SaveAnnouncementInput) { in.CTATarget = "javascript:alert(1)" },
		"a relative path":     func(in *SaveAnnouncementInput) { in.CTATarget = "/events" },
		"ends when it starts": func(in *SaveAnnouncementInput) { in.StartsAt, in.EndsAt = &start, &start },
		"ends before it starts": func(in *SaveAnnouncementInput) {
			end := start.Add(-time.Hour)
			in.StartsAt, in.EndsAt = &start, &end
		},
		"an unknown frequency": func(in *SaveAnnouncementInput) { in.Frequency = "weekly" },
		"an unknown audience":  func(in *SaveAnnouncementInput) { in.Audience = "vip" },
	} {
		in := validAnnouncement()
		mutate(&in)
		if _, err := svc.Create(ctx, admin, in); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: %v, want a validation error", name, err)
		}
	}

	for _, target := range []string{
		"app://events", "app://event/" + uuid.NewString(), "app://plans", "app://likes", "app://redeem",
		"app://profile", "https://swipee.example/news?id=1",
	} {
		in := validAnnouncement()
		in.CTATarget = target
		if _, err := svc.Create(ctx, admin, in); err != nil {
			t.Errorf("target %s: %v", target, err)
		}
	}
	for _, fr := range AnnouncementFrequencies {
		for _, au := range AnnouncementAudiences {
			in := validAnnouncement()
			in.Frequency, in.Audience = entities.AnnouncementFrequency(strings.ToUpper(fr)), entities.AnnouncementAudience(au)
			if d, err := svc.Create(ctx, admin, in); err != nil || string(d.Frequency) != fr || string(d.Audience) != au {
				t.Errorf("%s/%s: %+v, %v", fr, au, d, err)
			}
		}
	}

	// An image must be an upload for announcements.
	in := validAnnouncement()
	cover := f.uploaded(entities.MediaPurposeEventCover)
	in.MediaID = &cover
	if _, err := svc.Create(ctx, admin, in); !errors.Is(err, services.ErrInvalidMedia) {
		t.Errorf("an event cover as the image: %v", err)
	}
}

func TestAdminAnnouncementLifecycle(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	svc, media := f.announcementService()
	admin := f.actorFor(f.admin(f.role(false, rbac.AnnouncementsView, rbac.AnnouncementsManage)))

	// Created with the defaults, trimmed.
	in := validAnnouncement()
	image := f.uploaded(entities.MediaPurposeAnnouncementImage)
	in.MediaID = &image
	d, err := svc.Create(ctx, admin, in)
	if err != nil {
		t.Fatal(err)
	}
	if d.Title != "Speed dating is here" || d.Body != "Join us on Saturday." || *d.CTALabel != "See events" || *d.CTATarget != "app://events" ||
		d.Frequency != entities.AnnouncementOnce || d.Audience != entities.AnnouncementAll || d.Priority != 5 ||
		d.Status != AnnouncementRunning || d.ViewCount != 0 || d.Media == nil || d.ImageURL != "https://cdn.example.test/"+image.String() {
		t.Fatalf("created = %+v (%s, %d views)", d.Announcement, d.Status, d.ViewCount)
	}
	id := d.ID

	// Seen by two users, one of them twice.
	for _, u := range []*entities.User{f.appUser("Ayu"), f.appUser("Budi")} {
		for i := 0; i < 2; i++ {
			if err := impl.NewAnnouncementRepository(f.db).MarkSeen(ctx, id, u.ID, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
	}
	if d, err = svc.Get(ctx, id); err != nil || d.ViewCount != 2 {
		t.Fatalf("get: %+v, %v", d, err)
	}
	rows, total, err := svc.List(ctx, repository.Page{Number: 1, Size: 100})
	if err != nil || total < 1 {
		t.Fatalf("list: %d, %v", total, err)
	}
	found := false
	for _, r := range rows {
		if r.ID == id {
			found = r.ViewCount == 2 && r.Status == AnnouncementRunning
		}
	}
	if !found {
		t.Fatal("the announcement is not listed with its 2 views")
	}

	// The derived status.
	now := time.Now()
	past, future := now.Add(-time.Hour), now.Add(time.Hour)
	for want, edit := range map[AnnouncementStatus]func(*SaveAnnouncementInput){
		AnnouncementPaused:    func(in *SaveAnnouncementInput) { in.IsActive = false; in.StartsAt = &future },
		AnnouncementScheduled: func(in *SaveAnnouncementInput) { in.StartsAt = &future },
		AnnouncementEnded:     func(in *SaveAnnouncementInput) { in.EndsAt = &past },
		AnnouncementRunning:   func(in *SaveAnnouncementInput) { in.StartsAt, in.EndsAt = &past, &future },
	} {
		in := validAnnouncement()
		edit(&in)
		if d, err := svc.Create(ctx, admin, in); err != nil || d.Status != want {
			t.Errorf("status: %+v, %v; want %s", d, err, want)
		}
	}

	// Replacing the image deletes the old one; the button can be removed.
	in = validAnnouncement()
	replacement := f.uploaded(entities.MediaPurposeAnnouncementImage)
	in.MediaID, in.CTALabel, in.CTATarget, in.Frequency, in.IsActive = &replacement, "", "", entities.AnnouncementDaily, false
	if d, err = svc.Update(ctx, admin, id, in); err != nil {
		t.Fatal(err)
	}
	if *d.MediaID != replacement || d.CTALabel != nil || d.CTATarget != nil || d.Frequency != entities.AnnouncementDaily ||
		d.Status != AnnouncementPaused || d.ViewCount != 2 || !media.deleted[image] || media.deleted[replacement] {
		t.Fatalf("updated = %+v (%s), deleted %v", d.Announcement, d.Status, media.deleted)
	}
	if _, err := svc.Update(ctx, admin, uuid.New(), validAnnouncement()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("updating an unknown announcement: %v", err)
	}

	// Deleting removes the views and the image.
	if err := svc.Delete(ctx, admin, id); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get after delete: %v", err)
	}
	var views int64
	f.db.Model(&entities.AnnouncementView{}).Where("announcement_id = ?", id).Count(&views)
	if views != 0 || !media.deleted[replacement] {
		t.Fatalf("after delete: %d views, deleted %v", views, media.deleted)
	}
	if err := svc.Delete(ctx, admin, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleting twice: %v", err)
	}

	for action, n := range map[string]int64{ActionAnnouncementCreate: 1, ActionAnnouncementUpdate: 1, ActionAnnouncementDelete: 1} {
		if got := f.auditCount(action, id.String()); got != n {
			t.Errorf("audit %s = %d, want %d", action, got, n)
		}
	}
}
