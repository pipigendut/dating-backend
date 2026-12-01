package services

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
)

// running creates an ongoing event with the given participants.
func (f *eventFixture) running(org *entities.User, people ...*entities.User) *entities.Event {
	f.t.Helper()
	e := f.event(entities.EventStatusPublished, 50, 50, org)
	for _, u := range people {
		f.join(org, u, e)
	}
	if err := f.svc.Start(context.Background(), org.ID, e.ID); err != nil {
		f.t.Fatal(err)
	}
	e.Status = entities.EventStatusOngoing
	return e
}

func TestEventMatchesStaySecretUntilTheEnd(t *testing.T) {
	ctx := context.Background()
	f := newEventFixture(t)
	org, alice, bob, carol := f.user("org"), f.user("alice"), f.user("bob"), f.user("carol")
	e := f.running(org, alice, bob, carol)

	if err := f.svc.Like(ctx, alice.ID, e.ID, bob.EntityID); err != nil {
		t.Fatalf("first like: %v", err)
	}
	if err := f.svc.Like(ctx, alice.ID, e.ID, bob.EntityID); err != nil {
		t.Fatalf("liking again must be harmless: %v", err)
	}
	list, _ := f.svc.Participants(ctx, alice.ID, e.ID, repository.Page{})
	if !list.LikedByMe[bob.EntityID] || list.LikedByMe[carol.EntityID] {
		t.Fatalf("liked_by_me = %v", list.LikedByMe)
	}

	// bob likes back: a match, but nobody is told, and no chat appears.
	if err := f.svc.Like(ctx, bob.ID, e.ID, alice.EntityID); err != nil {
		t.Fatalf("mutual like: %v", err)
	}
	if n := f.count("SELECT count(*) FROM event_matches WHERE event_id = ?", e.ID); n != 1 {
		t.Fatalf("matches recorded = %d", n)
	}
	if n := len(f.notify.noticesOf("event_matches")); n != 0 {
		t.Fatalf("a match was announced during the event: %d notices", n)
	}
	for _, u := range []*entities.User{alice, bob} {
		if m, err := f.svc.Matches(ctx, u.ID, e.ID); err != nil || len(m) != 0 {
			t.Fatalf("%s sees matches during the event: %+v, %v", u.FullName, m, err)
		}
		if c, err := f.svc.Chats(ctx, u.ID, e.ID); err != nil || len(c) != 0 {
			t.Fatalf("%s has chats without opening one: %+v, %v", u.FullName, c, err)
		}
	}
	p, err := f.svc.Profile(ctx, alice.ID, e.ID, bob.EntityID)
	if err != nil || !p.LikedByMe || p.Match != nil || p.User.ID != bob.ID {
		t.Fatalf("bob's profile for alice gives the match away: %+v, %v", p, err)
	}

	// The organizers see every match, with totals.
	pairs, total, stats, err := f.svc.MatchPairs(ctx, org.ID, e.ID, "", repository.Page{})
	if err != nil || total != 1 || len(pairs) != 1 {
		t.Fatalf("organizer's matches = %+v (%d), %v", pairs, total, err)
	}
	if stats.Matches != 1 || stats.WithMatch != 2 || stats.Participants != 3 {
		t.Fatalf("stats = %+v; want 1 match, 2 people with one, 3 participants", stats)
	}
	if names := pairs[0].A.Name + "+" + pairs[0].B.Name; names != "alice+bob" && names != "bob+alice" {
		t.Fatalf("pair = %s", names)
	}
	if _, n, _, _ := f.svc.MatchPairs(ctx, org.ID, e.ID, "ALI", repository.Page{}); n != 1 {
		t.Fatalf("searching a name: %d", n)
	}
	if _, n, _, _ := f.svc.MatchPairs(ctx, org.ID, e.ID, "carol", repository.Page{}); n != 0 {
		t.Fatalf("searching someone without a match: %d", n)
	}
	if _, _, _, err := f.svc.MatchPairs(ctx, alice.ID, e.ID, "", repository.Page{}); !errors.Is(err, ErrNotEventOrganizer) {
		t.Fatalf("a participant listing the matches: %v", err)
	}

	// Unliking takes the match back; liking again makes it again.
	if err := f.svc.Unlike(ctx, alice.ID, e.ID, bob.EntityID); err != nil {
		t.Fatal(err)
	}
	if _, n, _, _ := f.svc.MatchPairs(ctx, org.ID, e.ID, "", repository.Page{}); n != 0 {
		t.Fatalf("the match survived the unlike: %d", n)
	}
	if err := f.svc.Like(ctx, alice.ID, e.ID, bob.EntityID); err != nil {
		t.Fatal(err)
	}

	// Who and what can be liked.
	for name, tc := range map[string]struct {
		by     *entities.User
		target uuid.UUID
		want   error
	}{
		"yourself":          {alice, alice.EntityID, ErrParticipantNotFound},
		"a non-participant": {alice, f.user("outsider").EntityID, ErrParticipantNotFound},
		"by the organizer":  {org, alice.EntityID, ErrNotEventParticipant},
		"the organizer":     {alice, org.EntityID, ErrParticipantNotFound},
	} {
		if err := f.svc.Like(ctx, tc.by.ID, e.ID, tc.target); !errors.Is(err, tc.want) {
			t.Errorf("liking %s: %v, want %v", name, err, tc.want)
		}
	}

	// The end reveals them: each side is told how many, the rest get the
	// ranking, and the pair has a chat that stays open.
	if err := f.svc.End(ctx, org.ID, e.ID); err != nil {
		t.Fatal(err)
	}
	told := map[uuid.UUID]bool{}
	for _, n := range f.notify.noticesOf("event_matches") {
		for _, id := range n.UserIDs {
			told[id] = true
		}
	}
	if len(told) != 2 || !told[alice.ID] || !told[bob.ID] {
		t.Fatalf("told of matches: %v; want alice and bob", told)
	}
	if r := f.notify.noticesOf("event_results"); len(r) != 1 || len(r[0].UserIDs) != 1 || r[0].UserIDs[0] != carol.ID {
		t.Fatalf("results notices = %+v; want carol only", r)
	}
	matches, err := f.svc.Matches(ctx, alice.ID, e.ID)
	if err != nil || len(matches) != 1 || matches[0].EntityID != bob.EntityID || matches[0].ConversationID == nil {
		t.Fatalf("alice's matches after the end = %+v, %v", matches, err)
	}
	if p, _ := f.svc.Profile(ctx, alice.ID, e.ID, bob.EntityID); p == nil || p.Match == nil || p.ConversationID == nil {
		t.Fatalf("bob's profile after the end = %+v", p)
	}
	chats, err := f.svc.Chats(ctx, bob.ID, e.ID)
	if err != nil || len(chats) != 1 || !chats[0].Matched || !chats[0].Open {
		t.Fatalf("bob's chats after the end = %+v, %v", chats, err)
	}
}

func TestEventChatsWithoutAMatch(t *testing.T) {
	ctx := context.Background()
	f := newEventFixture(t)
	org, alice, bob, carol := f.user("org"), f.user("alice"), f.user("bob"), f.user("carol")
	e := f.running(org, alice, bob, carol)
	chatRepo := impl.NewChatRepository(f.db)
	// canWrite is the send rule for event chats (SendMessage checks it first).
	canWrite := NewChatService(chatRepo, nil, nil, nil, nil, nil, nil, nil, nil).(*chatService).requireEventChatOpen

	// alice messages carol: no like, no match needed. Both get the same chat.
	conv, err := f.svc.OpenChat(ctx, alice.ID, e.ID, carol.EntityID)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := f.svc.OpenChat(ctx, carol.ID, e.ID, alice.EntityID); again != conv {
		t.Fatalf("carol opened another chat: %s, want %s", again, conv)
	}
	var c entities.Conversation
	if err := f.db.First(&c, "id = ?", conv).Error; err != nil {
		t.Fatal(err)
	}
	if c.Type != entities.ConversationTypeEvent || c.EventID == nil || *c.EventID != e.ID {
		t.Fatalf("event chat = %+v", c)
	}
	for _, u := range []*entities.User{alice, carol} {
		if in, _ := chatRepo.IsParticipant(ctx, conv, u.ID); !in {
			t.Fatalf("%s is not in the chat", u.FullName)
		}
	}
	if in, _ := chatRepo.IsParticipant(ctx, conv, bob.ID); in {
		t.Fatal("bob is in alice and carol's chat")
	}
	if err := canWrite(ctx, alice.ID, conv); err != nil {
		t.Fatalf("writing while the event runs: %v", err)
	}
	// It stays out of the app's own chat lists.
	if list, _ := chatRepo.GetNewMatches(ctx, alice.ID, 50, nil); len(list) != 0 {
		t.Fatalf("the event chat shows in the app's new matches: %d", len(list))
	}
	if p, _ := f.svc.Profile(ctx, carol.ID, e.ID, alice.EntityID); p == nil || p.ConversationID == nil || *p.ConversationID != conv {
		t.Fatalf("alice's profile for carol lacks their chat: %+v", p)
	}
	if list, _ := f.svc.Chats(ctx, carol.ID, e.ID); len(list) != 1 || list[0].EntityID != alice.EntityID || !list[0].Open {
		t.Fatalf("carol's chats = %+v", list)
	}

	// Who can be messaged.
	for name, tc := range map[string]struct {
		by     *entities.User
		target uuid.UUID
		want   error
	}{
		"yourself":          {alice, alice.EntityID, ErrParticipantNotFound},
		"a non-participant": {alice, f.user("outsider").EntityID, ErrParticipantNotFound},
		"by the organizer":  {org, alice.EntityID, ErrNotEventParticipant},
	} {
		if _, err := f.svc.OpenChat(ctx, tc.by.ID, e.ID, tc.target); !errors.Is(err, tc.want) {
			t.Errorf("messaging %s: %v, want %v", name, err, tc.want)
		}
	}

	// Removed from the event: cannot write any more.
	dave := f.user("dave")
	f.join(org, dave, e)
	withDave, err := f.svc.OpenChat(ctx, dave.ID, e.ID, alice.EntityID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.RemoveParticipant(ctx, org.ID, e.ID, dave.EntityID); err != nil {
		t.Fatal(err)
	}
	if err := canWrite(ctx, dave.ID, withDave); !errors.Is(err, ErrEventChatClosed) {
		t.Fatalf("a removed participant writing: %v", err)
	}

	// alice and bob match.
	if err := f.svc.Like(ctx, alice.ID, e.ID, bob.EntityID); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Like(ctx, bob.ID, e.ID, alice.EntityID); err != nil {
		t.Fatal(err)
	}
	withBob, err := f.svc.OpenChat(ctx, alice.ID, e.ID, bob.EntityID)
	if err != nil {
		t.Fatal(err)
	}

	// Once ended: only the matched pair's chat stays open, and no new chats.
	if err := f.svc.End(ctx, org.ID, e.ID); err != nil {
		t.Fatal(err)
	}
	if err := canWrite(ctx, alice.ID, conv); !errors.Is(err, ErrEventChatClosed) {
		t.Fatalf("writing in an unmatched chat after the end: %v", err)
	}
	if err := canWrite(ctx, alice.ID, withBob); err != nil {
		t.Fatalf("writing to a match after the end: %v", err)
	}
	if _, err := f.svc.OpenChat(ctx, carol.ID, e.ID, bob.EntityID); !errors.Is(err, ErrEventNotOngoing) {
		t.Fatalf("starting a chat after the end: %v", err)
	}
	list, _ := f.svc.Chats(ctx, alice.ID, e.ID)
	open := map[uuid.UUID]bool{}
	for _, r := range list {
		open[r.EntityID] = r.Open
	}
	if len(list) != 3 || !open[bob.EntityID] || open[carol.EntityID] || open[dave.EntityID] {
		t.Fatalf("alice's chats after the end = %+v", list)
	}

	// Other chats are not affected.
	if st, _ := chatRepo.EventChatState(ctx, uuid.New(), alice.ID); st.IsEvent {
		t.Fatal("a missing chat reads as an event chat")
	}
}

func TestEventComments(t *testing.T) {
	ctx := context.Background()
	f := newEventFixture(t)
	org, alice, bob, carol, dave := f.user("org"), f.user("alice"), f.user("bob"), f.user("carol"), f.user("dave")
	e := f.running(org, alice, bob, carol, dave)

	top, err := f.svc.AddComment(ctx, alice.ID, e.ID, bob.EntityID, nil, "  love your photos  ")
	if err != nil || top.Body != "love your photos" {
		t.Fatalf("comment: %+v, %v", top, err)
	}
	reply, err := f.svc.AddComment(ctx, bob.ID, e.ID, bob.EntityID, &top.ID, "thanks!")
	if err != nil {
		t.Fatal(err)
	}
	// A reply to a reply goes under the same top-level comment.
	deep, err := f.svc.AddComment(ctx, carol.ID, e.ID, bob.EntityID, &reply.ID, "same here")
	if err != nil || deep.ParentID == nil || *deep.ParentID != top.ID {
		t.Fatalf("reply to a reply: %+v, %v", deep, err)
	}
	// bob was told of alice's comment, alice of bob's reply (bob not of his own).
	notices := f.notify.noticesOf("event_comment")
	if len(notices) != 3 || notices[0].UserIDs[0] != bob.ID || notices[1].UserIDs[0] != alice.ID {
		t.Fatalf("comment notices = %+v", notices)
	}

	for name, tc := range map[string]struct {
		body string
		want error
	}{
		"empty":    {"   ", ErrInvalidComment},
		"too long": {strings.Repeat("x", entities.MaxEventCommentLength+1), ErrInvalidComment},
	} {
		if _, err := f.svc.AddComment(ctx, alice.ID, e.ID, bob.EntityID, nil, tc.body); !errors.Is(err, tc.want) {
			t.Errorf("%s comment: %v", name, err)
		}
	}
	if _, err := f.svc.AddComment(ctx, org.ID, e.ID, bob.EntityID, nil, "hi"); !errors.Is(err, ErrNotEventParticipant) {
		t.Fatalf("an organizer commenting: %v", err)
	}

	list, err := f.svc.Comments(ctx, dave.ID, e.ID, bob.EntityID, repository.Page{})
	if err != nil || list.Total != 1 || len(list.Rows) != 1 || len(list.Rows[0].Replies) != 2 || list.Rows[0].AuthorName != "alice" {
		t.Fatalf("comments for dave = %+v, %v", list, err)
	}
	if list.CanDelete[top.ID] {
		t.Fatal("dave may delete alice's comment on bob's profile")
	}
	if l, _ := f.svc.Comments(ctx, bob.ID, e.ID, bob.EntityID, repository.Page{}); !l.CanDelete[top.ID] || !l.CanDelete[deep.ID] {
		t.Fatal("bob may not delete comments on his own profile")
	}

	// Someone blocked does not see the other's comments.
	if err := f.blocks().Block(ctx, dave.ID, carol.EntityID); err != nil {
		t.Fatal(err)
	}
	l, _ := f.svc.Comments(ctx, dave.ID, e.ID, bob.EntityID, repository.Page{})
	for _, r := range l.Rows[0].Replies {
		if r.AuthorUserID == carol.ID {
			t.Fatal("dave sees the comment of carol, whom he blocked")
		}
	}

	// Deleting: not by just anyone; the profile's owner can.
	if err := f.svc.DeleteComment(ctx, dave.ID, e.ID, top.ID); !errors.Is(err, ErrNotEventOrganizer) {
		t.Fatalf("dave deleting alice's comment: %v", err)
	}
	if err := f.svc.DeleteComment(ctx, bob.ID, e.ID, top.ID); err != nil {
		t.Fatal(err)
	}
	if l, _ := f.svc.Comments(ctx, alice.ID, e.ID, bob.EntityID, repository.Page{}); l.Total != 0 {
		t.Fatalf("a deleted comment (and its replies) still shows: %+v", l)
	}
	// The replies are deleted too, by the same person, not just hidden.
	if n := f.count("SELECT count(*) FROM event_comments WHERE parent_id = ? AND (deleted_at IS NULL OR deleted_by_user_id <> ?)", top.ID, bob.ID); n != 0 {
		t.Fatalf("%d replies of the deleted comment are not deleted", n)
	}
	if _, err := f.svc.AddComment(ctx, alice.ID, e.ID, bob.EntityID, &top.ID, "reply to deleted"); !errors.Is(err, ErrCommentNotFound) {
		t.Fatalf("replying to a deleted comment: %v", err)
	}
	// The organizer can delete too.
	c2, _ := f.svc.AddComment(ctx, carol.ID, e.ID, alice.EntityID, nil, "hey")
	if err := f.svc.DeleteComment(ctx, org.ID, e.ID, c2.ID); err != nil {
		t.Fatalf("the organizer deleting: %v", err)
	}

	// Reporting a comment carries it as evidence.
	c3, _ := f.svc.AddComment(ctx, carol.ID, e.ID, alice.EntityID, nil, "you are ugly")
	if err := f.svc.ReportComment(ctx, alice.ID, e.ID, c3.ID, entities.ReportReasonHarassment, ""); err != nil {
		t.Fatal(err)
	}
	var rep entities.UserReport
	if err := f.db.First(&rep, "reported_entity_id = ? AND event_comment_id = ?", carol.EntityID, c3.ID).Error; err != nil {
		t.Fatal(err)
	}
	if rep.EventID == nil || *rep.EventID != e.ID || len(rep.Evidence) != 1 || rep.Evidence[0].Content != "you are ugly" {
		t.Fatalf("comment report = %+v", rep)
	}
	// A report cannot claim an event its reporter is not in.
	outsider := f.user("outsider")
	if err := f.reports().WithEvents(f.repo, impl.NewUserRepo(f.db)).Report(ctx, outsider.ID, ReportInput{EntityID: carol.EntityID, Reason: entities.ReportReasonScam, EventID: &e.ID}); !errors.Is(err, ErrInvalidReport) {
		t.Fatalf("an outsider tagging the event: %v", err)
	}

	// Comments only while the event runs.
	if err := f.svc.End(ctx, org.ID, e.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AddComment(ctx, alice.ID, e.ID, bob.EntityID, nil, "late"); !errors.Is(err, ErrEventNotOngoing) {
		t.Fatalf("commenting after the end: %v", err)
	}
}

func TestEventRankingIsFrozenAtTheEnd(t *testing.T) {
	ctx := context.Background()
	f := newEventFixture(t)
	org, a, b, c, d, e2 := f.user("org"), f.user("a"), f.user("b"), f.user("c"), f.user("d"), f.user("e")
	e := f.running(org, a, b, c, d, e2)

	if _, err := f.svc.Results(ctx, a.ID, e.ID, repository.Page{}); !errors.Is(err, ErrResultsNotReady) {
		t.Fatalf("results before the end: %v", err)
	}

	// b and c both get 2 likes; c reached 2 first, so c ranks above b.
	// d's like to b is dropped when d is removed, so b ends with 1.
	base := time.Now().Add(-time.Hour)
	likes := []struct {
		from, to *entities.User
		at       int
	}{
		{a, c, 1}, {e2, c, 2}, {a, b, 3}, {c, b, 4}, {d, b, 5}, {b, a, 6},
	}
	for _, l := range likes {
		if _, err := f.repo.Like(ctx, e.ID, l.from.EntityID, l.to.EntityID, base.Add(time.Duration(l.at)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.svc.RemoveParticipant(ctx, org.ID, e.ID, d.EntityID); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.End(ctx, org.ID, e.ID); err != nil {
		t.Fatal(err)
	}
	// a and b matched (a liked b, b liked a): they hear of their match, the
	// other two of the ranking.
	told := 0
	for _, kind := range []string{"event_results", "event_matches"} {
		for _, n := range f.notify.noticesOf(kind) {
			told += len(n.UserIDs)
		}
	}
	if told != 4 || len(f.notify.noticesOf("event_matches")) != 2 {
		t.Fatalf("told %d people (%d match notices), want the 4 participants and 2 match notices", told, len(f.notify.noticesOf("event_matches")))
	}

	all, err := f.svc.Results(ctx, org.ID, e.ID, repository.Page{Number: 1, Size: 50})
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	var counts []int
	for _, r := range all.Rows {
		order = append(order, r.Name)
		counts = append(counts, r.Likes)
	}
	if strings.Join(order, ",") != "c,b,a,e" || counts[0] != 2 || counts[1] != 2 || counts[2] != 1 || counts[3] != 0 {
		t.Fatalf("ranking = %v %v; want c(2), b(2: c's and a's), a(1), e(0)", order, counts)
	}

	// Frozen: a like after the end is refused and changes nothing.
	if err := f.svc.Like(ctx, e2.ID, e.ID, a.EntityID); !errors.Is(err, ErrEventNotOngoing) {
		t.Fatalf("liking after the end: %v", err)
	}
	if res, _ := f.repo.Like(ctx, e.ID, e2.EntityID, a.EntityID, time.Now()); !res.Closed {
		t.Fatal("the repository accepted a like after the end")
	}

	// A participant sees the top 10 and their own place.
	mine, err := f.svc.Results(ctx, e2.ID, e.ID, repository.Page{Number: 1, Size: 50})
	if err != nil || mine.Mine == nil || mine.Mine.Rank != 4 || len(mine.Rows) != 4 {
		t.Fatalf("e's view = %+v, %v", mine, err)
	}
	// They see the like counts of the first two places only, their own
	// included; the organizer sees every count.
	for rank, want := range map[int]bool{1: true, 2: true, 3: false, 4: false} {
		if got := mine.ShowsLikes(rank); got != want {
			t.Errorf("participant sees the likes of place %d: %v, want %v", rank, got, want)
		}
		if !all.ShowsLikes(rank) {
			t.Errorf("organizer does not see the likes of place %d", rank)
		}
	}
}
