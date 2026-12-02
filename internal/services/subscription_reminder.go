package services

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/weblinks"
	"gorm.io/gorm"
)

var remindersLogger = logging.Component("payments")

// A subscription that does not renew (a web pass, a promo, an admin grant,
// a store subscription whose renewal was turned off) just ends. Its user is
// told a few days before, once per end: by a push and by email.
const (
	// SubscriptionReminderLead is how long before the end the reminder goes.
	SubscriptionReminderLead = 3 * 24 * time.Hour
	// A subscription that started less than this ago is not reminded of an
	// end it was just given (a short promo).
	subscriptionReminderMinAge = 24 * time.Hour
)

// Mailer sends a templated email (MailService).
type Mailer interface {
	Send(ctx context.Context, to, toName, template, category string, data any) error
}

// SubscriptionReminders tells users their subscription is about to end.
type SubscriptionReminders struct {
	db     *gorm.DB
	notify NotificationService // nil: no pushes (no queue)
	mail   Mailer
	loc    *time.Location
}

func NewSubscriptionReminders(db *gorm.DB, notify NotificationService, mail Mailer) *SubscriptionReminders {
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		loc = time.FixedZone("WIB", 7*60*60)
	}
	return &SubscriptionReminders{db: db, notify: notify, mail: mail, loc: loc}
}

type endingSubscription struct {
	UserID        uuid.UUID
	ExpiredAt     time.Time
	StorePlatform *entities.Platform
	PlanName      string
	Email         *string
	FullName      string
}

// Send reminds every user whose subscription that does not renew ends
// within SubscriptionReminderLead of now, and has not been reminded of that
// end. Marking and sending are one step per subscription, so instances
// running it at once remind each user once. It returns how many it reminded.
func (r *SubscriptionReminders) Send(ctx context.Context, now time.Time) (int, error) {
	var due []endingSubscription
	err := r.db.WithContext(ctx).Raw(`
		UPDATE user_subscriptions s SET reminded_for = s.expired_at
		FROM subscription_plans p, users u
		WHERE p.id = s.plan_id AND u.id = s.user_id
		  AND s.deleted_at IS NULL AND s.is_active AND NOT s.renews
		  AND s.expired_at > ? AND s.expired_at <= ?
		  AND s.started_at <= ?
		  AND (s.reminded_for IS NULL OR s.reminded_for <> s.expired_at)
		  AND u.deleted_at IS NULL AND u.status = ?
		RETURNING s.user_id, s.expired_at, s.store_platform, p.name AS plan_name, u.email, u.full_name`,
		now, now.Add(SubscriptionReminderLead), now.Add(-subscriptionReminderMinAge), entities.UserStatusActive,
	).Scan(&due).Error
	if err != nil {
		return 0, err
	}
	for _, s := range due {
		r.remind(ctx, s, now)
	}
	return len(due), nil
}

// remind sends one reminder. A failure is logged, not retried: the end is
// already marked as reminded, and a second reminder is worse than none.
func (r *SubscriptionReminders) remind(ctx context.Context, s endingSubscription, now time.Time) {
	ends := s.ExpiredAt.In(r.loc).Format("2 Jan 2006")
	left := daysLeft(now.In(r.loc), s.ExpiredAt.In(r.loc))
	store := ""
	if s.StorePlatform != nil {
		store = storeNameOf(*s.StorePlatform)
	}

	if r.notify != nil {
		body := fmt.Sprintf("It ends on %s and doesn't renew. Extend it to keep it.", ends)
		if store != "" {
			body = fmt.Sprintf("It ends on %s: renewal is off in %s. Turn it back on to keep it.", ends, store)
		}
		err := r.notify.TriggerNotice(ctx, NoticePayload{
			UserIDs: []uuid.UUID{s.UserID},
			Title:   fmt.Sprintf("Your %s ends %s", s.PlanName, left),
			Body:    body,
			Data:    map[string]string{"notification_type": "subscription_ending"},
		})
		if err != nil {
			remindersLogger.ErrorContext(ctx, "subscription reminder push failed", "user_id", s.UserID, "error", err)
		}
	}
	if r.mail != nil && s.Email != nil && *s.Email != "" {
		data := map[string]string{
			"Name": s.FullName, "Plan": s.PlanName, "Ends": ends, "Left": left, "Store": store,
			"Link": weblinks.Subscription(),
		}
		if err := r.mail.Send(ctx, *s.Email, s.FullName, "subscription_ending", "subscription", data); err != nil {
			remindersLogger.ErrorContext(ctx, "subscription reminder email failed", "user_id", s.UserID, "error", err)
		}
	}
}

// daysLeft says how soon end is, by the calendar: "in 3 days", "tomorrow",
// "today".
func daysLeft(now, end time.Time) string {
	day := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
	days := int(day(end).Sub(day(now)).Hours() / 24)
	switch {
	case days >= 2:
		return fmt.Sprintf("in %d days", days)
	case days == 1:
		return "tomorrow"
	}
	return "today"
}

func storeNameOf(p entities.Platform) string {
	if p == entities.PlatformIOS {
		return "the App Store"
	}
	return "Google Play"
}
