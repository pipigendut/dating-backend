package adminsvc

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
)

func (f *fixture) appUser(name string) *entities.User {
	f.t.Helper()
	ent := &entities.Entity{Type: entities.EntityTypeUser}
	if err := f.db.Create(ent).Error; err != nil {
		f.t.Fatal(err)
	}
	email := name + "-" + uuid.NewString()[:8] + "@example.test"
	u := &entities.User{EntityID: ent.ID, Email: &email, FullName: name, Status: entities.UserStatusActive, DateOfBirth: time.Date(1995, 1, 1, 0, 0, 0, 0, time.UTC)}
	u.ID = uuid.New()
	if err := f.db.Omit("Entity").Create(u).Error; err != nil {
		f.t.Fatal(err)
	}
	return u
}

func (f *fixture) appGroup(name string, members ...*entities.User) *entities.Group {
	f.t.Helper()
	ent := &entities.Entity{Type: entities.EntityTypeGroup}
	if err := f.db.Create(ent).Error; err != nil {
		f.t.Fatal(err)
	}
	g := &entities.Group{EntityID: ent.ID, Name: name, CreatedBy: members[0].ID}
	if err := f.db.Create(g).Error; err != nil {
		f.t.Fatal(err)
	}
	for _, m := range members {
		if err := f.db.Create(&entities.GroupMember{GroupID: g.ID, UserID: m.ID}).Error; err != nil {
			f.t.Fatal(err)
		}
	}
	return g
}

func TestUserBlocksForModeration(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	blocks := impl.NewBlockRepository(f.db)
	users := NewUserService(impl.NewBackofficeRepository(f.db), nil, nil, nil, nil, nil)

	alice, bob, carol, dave := f.appUser("Alice"), f.appUser("Bob"), f.appUser("Carol"), f.appUser("Dave")
	daveGroup := f.appGroup("Dave & Carol", dave, carol)
	aliceGroup := f.appGroup("Alice & Bob", alice, bob)

	// alice blocks bob (a user) and dave's group; carol blocks alice; dave
	// blocks the group alice is in.
	for _, b := range []struct{ by, entity uuid.UUID }{
		{alice.ID, bob.EntityID}, {alice.ID, daveGroup.EntityID}, {carol.ID, alice.EntityID}, {dave.ID, aliceGroup.EntityID},
	} {
		if err := blocks.Create(ctx, b.by, b.entity); err != nil {
			t.Fatal(err)
		}
	}

	got, err := users.Blocks(ctx, alice.ID)
	if err != nil {
		t.Fatal(err)
	}

	if len(got.Blocked) != 2 {
		t.Fatalf("alice blocked %d, want 2: %+v", len(got.Blocked), got.Blocked)
	}
	byName := map[string]bool{}
	for _, b := range got.Blocked {
		byName[b.Name] = true
		if b.Name == "Bob" && (b.EntityType != "user" || b.UserID == nil || *b.UserID != bob.ID) {
			t.Errorf("bob's entry = %+v, want a user linking to bob", b)
		}
		if b.Name == "Dave & Carol" && (b.EntityType != "group" || b.UserID != nil) {
			t.Errorf("the group's entry = %+v, want a group without a user", b)
		}
	}
	if !byName["Bob"] || !byName["Dave & Carol"] {
		t.Fatalf("blocked = %+v", got.Blocked)
	}

	if len(got.BlockedBy) != 2 {
		t.Fatalf("alice was blocked by %d, want 2 (carol directly, dave via her group): %+v", len(got.BlockedBy), got.BlockedBy)
	}
	for _, b := range got.BlockedBy {
		switch b.UserID {
		case carol.ID:
			if b.GroupName != "" {
				t.Errorf("carol blocked alice directly, but group = %q", b.GroupName)
			}
		case dave.ID:
			if b.GroupName != "Alice & Bob" {
				t.Errorf("dave blocked alice's group, but group = %q", b.GroupName)
			}
		default:
			t.Errorf("unexpected blocker %+v", b)
		}
	}

	// bob was not blocked through alice's group by alice herself; he only
	// shows dave's block on the group he shares with alice.
	bobs, _ := users.Blocks(ctx, bob.ID)
	if len(bobs.Blocked) != 0 || len(bobs.BlockedBy) != 2 {
		t.Fatalf("bob: blocked %d, blocked by %d; want 0 and 2 (alice directly, dave via the group)", len(bobs.Blocked), len(bobs.BlockedBy))
	}

	if _, err := users.Blocks(ctx, uuid.New()); err == nil {
		t.Fatal("an unknown user did not fail")
	}
}
