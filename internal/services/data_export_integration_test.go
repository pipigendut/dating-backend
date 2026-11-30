package services

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
)

// The export holds everything about the requester, with the other people in
// it only as names and entity ids: none of their emails, birthdays,
// coordinates or messages.
func TestDataExportHoldsTheUsersDataAndNotOthers(t *testing.T) {
	ctx := context.Background()
	s := newSessionFixture(t)
	v := newVerificationFixture(t, "manual")
	db := s.db

	sub := "g-" + uuid.NewString()[:8]
	email := uniqueEmail("exporter")
	me := s.registerWithGoogle(sub, email)
	s.signIn(me, phone("phone-"+sub))

	// Profile, a photo, a selfie under review.
	lat, lng := -6.2088, 106.8456
	db.Model(&entities.User{}).Where("id = ?", me.ID).Updates(map[string]any{"bio": "likes ramen", "latitude": lat, "longitude": lng, "location_city": "Jakarta"})
	photo := v.upload(me.ID, entities.MediaPurposeProfilePhoto)
	if _, err := v.media.Attach(ctx, photo.ID, me.ID, entities.MediaPurposeProfilePhoto); err != nil {
		t.Fatal(err)
	}
	if err := db.Omit("Media").Create(&entities.Photo{UserID: me.ID, MediaID: photo.ID, IsMain: true}).Error; err != nil {
		t.Fatal(err)
	}
	selfie := v.upload(me.ID, entities.MediaPurposeVerificationSelfie)
	if _, err := v.svc.Submit(ctx, me.ID, selfie.ID); err != nil {
		t.Fatal(err)
	}

	// Someone else, with private details of their own.
	other := s.user("Bima")
	otherLat := -7.7956123
	db.Model(&entities.User{}).Where("id = ?", other.ID).Updates(map[string]any{
		"date_of_birth": time.Date(1988, 3, 14, 0, 0, 0, 0, time.UTC), "latitude": otherLat, "longitude": 110.3695, "bio": "bima private bio",
	})
	crush := s.user("Citra")
	blocked := s.user("Dodi")

	// A match and its chat, a like with no answer, a block, a report.
	conv := s.chatWith(me, other, me.EntityID, other.EntityID, "hello from me", "a secret from Bima")
	// A match the user ended: its chat is kept for a while after the unmatch.
	former := s.user("Eka")
	endedConv := s.chatWith(me, former, me.EntityID, former.EntityID, "see you around")
	s.unmatch(me, me.EntityID, former.EntityID)
	if _, err := s.swipe(me, me.EntityID, crush.EntityID, entities.SwipeDirectionLike); err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.Create(&entities.UserBlock{ID: uuid.New(), CreatedAt: time.Now(), BlockerUserID: me.ID, BlockedEntityID: blocked.EntityID}).Error)
	must(db.Create(&entities.UserReport{
		ID: uuid.New(), ReporterUserID: me.ID, ReportedEntityID: blocked.EntityID, Reason: entities.ReportReasonScam,
		Details: "asked for money", TargetType: "user", TargetName: "Dodi", Status: entities.ReportStatusActioned,
		ResolutionNote: "moderator-only note", TargetUserIDs: []uuid.UUID{blocked.ID},
		Evidence: []entities.ReportMessage{{SenderID: blocked.ID, SenderName: "Dodi", Type: "text", Content: "evidence from Dodi"}},
	}).Error)

	// A group with Bima, an event with a like and a comment.
	group := s.group("Weekend crew", me, other)
	event := entities.Event{ID: uuid.New(), Title: "Jazz Night " + sub, Status: entities.EventStatusOngoing, StartsAt: time.Now(), EndsAt: time.Now().Add(time.Hour), ParticipantKind: entities.EntityTypeUser, Visibility: entities.EventPrivate, Quota: 10, MaxQuota: 10, PrimaryColor: "#F59E0B", SecondaryColor: "#1E1B4B", Settings: map[string]any{}}
	must(db.Create(&event).Error)
	for _, u := range []*entities.User{me, other} {
		must(db.Create(&entities.EventParticipant{ID: uuid.New(), EventID: event.ID, EntityID: u.EntityID, JoinedAt: time.Now()}).Error)
	}
	must(db.Create(&entities.EventLike{EventID: event.ID, LikerEntityID: me.EntityID, LikedEntityID: other.EntityID, CreatedAt: time.Now()}).Error)
	must(db.Create(&entities.EventComment{ID: uuid.New(), CreatedAt: time.Now(), EventID: event.ID, TargetEntityID: other.EntityID, AuthorUserID: me.ID, Body: "great taste in music"}).Error)

	// An order and a balance.
	order := s.orderFor(me)
	must(db.Create(&entities.UserConsumable{UserID: me.ID, ItemType: "boost", Amount: 3}).Error)

	exports := NewDataExportService(db, impl.NewUserRepo(db), impl.NewDeviceRepository(db), impl.NewNotificationRepository(db), v.media)
	export, err := exports.Export(ctx, me.ID)
	if err != nil {
		t.Fatal(err)
	}

	if export.Account.Email == nil || *export.Account.Email != email || export.Account.EntityID != me.EntityID {
		t.Errorf("account = %+v", export.Account)
	}
	if p := export.Account.SignInMethods.Providers; len(p) != 1 || p[0].Provider != "google" || p[0].Email != email {
		t.Errorf("sign-in providers = %+v", p)
	}
	if d := export.Account.Devices; len(d) == 0 || d[0].Model != "iPhone 15" || d[0].UserAgent != "Swipee/1.0" || d[0].LastIP != "10.0.0.1" {
		t.Errorf("devices = %+v", export.Account.Devices)
	}
	pr := export.Profile
	if pr.Bio != "likes ramen" || pr.Location.Latitude == nil || *pr.Location.Latitude != lat || pr.DateOfBirth == nil || *pr.DateOfBirth != "1995-01-01" {
		t.Errorf("profile = %+v", pr)
	}
	if r := pr.Verification.Requests; len(r) != 1 || r[0].Status != entities.VerificationStatusPending || r[0].SelfieURL == nil {
		t.Errorf("verification requests = %+v", r)
	}
	if len(export.Photos) != 1 || export.Photos[0].URL == "" || !export.Photos[0].IsMain {
		t.Errorf("photos = %+v", export.Photos)
	}

	targets := map[string]entities.SwipeDirection{}
	for _, sw := range export.Swipes {
		targets[sw.Target.Name] = sw.Direction
		if sw.From.EntityID != me.EntityID {
			t.Errorf("swipe from %+v", sw.From)
		}
	}
	if targets["Bima"] != entities.SwipeDirectionLike || targets["Citra"] != entities.SwipeDirectionLike {
		t.Errorf("swipes = %+v", export.Swipes)
	}
	matched := map[string]ExportMatch{}
	for _, m := range export.Matches {
		matched[m.With.Name] = m
	}
	if m := matched["Bima"]; len(export.Matches) != 2 || m.With.EntityID != other.EntityID || m.Via.EntityID != me.EntityID || m.Ended {
		t.Errorf("matches = %+v", export.Matches)
	}
	if m := matched["Eka"]; !m.Ended || m.EndedAt == nil {
		t.Errorf("the ended match = %+v", m)
	}
	if u := export.Unmatches; len(u) != 1 || u[0].Target.Name != "Eka" {
		t.Errorf("unmatches = %+v", u)
	}
	if b := export.Blocks; len(b) != 1 || b[0].Target.Name != "Dodi" {
		t.Errorf("blocks = %+v", b)
	}
	if r := export.Reports; len(r) != 1 || r[0].Details != "asked for money" || r[0].TargetName != "Dodi" {
		t.Errorf("reports = %+v", r)
	}

	chats := map[uuid.UUID]ExportConversation{}
	for _, c := range export.Chats {
		chats[c.ID] = c
	}
	chat := chats[conv.ID]
	if len(export.Chats) != 2 || chat.MessageCount != 2 || len(chat.With) != 1 || chat.With[0] != "Bima" || chat.EndedAt != nil {
		t.Errorf("chats = %+v", export.Chats)
	}
	if ended := chats[endedConv.ID]; ended.EndedAt == nil || len(ended.With) != 1 || ended.With[0] != "Eka" ||
		len(ended.YourMessages) != 1 || ended.YourMessages[0].Text != "see you around" {
		t.Errorf("the ended chat = %+v", ended)
	}
	if len(chat.YourMessages) != 1 || chat.YourMessages[0].Text != "hello from me" {
		t.Errorf("own messages = %+v", chat.YourMessages)
	}

	if g := export.Groups; len(g) != 1 || g[0].ID != group.ID || !g[0].YouCreated || len(g[0].OtherMembers) != 1 || g[0].OtherMembers[0] != "Bima" {
		t.Errorf("groups = %+v", g)
	}
	ev := export.Events
	if len(ev.Joined) != 1 || ev.Joined[0].Event != event.Title {
		t.Errorf("events joined = %+v", ev.Joined)
	}
	if len(ev.Likes) != 1 || ev.Likes[0].Liked.Name != "Bima" {
		t.Errorf("event likes = %+v", ev.Likes)
	}
	if len(ev.Comments) != 1 || ev.Comments[0].Text != "great taste in music" || ev.Comments[0].On.Name != "Bima" {
		t.Errorf("event comments = %+v", ev.Comments)
	}
	if o := export.Purchases.Orders; len(o) != 1 || o[0].Number != order.Number || o[0].Method != "m" {
		t.Errorf("orders = %+v", o)
	}
	if b := export.Purchases.Balances; len(b) != 1 || b[0].Item != "boost" || b[0].Amount != 3 {
		t.Errorf("balances = %+v", b)
	}

	body, err := json.Marshal(export)
	if err != nil {
		t.Fatal(err)
	}
	file := string(body)
	for what, secret := range map[string]string{
		"Bima's email":        *other.Email,
		"Bima's birthday":     "1988-03-14",
		"Bima's coordinates":  "-7.7956123",
		"Bima's bio":          "bima private bio",
		"Bima's message":      "a secret from Bima",
		"the report evidence": "evidence from Dodi",
		"the moderation note": "moderator-only note",
		"the push token":      "push-phone-" + sub,
		"the refresh token":   "refresh_token",
		"the password hash":   "password_hash",
	} {
		if strings.Contains(file, secret) {
			t.Errorf("the export contains %s", what)
		}
	}
	// Every list is there, empty when there is nothing.
	for _, list := range []string{`"announcements_seen":[]`, `"boosts":[]`, `"invites_received":[]`} {
		if !strings.Contains(file, list) {
			t.Errorf("the export lacks %s", list)
		}
	}
}
