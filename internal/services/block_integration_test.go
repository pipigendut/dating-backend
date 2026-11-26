package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/rand/v2"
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
	// The test database is shared with other tests: ask for every candidate,
	// not a page that others' users could fill.
	got, err := f.svc.GetSwipeUserCandidates(context.Background(), u.ID, SwipeFilter{SwiperEntityID: u.EntityID}, 1_000_000)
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
	if n, _ := swipes.CountLikesYou(ctx, []uuid.UUID{alice.EntityID}, 24, 0); n != 1 {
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
	if n, _ := swipes.CountLikesYou(ctx, []uuid.UUID{bob.EntityID}, 24, 0); n != 0 {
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

// The like lists drop a like once either side blocks the other, and keep
// every other like. No one matches here, so only blocks can filter.
func TestBlockFiltersLikeLists(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t, 100)
	alice, bob, carol, dave := f.user("alice"), f.user("bob"), f.user("carol"), f.user("dave")
	swipes := impl.NewSwipeRepository(f.db)
	for _, s := range [][2]*entities.User{{bob, alice}, {carol, alice}, {dave, alice}, {bob, carol}} {
		if _, err := f.swipe(s[0], s[0].EntityID, s[1].EntityID, entities.SwipeDirectionLike); err != nil {
			t.Fatal(err)
		}
	}
	likers := func(u *entities.User) map[uuid.UUID]bool {
		t.Helper()
		got, err := swipes.GetLikesYou(ctx, []uuid.UUID{u.EntityID}, 50, 0, 24, 0)
		if err != nil {
			t.Fatal(err)
		}
		n, err := swipes.CountLikesYou(ctx, []uuid.UUID{u.EntityID}, 24, 0)
		if err != nil {
			t.Fatal(err)
		}
		if int(n) != len(got) {
			t.Fatalf("count = %d but the list has %d", n, len(got))
		}
		ids := map[uuid.UUID]bool{}
		for _, s := range got {
			ids[s.SwiperEntityID] = true
		}
		return ids
	}
	liked := func(u *entities.User) map[uuid.UUID]bool {
		t.Helper()
		got, err := swipes.GetLikesSent(ctx, []uuid.UUID{u.EntityID}, 50, 0, 24)
		if err != nil {
			t.Fatal(err)
		}
		ids := map[uuid.UUID]bool{}
		for _, s := range got {
			ids[s.SwipedEntityID] = true
		}
		return ids
	}

	if l := likers(alice); len(l) != 3 {
		t.Fatalf("alice has %d likes before any block, want 3", len(l))
	}
	if l := liked(bob); !l[alice.EntityID] || !l[carol.EntityID] {
		t.Fatalf("bob's sent likes before any block = %v", l)
	}

	// alice blocks bob, and dave blocks alice.
	if err := f.blocks().Block(ctx, alice.ID, bob.EntityID); err != nil {
		t.Fatal(err)
	}
	if err := f.blocks().Block(ctx, dave.ID, alice.EntityID); err != nil {
		t.Fatal(err)
	}
	if l := likers(alice); len(l) != 1 || !l[carol.EntityID] {
		t.Fatalf("alice's likes after blocking = %v, want only carol", l)
	}
	if l := liked(bob); len(l) != 1 || !l[carol.EntityID] {
		t.Fatalf("bob's sent likes after alice blocked him = %v, want only carol", l)
	}
	if l := likers(carol); len(l) != 1 || !l[bob.EntityID] {
		t.Fatalf("carol's likes = %v; a block between others must not touch them", l)
	}
}

// blocked_entity_ids (and entities_blocked, built on it) must give exactly the
// answers of the original per-pair rule from migration 000008, kept here as
// the reference. Random users, groups and blocks; every pair is compared.
func TestBlockedEntityIDsMatchesPairRule(t *testing.T) {
	for seed := range uint64(4) {
		t.Run(fmt.Sprintf("seed %d", seed), func(t *testing.T) { checkBlockRuleEquivalence(t, seed) })
	}
}

func checkBlockRuleEquivalence(t *testing.T, seed uint64) {
	f := newSwipeFixture(t, 100)
	rng := rand.New(rand.NewPCG(seed, 11))

	var users []*entities.User
	for i := range 14 {
		users = append(users, f.user(fmt.Sprintf("u%d", i)))
	}
	all := []uuid.UUID{}
	for _, u := range users {
		all = append(all, u.EntityID)
	}
	for i := range 6 {
		a, b := users[rng.IntN(len(users))], users[rng.IntN(len(users))]
		if a == b {
			continue
		}
		all = append(all, f.group(fmt.Sprintf("g%d", i), a, b).EntityID)
	}
	for range 18 {
		blocker, target := users[rng.IntN(len(users))], all[rng.IntN(len(all))]
		if target == blocker.EntityID {
			continue
		}
		f.db.Exec("INSERT INTO user_blocks (id, blocker_user_id, blocked_entity_id) VALUES (?, ?, ?) ON CONFLICT DO NOTHING", uuid.New(), blocker.ID, target)
	}

	const reference = `SELECT EXISTS (
		SELECT 1 FROM user_blocks b
		WHERE (
			b.blocker_user_id IN (SELECT user_id FROM entity_user_ids(@p))
			AND (b.blocked_entity_id = @q
			     OR b.blocked_entity_id IN (SELECT u.entity_id FROM users u WHERE u.id IN (SELECT user_id FROM entity_user_ids(@q))))
		) OR (
			b.blocker_user_id IN (SELECT user_id FROM entity_user_ids(@q))
			AND (b.blocked_entity_id = @p
			     OR b.blocked_entity_id IN (SELECT u.entity_id FROM users u WHERE u.id IN (SELECT user_id FROM entity_user_ids(@p))))
		))`

	blockedPairs := 0
	for _, p := range all {
		var set []uuid.UUID
		if err := f.db.Raw("SELECT entity_id FROM blocked_entity_ids(?)", p).Scan(&set).Error; err != nil {
			t.Fatal(err)
		}
		inSet := map[uuid.UUID]bool{}
		for _, id := range set {
			inSet[id] = true
		}
		for _, q := range all {
			var want, got bool
			if err := f.db.Raw(reference, sql.Named("p", p), sql.Named("q", q)).Scan(&want).Error; err != nil {
				t.Fatal(err)
			}
			if err := f.db.Raw("SELECT entities_blocked(?, ?)", p, q).Scan(&got).Error; err != nil {
				t.Fatal(err)
			}
			if got != want || inSet[q] != want {
				t.Errorf("p=%s q=%s: reference %v, entities_blocked %v, in blocked_entity_ids %v", p, q, want, got, inSet[q])
			}
			if want {
				blockedPairs++
			}
		}
	}
	// Guard against a vacuous pass: the random graph must block some pairs and not others.
	if blockedPairs == 0 || blockedPairs == len(all)*len(all) {
		t.Fatalf("%d of %d pairs blocked; the random graph is degenerate", blockedPairs, len(all)*len(all))
	}
	t.Logf("%d entities, %d of %d pairs blocked, all match", len(all), blockedPairs, len(all)*len(all))
}

// A function not marked PARALLEL SAFE takes the whole discovery query off
// parallel workers, which made it three times slower on 200k users.
func TestBlockFunctionsAreParallelSafe(t *testing.T) {
	f := newSwipeFixture(t, 100)
	var rows []struct {
		Proname     string
		Proparallel string
	}
	if err := f.db.Raw(`SELECT proname, proparallel::text FROM pg_proc
		WHERE proname IN ('entity_user_ids', 'blocked_entity_ids', 'entities_blocked')
		  AND pronamespace = current_schema()::regnamespace`).Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("found %d of the 3 block functions: %+v", len(rows), rows)
	}
	for _, r := range rows {
		if r.Proparallel != "s" {
			t.Errorf("%s is not PARALLEL SAFE (proparallel=%q)", r.Proname, r.Proparallel)
		}
	}
}
