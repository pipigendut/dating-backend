package workers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/services"
)

type fakeDevices struct {
	repository.DeviceRepository
	tokens map[uuid.UUID][]string
}

func (f fakeDevices) GetUserDevices(_ context.Context, userID uuid.UUID) ([]entities.Device, error) {
	var out []entities.Device
	for _, t := range f.tokens[userID] {
		token := t
		out = append(out, entities.Device{UserID: userID, FCMToken: &token, IsActive: true})
	}
	return out, nil
}

type sentPush struct {
	tokens      []string
	title, body string
	data        map[string]string
}

type fakePush struct {
	sent []sentPush
	err  error
}

func (f *fakePush) SendToToken(context.Context, string, string, string, map[string]string) error {
	return nil
}
func (f *fakePush) SendMulticast(_ context.Context, tokens []string, title, body string, data map[string]string) error {
	f.sent = append(f.sent, sentPush{tokens, title, body, data})
	return f.err
}

func verificationTask(t *testing.T, p services.VerificationNotificationPayload) *asynq.Task {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return asynq.NewTask(services.TaskTypeNotificationVerification, b)
}

func TestVerificationNotification(t *testing.T) {
	ctx := context.Background()
	user := uuid.New()
	devices := fakeDevices{tokens: map[uuid.UUID][]string{user: {"phone", "tablet"}}}

	t.Run("approval goes to every device of the user", func(t *testing.T) {
		push := &fakePush{}
		w := NewNotificationWorker(nil, nil, nil, devices, nil, nil, push)
		err := w.HandleVerificationNotificationTask(ctx, verificationTask(t, services.VerificationNotificationPayload{RequestID: uuid.New(), UserID: user, Status: "approved"}))
		if err != nil {
			t.Fatal(err)
		}
		if len(push.sent) != 1 || len(push.sent[0].tokens) != 2 {
			t.Fatalf("sent = %+v, want one push to both devices", push.sent)
		}
		got := push.sent[0]
		if got.data["notification_type"] != "verification_result" || got.data["status"] != "approved" || got.title == "" {
			t.Fatalf("push = %+v", got)
		}
	})

	t.Run("rejection carries the reviewer's reason", func(t *testing.T) {
		push := &fakePush{}
		w := NewNotificationWorker(nil, nil, nil, devices, nil, nil, push)
		_ = w.HandleVerificationNotificationTask(ctx, verificationTask(t, services.VerificationNotificationPayload{UserID: user, Status: "rejected", ReviewNote: "Face not visible."}))
		if len(push.sent) != 1 || push.sent[0].data["status"] != "rejected" || push.sent[0].body != "Face not visible. Open the app to try again." {
			t.Fatalf("sent = %+v", push.sent)
		}
	})

	t.Run("a user without devices gets nothing, and that is not an error", func(t *testing.T) {
		push := &fakePush{}
		w := NewNotificationWorker(nil, nil, nil, devices, nil, nil, push)
		if err := w.HandleVerificationNotificationTask(ctx, verificationTask(t, services.VerificationNotificationPayload{UserID: uuid.New(), Status: "approved"})); err != nil || len(push.sent) != 0 {
			t.Fatalf("err = %v, sent = %d", err, len(push.sent))
		}
	})

	t.Run("an FCM failure is returned so the queue retries", func(t *testing.T) {
		push := &fakePush{err: errors.New("fcm unavailable")}
		w := NewNotificationWorker(nil, nil, nil, devices, nil, nil, push)
		if err := w.HandleVerificationNotificationTask(ctx, verificationTask(t, services.VerificationNotificationPayload{UserID: user, Status: "approved"})); err == nil {
			t.Fatal("the failure was swallowed")
		}
	})

	t.Run("without push configured it does nothing", func(t *testing.T) {
		w := NewNotificationWorker(nil, nil, nil, devices, nil, nil, nil)
		if err := w.HandleVerificationNotificationTask(ctx, verificationTask(t, services.VerificationNotificationPayload{UserID: user, Status: "approved"})); err != nil {
			t.Fatal(err)
		}
	})
}

func TestReportReviewedNotification(t *testing.T) {
	ctx := context.Background()
	alice, carol, nodevice := uuid.New(), uuid.New(), uuid.New()
	devices := fakeDevices{tokens: map[uuid.UUID][]string{alice: {"a-phone"}, carol: {"c-phone", "c-tablet"}}}
	task := func(ids ...uuid.UUID) *asynq.Task {
		b, _ := json.Marshal(services.ReportReviewedPayload{UserIDs: ids})
		return asynq.NewTask(services.TaskTypeNotificationReportReviewed, b)
	}

	push := &fakePush{}
	w := NewNotificationWorker(nil, nil, nil, devices, nil, nil, push)
	if err := w.HandleReportReviewedTask(ctx, task(alice, carol, nodevice)); err != nil {
		t.Fatal(err)
	}
	if len(push.sent) != 1 || len(push.sent[0].tokens) != 3 {
		t.Fatalf("sent = %+v, want one push to all three devices", push.sent)
	}
	got := push.sent[0]
	if got.data["notification_type"] != "report_reviewed" || got.title == "" {
		t.Fatalf("push = %+v", got)
	}
	// The notice must not reveal the decision.
	for _, word := range []string{"ban", "dismiss", "action", "remov", "suspend"} {
		if strings.Contains(strings.ToLower(got.title+" "+got.body), word) {
			t.Fatalf("the notice reveals the outcome (%q): %q / %q", word, got.title, got.body)
		}
	}

	// Nobody with a device: nothing sent, no error.
	push = &fakePush{}
	w = NewNotificationWorker(nil, nil, nil, devices, nil, nil, push)
	if err := w.HandleReportReviewedTask(ctx, task(nodevice)); err != nil || len(push.sent) != 0 {
		t.Fatalf("err %v, sent %+v", err, push.sent)
	}
	// An FCM failure is returned, so the queue retries.
	push = &fakePush{err: errors.New("fcm unavailable")}
	w = NewNotificationWorker(nil, nil, nil, devices, nil, nil, push)
	if err := w.HandleReportReviewedTask(ctx, task(alice)); err == nil {
		t.Fatal("an FCM failure was swallowed")
	}
}

func TestEventInviteNotification(t *testing.T) {
	ctx := context.Background()
	user := uuid.New()
	devices := fakeDevices{tokens: map[uuid.UUID][]string{user: {"phone"}}}
	push := &fakePush{}
	w := NewNotificationWorker(nil, nil, nil, devices, nil, nil, push)
	p := services.EventInviteNotificationPayload{UserID: user, EventID: uuid.New(), InviteID: uuid.New(), EventTitle: "Jakarta speed dating"}
	b, _ := json.Marshal(p)
	if err := w.HandleEventInviteTask(ctx, asynq.NewTask(services.TaskTypeNotificationEventInvite, b)); err != nil {
		t.Fatal(err)
	}
	if len(push.sent) != 1 {
		t.Fatalf("sent = %+v", push.sent)
	}
	got := push.sent[0]
	if got.data["notification_type"] != "event_invite" || got.data["invite_id"] != p.InviteID.String() ||
		got.data["event_id"] != p.EventID.String() || !strings.Contains(got.body, "Jakarta speed dating") {
		t.Fatalf("push = %+v", got)
	}
}

func TestEventNotice(t *testing.T) {
	ctx := context.Background()
	a, b := uuid.New(), uuid.New()
	devices := fakeDevices{tokens: map[uuid.UUID][]string{a: {"a1"}, b: {"b1", "b2"}}}
	push := &fakePush{}
	w := NewNotificationWorker(nil, nil, nil, devices, nil, nil, push)
	p := services.EventNoticePayload{UserIDs: []uuid.UUID{a, b}, Title: "Gala has ended", Body: "The ranking is out.",
		Data: map[string]string{"notification_type": "event_results", "event_id": uuid.NewString()}}
	raw, _ := json.Marshal(p)
	if err := w.HandleEventNoticeTask(ctx, asynq.NewTask(services.TaskTypeNotificationEvent, raw)); err != nil {
		t.Fatal(err)
	}
	if len(push.sent) != 1 || len(push.sent[0].tokens) != 3 || push.sent[0].title != p.Title || push.sent[0].data["notification_type"] != "event_results" {
		t.Fatalf("sent = %+v", push.sent)
	}
}

type fakeLikes struct {
	stands bool
	err    error
}

func (f fakeLikes) LikeStands(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return f.stands, f.err
}

func likeTask(t *testing.T, p services.LikeNotificationPayload) *asynq.Task {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return asynq.NewTask(services.TaskTypeNotificationLike, b)
}

func TestDelayedLikeNoticeIsDroppedWhenTheLikeIsGone(t *testing.T) {
	ctx := context.Background()
	task := likeTask(t, services.LikeNotificationPayload{LikerEntityID: uuid.New(), TargetEntityID: uuid.New()})

	push := &fakePush{}
	// Taken back, passed on or matched: nothing is sent (and the user
	// repository, which would come next, is not even needed).
	w := NewNotificationWorker(nil, nil, nil, fakeDevices{}, nil, nil, push).WithLikes(fakeLikes{stands: false})
	if err := w.HandleLikeNotificationTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	if len(push.sent) != 0 {
		t.Fatalf("sent %d notices for a like that is gone", len(push.sent))
	}

	// A failed check is retried by the queue rather than guessed.
	w = NewNotificationWorker(nil, nil, nil, fakeDevices{}, nil, nil, push).WithLikes(fakeLikes{err: errors.New("db down")})
	if err := w.HandleLikeNotificationTask(ctx, task); err == nil {
		t.Fatal("a failed check was swallowed")
	}
}
