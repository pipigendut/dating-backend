package adminsvc

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/rbac"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
)

func (f *fixture) eventService() *EventService {
	auditor := NewAuditor(impl.NewAuditRepository(f.db))
	users := NewUserService(impl.NewBackofficeRepository(f.db), impl.NewCatalogRepository(f.db), impl.NewSessionRepo(f.db), impl.NewDeviceRepository(f.db), nil, auditor)
	return NewEventService(impl.NewEventRepository(f.db), users, nil, nil, auditor)
}

func validEvent() SaveEventInput {
	start := time.Now().Add(24 * time.Hour).Truncate(time.Second)
	return SaveEventInput{
		Title: " Jakarta speed dating ", Location: "Kemang", City: "  South   Jakarta ", StartsAt: start, EndsAt: start.Add(3 * time.Hour),
		Quota: 20, MaxQuota: 50, PrimaryColor: "e11d48", SecondaryColor: "#fdf2f8", Visibility: entities.EventPrivate,
	}
}

func TestAdminEventLifecycle(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	svc := f.eventService()
	admin := f.actorFor(f.admin(f.role(false, rbac.EventsView, rbac.EventsManage)))
	org, org2, alice := f.appUser("Org"), f.appUser("Org Two"), f.appUser("Alice")

	// Validation.
	for name, mutate := range map[string]func(*SaveEventInput){
		"no title":              func(in *SaveEventInput) { in.Title = "  " },
		"ends before it starts": func(in *SaveEventInput) { in.EndsAt = in.StartsAt.Add(-time.Hour) },
		"max below quota":       func(in *SaveEventInput) { in.MaxQuota = 5 },
		"a bad color":           func(in *SaveEventInput) { in.PrimaryColor = "red" },
		"no visibility":         func(in *SaveEventInput) { in.Visibility = "" },
		"a zero quota":          func(in *SaveEventInput) { in.Quota = 0 },
	} {
		in := validEvent()
		mutate(&in)
		if _, err := svc.Create(ctx, admin, in); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: %v, want a validation error", name, err)
		}
	}

	d, err := svc.Create(ctx, admin, validEvent())
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != entities.EventStatusDraft || d.Title != "Jakarta speed dating" || d.City != "South Jakarta" || d.PrimaryColor != "#E11D48" || d.SecondaryColor != "#FDF2F8" {
		t.Fatalf("created = %+v", d.Event)
	}
	id := d.ID

	// Publishing needs an organizer.
	if _, err := svc.Publish(ctx, admin, id); !errors.Is(err, ErrValidation) {
		t.Fatalf("publishing without organizers: %v", err)
	}
	if _, err := svc.AddOrganizer(ctx, admin, id, org.ID); err != nil {
		t.Fatal(err)
	}
	if d, err = svc.AddOrganizer(ctx, admin, id, org2.ID); err != nil || len(d.Organizers) != 2 {
		t.Fatalf("two organizers: %d, %v", len(d.Organizers), err)
	}
	if _, err := svc.AddOrganizer(ctx, admin, id, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an unknown user as organizer: %v", err)
	}
	if d, err = svc.RemoveOrganizer(ctx, admin, id, org2.ID); err != nil || len(d.Organizers) != 1 {
		t.Fatalf("removing an organizer: %v", err)
	}
	if _, err := svc.Publish(ctx, admin, id); err != nil {
		t.Fatal(err)
	}

	// A participant cannot also organize.
	if err := f.db.Exec("INSERT INTO event_participants (id, event_id, entity_id) VALUES (?, ?, ?)", uuid.New(), id, alice.EntityID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddOrganizer(ctx, admin, id, alice.ID); !errors.Is(err, ErrValidation) {
		t.Fatalf("a participant as organizer: %v", err)
	}
	// The quota cannot drop below the participants.
	in := validEvent()
	in.Quota, in.MaxQuota = 0, 0
	if _, err := svc.Update(ctx, admin, id, in); !errors.Is(err, ErrValidation) {
		t.Fatalf("quota below participants: %v", err)
	}
	in = validEvent()
	in.Title = "Renamed"
	if d, err = svc.Update(ctx, admin, id, in); err != nil || d.Title != "Renamed" || d.Status != entities.EventStatusPublished {
		t.Fatalf("update: %+v, %v", d, err)
	}

	// Removing a participant.
	rows, total, _ := svc.Participants(ctx, id, repository.Page{})
	if total != 1 || rows[0].Name != "Alice" {
		t.Fatalf("participants = %+v", rows)
	}
	if err := svc.RemoveParticipant(ctx, admin, id, alice.EntityID); err != nil {
		t.Fatal(err)
	}
	if _, total, _ := svc.Participants(ctx, id, repository.Page{}); total != 0 {
		t.Fatal("the participant is still listed")
	}

	// Status moves: only in order; cancel only before the end.
	if _, err := svc.End(ctx, admin, id); !errors.Is(err, ErrConflict) {
		t.Fatalf("ending a published event: %v", err)
	}
	if _, err := svc.Start(ctx, admin, id); err != nil {
		t.Fatal(err)
	}
	if d, err = svc.End(ctx, admin, id); err != nil || d.EndedAt == nil {
		t.Fatalf("end: %v", err)
	}
	if _, err := svc.Cancel(ctx, admin, id); !errors.Is(err, ErrConflict) {
		t.Fatalf("cancelling an ended event: %v", err)
	}

	other, _ := svc.Create(ctx, admin, validEvent())
	if d, err = svc.Cancel(ctx, admin, other.ID); err != nil || d.Status != entities.EventStatusCancelled {
		t.Fatalf("cancelling a draft: %v", err)
	}
	if _, err := svc.Update(ctx, admin, other.ID, validEvent()); !errors.Is(err, ErrConflict) {
		t.Fatalf("editing a cancelled event: %v", err)
	}

	// Lists filter by status, and everything is audited.
	if _, total, _ := svc.List(ctx, repository.EventFilter{Status: entities.EventStatusCancelled}); total < 1 {
		t.Fatal("the cancelled event is not listed")
	}
	for action, want := range map[string]int64{
		ActionEventCreate: 1, ActionEventOrganizerAdd: 2, ActionEventOrganizerRemove: 1,
		ActionEventStatus: 3, ActionEventParticipantRemove: 1, ActionEventUpdate: 1,
	} {
		if n := f.auditCount(action, id.String()); n != want {
			t.Errorf("audit %s = %d, want %d", action, n, want)
		}
	}
}
