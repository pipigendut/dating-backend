package services

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/pipigendut/dating-backend/internal/logging"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/pipigendut/dating-backend/internal/repository"
)

const (
	TaskTypeNotificationGroup = "notification:group"
	TaskTypeNotificationMatch = "notification:match"
	TaskTypeNotificationLike  = "notification:like"
	// TaskTypeNotificationVerification tells a user an admin decided their face verification.
	TaskTypeNotificationVerification = "notification:verification"
	// TaskTypeNotificationReportReviewed tells reporters a moderator reviewed
	// their report.
	TaskTypeNotificationReportReviewed = "notification:report_reviewed"
	// TaskTypeNotificationEventInvite tells someone an organizer invited them
	// to an event.
	TaskTypeNotificationEventInvite = "notification:event_invite"
	// TaskTypeNotificationNotice is any other notice, already worded: of an
	// event (a match, a comment, the results), or a subscription about to end.
	TaskTypeNotificationNotice = "notification:notice"
	NotificationDebounceSec    = 10
)

type NotificationTaskPayload struct {
	ConversationID uuid.UUID `json:"conversation_id"`
	LastMessageID  uuid.UUID `json:"last_message_id"`
}

type MatchNotificationPayload struct {
	MatchID        uuid.UUID `json:"match_id"`
	SwiperEntityID uuid.UUID `json:"swiper_entity_id"`
	SwipedEntityID uuid.UUID `json:"swiped_entity_id"`
}

type LikeNotificationPayload struct {
	LikerEntityID  uuid.UUID `json:"liker_entity_id"`
	TargetEntityID uuid.UUID `json:"target_entity_id"`
	IsCrush        bool      `json:"is_crush"`
}

// VerificationNotificationPayload is the outcome of a reviewed verification request.
type VerificationNotificationPayload struct {
	RequestID  uuid.UUID `json:"request_id"`
	UserID     uuid.UUID `json:"user_id"`
	Status     string    `json:"status"` // approved or rejected
	ReviewNote string    `json:"review_note,omitempty"`
}

// ReportReviewedPayload names the users whose reports a moderator closed.
// The notice does not say what was decided.
type ReportReviewedPayload struct {
	UserIDs []uuid.UUID `json:"user_ids"`
}

// EventInviteNotificationPayload is a direct invite to an event.
type EventInviteNotificationPayload struct {
	UserID     uuid.UUID `json:"user_id"`
	EventID    uuid.UUID `json:"event_id"`
	InviteID   uuid.UUID `json:"invite_id"`
	EventTitle string    `json:"event_title"`
}

// NoticePayload is a worded notification for some users. Data must carry
// notification_type (event_matches, event_comment, event_results with
// event_id; subscription_ending).
type NoticePayload struct {
	UserIDs []uuid.UUID       `json:"user_ids"`
	Title   string            `json:"title"`
	Body    string            `json:"body"`
	Data    map[string]string `json:"data"`
}

type NotificationService interface {
	TriggerChatNotification(ctx context.Context, conversationID, lastMessageID uuid.UUID) error
	TriggerMatchNotification(ctx context.Context, swiperEntityID, swipedEntityID, matchID uuid.UUID) error
	// TriggerLikeNotification tells the target about a like or crush, after
	// deliverAfter (0: now). The worker skips it if the like is gone by then.
	TriggerLikeNotification(ctx context.Context, likerEntityID, targetEntityID uuid.UUID, isCrush bool, deliverAfter time.Duration) error
	TriggerVerificationNotification(ctx context.Context, payload VerificationNotificationPayload) error
	TriggerReportReviewedNotification(ctx context.Context, userIDs []uuid.UUID) error
	TriggerEventInviteNotification(ctx context.Context, p EventInviteNotificationPayload) error
	TriggerNotice(ctx context.Context, p NoticePayload) error
}

type notificationService struct {
	asynqClient *asynq.Client
	redisRepo   repository.RedisRepository
}

func NewNotificationService(asynqClient *asynq.Client, redisRepo repository.RedisRepository) NotificationService {
	return &notificationService{
		asynqClient: asynqClient,
		redisRepo:   redisRepo,
	}
}

func (s *notificationService) TriggerChatNotification(ctx context.Context, conversationID, lastMessageID uuid.UUID) error {
	// Debounce check: check if already scheduled in Redis
	debounceKey := fmt.Sprintf("notify_debounce:%s", conversationID)

	// Try to set key with TTL. If successful (NX), we are the ones to schedule the task.
	// This uses Redis as a lock/timer.
	isNew, err := s.redisRepo.SetNX(ctx, debounceKey, "1", time.Duration(NotificationDebounceSec)*time.Second)
	if err != nil {
		return err
	}

	if !isNew {
		// Already debouncing, skip enqueuing again
		return nil
	}

	// Not debouncing, schedule a job for NotificationDebounceSec in the future
	payload, _ := json.Marshal(NotificationTaskPayload{
		ConversationID: conversationID,
		LastMessageID:  lastMessageID,
	})

	task := logging.NewTask(ctx, TaskTypeNotificationGroup, payload)
	_, err = s.asynqClient.EnqueueContext(ctx, task, asynq.ProcessIn(time.Duration(NotificationDebounceSec)*time.Second))

	return err
}

func (s *notificationService) TriggerMatchNotification(ctx context.Context, swiperEntityID, swipedEntityID, matchID uuid.UUID) error {
	payload, _ := json.Marshal(MatchNotificationPayload{
		MatchID:        matchID,
		SwiperEntityID: swiperEntityID,
		SwipedEntityID: swipedEntityID,
	})

	task := logging.NewTask(ctx, TaskTypeNotificationMatch, payload)
	_, err := s.asynqClient.EnqueueContext(ctx, task)
	return err
}

func (s *notificationService) TriggerLikeNotification(ctx context.Context, likerEntityID, targetEntityID uuid.UUID, isCrush bool, deliverAfter time.Duration) error {
	// Lightweight debounce: prevent duplicate notif in 60s window for same liker→target pair
	debounceKey := fmt.Sprintf("like_notif_debounce:%s:%s", likerEntityID, targetEntityID)
	isNew, err := s.redisRepo.SetNX(ctx, debounceKey, "1", 60*time.Second)
	if err != nil || !isNew {
		return nil
	}

	payload, _ := json.Marshal(LikeNotificationPayload{
		LikerEntityID:  likerEntityID,
		TargetEntityID: targetEntityID,
		IsCrush:        isCrush,
	})

	task := logging.NewTask(ctx, TaskTypeNotificationLike, payload)
	var opts []asynq.Option
	if deliverAfter > 0 {
		opts = append(opts, asynq.ProcessIn(deliverAfter))
	}
	_, err = s.asynqClient.EnqueueContext(ctx, task, opts...)
	return err
}

func (s *notificationService) TriggerVerificationNotification(ctx context.Context, p VerificationNotificationPayload) error {
	payload, _ := json.Marshal(p)
	// Retried by the queue if FCM is briefly unavailable; the decision itself is already saved.
	task := logging.NewTask(ctx, TaskTypeNotificationVerification, payload, asynq.MaxRetry(5))
	_, err := s.asynqClient.EnqueueContext(ctx, task)
	return err
}

func (s *notificationService) TriggerReportReviewedNotification(ctx context.Context, userIDs []uuid.UUID) error {
	if len(userIDs) == 0 {
		return nil
	}
	payload, _ := json.Marshal(ReportReviewedPayload{UserIDs: userIDs})
	task := logging.NewTask(ctx, TaskTypeNotificationReportReviewed, payload, asynq.MaxRetry(5))
	_, err := s.asynqClient.EnqueueContext(ctx, task)
	return err
}

func (s *notificationService) TriggerEventInviteNotification(ctx context.Context, p EventInviteNotificationPayload) error {
	payload, _ := json.Marshal(p)
	task := logging.NewTask(ctx, TaskTypeNotificationEventInvite, payload, asynq.MaxRetry(5))
	_, err := s.asynqClient.EnqueueContext(ctx, task)
	return err
}

func (s *notificationService) TriggerNotice(ctx context.Context, p NoticePayload) error {
	if len(p.UserIDs) == 0 {
		return nil
	}
	payload, _ := json.Marshal(p)
	task := logging.NewTask(ctx, TaskTypeNotificationNotice, payload, asynq.MaxRetry(5))
	_, err := s.asynqClient.EnqueueContext(ctx, task)
	return err
}
