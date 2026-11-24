package services

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
)

func (f *swipeFixture) blocks() *BlockService {
	return NewBlockService(impl.NewBlockRepository(f.db), impl.NewEntityRepository(f.db), nil)
}

// userCandidates returns the entity IDs alice would be shown.
func (f *swipeFixture) userCandidates(u *entities.User) map[uuid.UUID]bool {
	f.t.Helper()
	// Each call records impressions, and recently shown profiles are held
	// back for a while; start clean so only blocks decide.
	f.db.Exec("DELETE FROM entity_impressions")
	got, err := f.svc.GetSwipeUserCandidates(context.Background(), u.ID, SwipeFilter{SwiperEntityID: u.EntityID}, 100)
	if err != nil {
		f.t.Fatalf("candidates: %v", err)
	}
	ids := map[uuid.UUID]bool{}
	for _, c := range got {
		ids[c.Entity.ID] = true
	}
	return ids
}

func TestBlockHidesBothSidesFromDiscovery(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t, 100)
	alice, bob, carol := f.user("alice"), f.user("bob"), f.user("carol")

	// Control: without a block, both show up.
	if seen := f.userCandidates(alice); !seen[bob.EntityID] || !seen[carol.EntityID] {
		t.Fatalf("before blocking alice sees bob=%v carol=%v; the test setup is off", seen[bob.EntityID], seen[carol.EntityID])
	}

	if err := f.blocks().Block(ctx, alice.ID, bob.EntityID); err != nil {
		t.Fatal(err)
	}
	if seen := f.userCandidates(alice); seen[bob.EntityID] || !seen[carol.EntityID] {
		t.Fatalf("after blocking: alice sees bob=%v (want false) carol=%v (want true)", seen[bob.EntityID], seen[carol.EntityID])
	}
	if f.userCandidates(bob)[alice.EntityID] {
		t.Fatal("bob still sees alice, who blocked him")
	}

	// Swiping on a blocked entity is refused, either way.
	if _, err := f.swipe(bob, bob.EntityID, alice.EntityID, entities.SwipeDirectionLike); !errors.Is(err, ErrEntityNotFound) {
		t.Fatalf("bob swiping on alice: err = %v, want ErrEntityNotFound", err)
	}

	// Unblocking restores discovery.
	if err := f.blocks().Unblock(ctx, alice.ID, bob.EntityID); err != nil {
		t.Fatal(err)
	}
	if !f.userCandidates(alice)[bob.EntityID] {
		t.Fatal("bob did not come back after unblocking")
	}
	if err := f.blocks().Unblock(ctx, alice.ID, bob.EntityID); !errors.Is(err, ErrBlockNotFound) {
		t.Fatalf("unblocking twice: err = %v", err)
	}
}

func TestBlockCoversGroups(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t, 100)
	alice, bob, dave, erin := f.user("alice"), f.user("bob"), f.user("dave"), f.user("erin")
	aliceGroup := f.group("alice & erin", alice, erin)
	bobGroup := f.group("bob & dave", bob, dave)
	b := f.blocks()

	if blocked, _ := b.Between(ctx, aliceGroup.EntityID, bobGroup.EntityID); blocked {
		t.Fatal("groups are blocked before anyone blocked anyone")
	}

	// Blocking a user hides the groups they are in, and the blocker's groups.
	if err := b.Block(ctx, alice.ID, bob.EntityID); err != nil {
		t.Fatal(err)
	}
	for name, pair := range map[string][2]uuid.UUID{
		"alice and bob's group":         {alice.EntityID, bobGroup.EntityID},
		"alice's group and bob":         {aliceGroup.EntityID, bob.EntityID},
		"alice's group and bob's group": {aliceGroup.EntityID, bobGroup.EntityID},
	} {
		if blocked, err := b.Between(ctx, pair[0], pair[1]); err != nil || !blocked {
			t.Errorf("%s: blocked = %v (%v), want true", name, blocked, err)
		}
	}
	// People who were not involved are not affected.
	if blocked, _ := b.Between(ctx, erin.EntityID, dave.EntityID); blocked {
		t.Error("erin and dave were blocked by someone else's block")
	}

	// Blocking a group hides that group, not its members one by one.
	if err := b.Block(ctx, erin.ID, bobGroup.EntityID); err != nil {
		t.Fatal(err)
	}
	if blocked, _ := b.Between(ctx, erin.EntityID, bobGroup.EntityID); !blocked {
		t.Error("erin still sees the group she blocked")
	}
	if blocked, _ := b.Between(ctx, erin.EntityID, dave.EntityID); blocked {
		t.Error("blocking a group blocked its members individually")
	}
}

func TestBlockRules(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t, 100)
	alice, bob := f.user("alice"), f.user("bob")
	group := f.group("alice & bob", alice, bob)
	b := f.blocks()

	if err := b.Block(ctx, alice.ID, alice.EntityID); !errors.Is(err, ErrCannotBlockSelf) {
		t.Fatalf("blocking yourself: err = %v", err)
	}
	if err := b.Block(ctx, alice.ID, group.EntityID); !errors.Is(err, ErrCannotBlockSelf) {
		t.Fatalf("blocking your own group: err = %v", err)
	}
	if err := b.Block(ctx, alice.ID, uuid.New()); !errors.Is(err, ErrEntityNotFound) {
		t.Fatalf("blocking nothing: err = %v", err)
	}
	carol := f.user("carol")
	for range 2 {
		if err := b.Block(ctx, alice.ID, carol.EntityID); err != nil {
			t.Fatalf("blocking again must be harmless: %v", err)
		}
	}
	list, err := b.List(ctx, alice.ID)
	if err != nil || len(list) != 1 || list[0].BlockedEntity == nil || list[0].BlockedEntity.User == nil || list[0].BlockedEntity.User.ID != carol.ID {
		t.Fatalf("list = %+v, %v; want carol once, loaded", list, err)
	}
	if hidden, _ := b.HiddenFrom(ctx, carol.ID, alice.EntityID); !hidden {
		t.Fatal("alice's profile is still visible to carol")
	}
}

func TestBlockFiltersLikesAndLocksChat(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t, 100)
	alice, bob := f.user("alice"), f.user("bob")
	swipes := impl.NewSwipeRepository(f.db)

	// bob likes alice; alice sees the like.
	if _, err := f.swipe(bob, bob.EntityID, alice.EntityID, entities.SwipeDirectionLike); err != nil {
		t.Fatal(err)
	}
	if n, _ := swipes.CountLikesYou(ctx, []uuid.UUID{alice.EntityID}, 24); n != 1 {
		t.Fatalf("likes before blocking = %d, want 1", n)
	}

	// They match (alice likes back), which opens a conversation.
	if m, err := f.swipe(alice, alice.EntityID, bob.EntityID, entities.SwipeDirectionLike); err != nil || m == nil {
		t.Fatalf("match: %v, %v", m, err)
	}
	chats := impl.NewChatRepository(f.db)
	conv, err := chats.GetConversationByEntityID(ctx, f.matchID(alice.EntityID, bob.EntityID))
	if err != nil {
		t.Fatal(err)
	}
	status, _ := chats.BlockStatus(ctx, alice.ID, []uuid.UUID{conv.ID})
	if status[conv.ID].Blocked {
		t.Fatal("the chat is locked before any block")
	}

	// The conversation is one a block between alice and bob can affect, and
	// unrelated users' blocks do not reach it.
	if ids, err := chats.ConversationsAffectedByBlock(ctx, alice.ID, bob.EntityID); err != nil || len(ids) != 1 || ids[0] != conv.ID {
		t.Fatalf("affected conversations = %v, %v; want [%s]", ids, err, conv.ID)
	}
	if ids, _ := chats.ConversationsAffectedByBlock(ctx, f.user("zoe").ID, bob.EntityID); len(ids) != 0 {
		t.Fatalf("a stranger's block reaches %v", ids)
	}

	if err := f.blocks().Block(ctx, alice.ID, bob.EntityID); err != nil {
		t.Fatal(err)
	}
	if n, _ := swipes.CountLikesYou(ctx, []uuid.UUID{bob.EntityID}, 24); n != 0 {
		t.Fatalf("bob still sees alice's like after she blocked him (%d)", n)
	}
	mine, _ := chats.BlockStatus(ctx, alice.ID, []uuid.UUID{conv.ID})
	theirs, _ := chats.BlockStatus(ctx, bob.ID, []uuid.UUID{conv.ID})
	if !mine[conv.ID].Blocked || !mine[conv.ID].ByMe {
		t.Fatalf("alice's view of the chat = %+v, want locked by her", mine[conv.ID])
	}
	if !theirs[conv.ID].Blocked || theirs[conv.ID].ByMe {
		t.Fatalf("bob's view of the chat = %+v, want locked, not by him", theirs[conv.ID])
	}
}

func (f *swipeFixture) matchID(a, b uuid.UUID) uuid.UUID {
	f.t.Helper()
	var m entities.Match
	if err := f.db.Where("(entity1_id = ? AND entity2_id = ?) OR (entity1_id = ? AND entity2_id = ?)", a, b, b, a).First(&m).Error; err != nil {
		f.t.Fatal(err)
	}
	return m.ID
}
