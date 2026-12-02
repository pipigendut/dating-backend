package workers

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/providers/push"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/services"
)

var logger = logging.Component("notifications")

type NotificationWorker struct {
	chatRepo   repository.ChatRepository
	userRepo   repository.UserRepository
	redisRepo  repository.RedisRepository
	deviceRepo repository.DeviceRepository
	groupRepo  repository.GroupRepository
	notifRepo  repository.NotificationRepository
	push       push.Sender
	likes      likeStander // nil: not checked
}

// likeStander tells whether a like still stands, for notices sent later.
type likeStander interface {
	LikeStands(ctx context.Context, likerEntityID, targetEntityID uuid.UUID) (bool, error)
}

// WithLikes lets the worker drop a delayed like notice when the like was
// taken back or became a match in the meantime.
func (w *NotificationWorker) WithLikes(likes likeStander) *NotificationWorker {
	w.likes = likes
	return w
}

func NewNotificationWorker(chatRepo repository.ChatRepository, userRepo repository.UserRepository, redisRepo repository.RedisRepository, deviceRepo repository.DeviceRepository, groupRepo repository.GroupRepository, notifRepo repository.NotificationRepository, pushSender push.Sender) *NotificationWorker {
	return &NotificationWorker{
		chatRepo:   chatRepo,
		userRepo:   userRepo,
		redisRepo:  redisRepo,
		deviceRepo: deviceRepo,
		groupRepo:  groupRepo,
		notifRepo:  notifRepo,
		push:       pushSender,
	}
}

func (w *NotificationWorker) HandleNotificationGroupTask(ctx context.Context, t *asynq.Task) error {
	var p services.NotificationTaskPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("json.Unmarshal failed: %v: %w", err, asynq.SkipRetry)
	}

	logger.DebugContext(ctx, "processing message notification", "conversation_id", p.ConversationID)

	// 1. Fetch conversation and participants
	conv, err := w.chatRepo.GetConversationByID(ctx, p.ConversationID)
	if err != nil {
		return err
	}

	// 2. Fetch the last message to show in preview
	messages, err := w.chatRepo.GetConversationMessages(ctx, p.ConversationID, 1, nil)
	if err != nil || len(messages) == 0 {
		return nil
	}
	lastMsg := messages[0]

	// 3. For each participant (except sender), check if they should get a push
	for _, part := range conv.Participants {
		if part.UserID == lastMsg.SenderID {
			continue
		}

		// check if user is currently online/active in this chat (optional skip if online)
		// For dating apps, we usually send push if they've been inactive for > 10s

		// 4. Fetch all active devices for this user
		devices, err := w.deviceRepo.PushDevices(ctx, part.UserID)
		if err != nil {
			logger.ErrorContext(ctx, "devices not loaded", "user_id", part.UserID, "error", err)
			continue
		}

		var tokens []string
		for _, d := range devices {
			if d.FCMToken != nil && *d.FCMToken != "" {
				tokens = append(tokens, *d.FCMToken)
			}
		}

		if len(tokens) == 0 {
			continue
		}

		// 5. Send FCM
		// Always fetch sender to get their name for the notification data
		sender, _ := w.userRepo.GetByID(lastMsg.SenderID)

		title := "New Message"
		if conv.Type == entities.ConversationTypeGroup && conv.EntityID != nil {
			g, _ := w.groupRepo.GetGroupByEntityID(ctx, *conv.EntityID)
			if g != nil {
				title = fmt.Sprintf("%s (Group)", g.Name)
			} else {
				title = "Group Message"
			}
		} else {
			if sender != nil {
				title = sender.FullName
			}
		}

		data := map[string]string{
			"notification_type": "new_message",
			"conversation_id":   p.ConversationID.String(),
			"sender_id":         lastMsg.SenderID.String(),
			"type":              string(conv.Type),
		}
		// An event chat opens inside its event in the app.
		if conv.Type == entities.ConversationTypeEvent && conv.EventID != nil {
			data["notification_type"] = "event_message"
			data["event_id"] = conv.EventID.String()
		}

		if sender != nil {
			data["sender_name"] = sender.FullName
		}

		body := lastMsg.Content
		if body == "" {
			// Attachments may have no caption.
			if lastMsg.Type == entities.MessageTypeImage {
				body = "📷 Photo"
			}
		}
		if conv.Type == entities.ConversationTypeGroup && sender != nil {
			body = fmt.Sprintf("%s: %s", sender.FullName, body)
		}

		if w.push != nil && w.canSendNotification(ctx, part.UserID, "new_message") {
			_ = w.push.SendMulticast(ctx, tokens, title, body, data)
		}
	}

	return nil
}

func (w *NotificationWorker) canSendNotification(ctx context.Context, recipientID uuid.UUID, notifType string) bool {
	// 1. Check Global Setting
	globalSetting, err := w.notifRepo.GetGlobalSettingByType(ctx, notifType)
	if err != nil || globalSetting == nil || !globalSetting.IsEnable {
		return false
	}

	// 2. Check user's preference
	userSetting, err := w.notifRepo.GetUserSettingByType(ctx, recipientID, notifType)
	if err != nil {
		// If no record found, user asked to treat as 'false' (disabled) by default
		// in the GetUserSettings list, but for sending, we should respect that.
		// So if no record, is_user_enable is false.
		return false
	}

	return userSetting.IsEnable
}

// HandleMatchNotificationTask sends a "It's a Match!" notification to both matched users.
func (w *NotificationWorker) HandleMatchNotificationTask(ctx context.Context, t *asynq.Task) error {
	var p services.MatchNotificationPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("json.Unmarshal failed: %v: %w", err, asynq.SkipRetry)
	}

	logger.DebugContext(ctx, "processing match notification", "match_id", p.MatchID)

	if w.push == nil {
		return nil
	}

	allUserIDs := w.resolveUserIDsFromEntity(ctx, p.SwiperEntityID)
	allUserIDs = append(allUserIDs, w.resolveUserIDsFromEntity(ctx, p.SwipedEntityID)...)

	seen := make(map[uuid.UUID]bool)
	for _, userID := range allUserIDs {
		if seen[userID] {
			continue
		}
		seen[userID] = true

		tokens := w.getTokensForUser(ctx, userID)
		if len(tokens) == 0 {
			continue
		}

		data := map[string]string{
			"notification_type": "new_match",
			"match_id":          p.MatchID.String(),
		}

		logger.DebugContext(ctx, "sending match push", "user_id", userID)
		if w.canSendNotification(ctx, userID, "new_match") {
			_ = w.push.SendMulticast(ctx, tokens, "💘 It's a Match!", "You have a new match! Start the conversation.", data)
		}
	}

	return nil
}

// HandleLikeNotificationTask sends a like or crush notification to the target user.
func (w *NotificationWorker) HandleLikeNotificationTask(ctx context.Context, t *asynq.Task) error {
	var p services.LikeNotificationPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("json.Unmarshal failed: %v: %w", err, asynq.SkipRetry)
	}

	logger.DebugContext(ctx, "processing like notification",
		"liker", p.LikerEntityID, "target", p.TargetEntityID, "is_crush", p.IsCrush)

	if w.push == nil {
		return nil
	}

	// A like is told later (once it shows in their list): by then it may
	// have been taken back, passed on or become a match.
	if w.likes != nil {
		stands, err := w.likes.LikeStands(ctx, p.LikerEntityID, p.TargetEntityID)
		if err != nil {
			return err
		}
		if !stands {
			logger.DebugContext(ctx, "like notification skipped, the like no longer stands", "liker", p.LikerEntityID, "target", p.TargetEntityID)
			return nil
		}
	}

	targetUserIDs := w.resolveUserIDsFromEntity(ctx, p.TargetEntityID)
	if len(targetUserIDs) == 0 {
		return nil
	}

	title := "❤️ Someone liked you!"
	body := "Someone liked your profile. Go check them out!"
	notifType := "new_like"
	if p.IsCrush {
		title = "💘 You got a Crush!"
		body = "Someone sent you a Crush! They really like you."
		notifType = "new_crush"
	}

	for _, userID := range targetUserIDs {
		tokens := w.getTokensForUser(ctx, userID)
		if len(tokens) == 0 {
			continue
		}

		data := map[string]string{
			"notification_type": notifType,
		}

		logger.DebugContext(ctx, "sending like push", "notification_type", notifType, "user_id", userID)
		if w.canSendNotification(ctx, userID, notifType) {
			_ = w.push.SendMulticast(ctx, tokens, title, body, data)
		}
	}

	return nil
}

// resolveUserIDsFromEntity returns the user IDs behind an entity ID.
// For user entities: returns the single user's ID.
// For group entities: returns all member user IDs.
func (w *NotificationWorker) resolveUserIDsFromEntity(ctx context.Context, entityID uuid.UUID) []uuid.UUID {
	// Try as user first
	user, err := w.userRepo.GetByEntityID(entityID)
	if err == nil && user != nil {
		return []uuid.UUID{user.ID}
	}

	// Try as group
	g, err := w.groupRepo.GetGroupByEntityID(ctx, entityID)
	if err != nil || g == nil {
		return nil
	}

	var userIDs []uuid.UUID
	for _, m := range g.Members {
		userIDs = append(userIDs, m.UserID)
	}
	return userIDs
}

// getTokensForUser fetches active FCM tokens for a given user.
func (w *NotificationWorker) getTokensForUser(ctx context.Context, userID uuid.UUID) []string {
	devices, err := w.deviceRepo.PushDevices(ctx, userID)
	if err != nil {
		return nil
	}
	var tokens []string
	for _, d := range devices {
		if d.FCMToken != nil && *d.FCMToken != "" {
			tokens = append(tokens, *d.FCMToken)
		}
	}
	return tokens
}

// HandleVerificationNotificationTask tells a user that an admin approved or
// rejected their face verification. It is about their account, so unlike
// likes or messages it is not subject to the user's notification preferences.
func (w *NotificationWorker) HandleVerificationNotificationTask(ctx context.Context, t *asynq.Task) error {
	var p services.VerificationNotificationPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("json.Unmarshal failed: %v: %w", err, asynq.SkipRetry)
	}
	if w.push == nil {
		return nil
	}

	tokens := w.getTokensForUser(ctx, p.UserID)
	if len(tokens) == 0 {
		return nil
	}

	title, body := verificationMessage(p)
	data := map[string]string{
		"notification_type": "verification_result",
		"request_id":        p.RequestID.String(),
		"status":            p.Status,
	}

	logger.DebugContext(ctx, "sending verification push", "status", p.Status, "user_id", p.UserID)
	// Returning the error lets the queue retry a temporary FCM failure.
	return w.push.SendMulticast(ctx, tokens, title, body, data)
}

func verificationMessage(p services.VerificationNotificationPayload) (title, body string) {
	if p.Status == string(entities.VerificationStatusApproved) {
		return "You're verified ✅", "Your selfie was approved. The verified badge now shows on your profile."
	}
	body = "Your verification was not approved. Open the app to try again."
	if p.ReviewNote != "" {
		body = p.ReviewNote + " Open the app to try again."
	}
	return "Verification not approved", body
}

// HandleReportReviewedTask tells reporters a moderator reviewed their report.
// It never says what was decided: a reporter learns neither that someone was
// banned nor that their report was dismissed.
func (w *NotificationWorker) HandleReportReviewedTask(ctx context.Context, t *asynq.Task) error {
	var p services.ReportReviewedPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("json.Unmarshal failed: %v: %w", err, asynq.SkipRetry)
	}
	if w.push == nil {
		return nil
	}
	var tokens []string
	for _, userID := range p.UserIDs {
		tokens = append(tokens, w.getTokensForUser(ctx, userID)...)
	}
	if len(tokens) == 0 {
		return nil
	}
	title, body := reportReviewedMessage()
	data := map[string]string{"notification_type": "report_reviewed"}
	logger.DebugContext(ctx, "sending report reviewed push", "users", len(p.UserIDs))
	return w.push.SendMulticast(ctx, tokens, title, body, data)
}

func reportReviewedMessage() (title, body string) {
	return "We reviewed your report", "Thanks for helping keep Swipee safe. Our team looked into what you reported."
}

// HandleEventInviteTask tells someone an organizer invited them to an event.
func (w *NotificationWorker) HandleEventInviteTask(ctx context.Context, t *asynq.Task) error {
	var p services.EventInviteNotificationPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("json.Unmarshal failed: %v: %w", err, asynq.SkipRetry)
	}
	if w.push == nil {
		return nil
	}
	tokens := w.getTokensForUser(ctx, p.UserID)
	if len(tokens) == 0 {
		return nil
	}
	data := map[string]string{
		"notification_type": "event_invite",
		"event_id":          p.EventID.String(),
		"invite_id":         p.InviteID.String(),
	}
	logger.DebugContext(ctx, "sending event invite push", "user_id", p.UserID)
	return w.push.SendMulticast(ctx, tokens, "You're invited to an event 🎉", fmt.Sprintf("You were invited to %s. Open Swipee to join.", p.EventTitle), data)
}

// HandleNoticeTask sends a worded notification (of an event, or a
// subscription about to end) to its users.
func (w *NotificationWorker) HandleNoticeTask(ctx context.Context, t *asynq.Task) error {
	var p services.NoticePayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("json.Unmarshal failed: %v: %w", err, asynq.SkipRetry)
	}
	if w.push == nil {
		return nil
	}
	var tokens []string
	for _, userID := range p.UserIDs {
		tokens = append(tokens, w.getTokensForUser(ctx, userID)...)
	}
	if len(tokens) == 0 {
		return nil
	}
	logger.DebugContext(ctx, "sending notice push", "notification_type", p.Data["notification_type"], "users", len(p.UserIDs))
	return w.push.SendMulticast(ctx, tokens, p.Title, p.Body, p.Data)
}
