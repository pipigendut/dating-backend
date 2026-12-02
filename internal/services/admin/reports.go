package adminsvc

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/rbac"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
)

// ReportService is the moderation queue of user reports.
type ReportService struct {
	reports repository.ReportRepository
	users   *UserService
	auditor *Auditor
	notify  reviewNotifier // may be nil
	now     func() time.Time
}

// reviewNotifier tells reporters their report was reviewed.
type reviewNotifier interface {
	TriggerReportReviewedNotification(ctx context.Context, userIDs []uuid.UUID) error
}

func NewReportService(reports repository.ReportRepository, users *UserService, notify reviewNotifier, auditor *Auditor) *ReportService {
	return &ReportService{reports: reports, users: users, notify: notify, auditor: auditor, now: time.Now}
}

// tellReporters lets each reporter know, once, that their report was
// reviewed. A failure is logged: the decision itself is already saved.
func (s *ReportService) tellReporters(ctx context.Context, reporters []uuid.UUID) {
	if s.notify == nil || len(reporters) == 0 {
		return
	}
	seen := map[uuid.UUID]bool{}
	var unique []uuid.UUID
	for _, id := range reporters {
		if !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	if err := s.notify.TriggerReportReviewedNotification(ctx, unique); err != nil {
		logger.ErrorContext(ctx, "reporters not notified", "reporters", len(unique), "error", err)
	}
}

// ReportDetail is a report with the people behind the reported entity, so a
// moderator can pick whom to act on when a group was reported.
type ReportDetail struct {
	repository.ReportItem
	Members []entities.User
}

func (s *ReportService) List(ctx context.Context, f repository.ReportFilter) ([]repository.ReportItem, int64, error) {
	switch f.Status {
	case "", entities.ReportStatusOpen, entities.ReportStatusDismissed, entities.ReportStatusActioned:
	default:
		return nil, 0, fmt.Errorf("%w: status must be open, dismissed or actioned", ErrValidation)
	}
	return s.reports.List(ctx, f)
}

func (s *ReportService) get(ctx context.Context, id uuid.UUID) (*repository.ReportItem, error) {
	item, err := s.reports.Get(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: report", ErrNotFound)
	}
	return item, err
}

func (s *ReportService) Get(ctx context.Context, id uuid.UUID) (*ReportDetail, error) {
	item, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	ids, err := s.behind(ctx, item)
	if err != nil {
		return nil, err
	}
	detail := &ReportDetail{ReportItem: *item}
	for _, uid := range ids {
		u, err := s.users.Get(ctx, uid)
		if errors.Is(err, ErrNotFound) {
			continue // deleted meanwhile
		}
		if err != nil {
			return nil, err
		}
		detail.Members = append(detail.Members, *u)
	}
	return detail, nil
}

// behind returns the users a report is about: the reported user, or the
// group's members. For a group that is gone, the members it had when the
// report was filed; a moderator can still act on them.
func (s *ReportService) behind(ctx context.Context, item *repository.ReportItem) ([]uuid.UUID, error) {
	if item.TargetDeleted && len(item.TargetUserIDs) > 0 {
		return item.TargetUserIDs, nil
	}
	ids, err := s.reports.EntityUserIDs(ctx, item.ReportedEntityID)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return item.TargetUserIDs, nil
	}
	return ids, nil
}

// closed explains why a report could not be resolved: it does not exist, or
// someone already resolved it.
func (s *ReportService) closed(ctx context.Context, id uuid.UUID) error {
	if _, err := s.get(ctx, id); err != nil {
		return err
	}
	return fmt.Errorf("%w: the report was already resolved", ErrConflict)
}

// Dismiss closes a report without action.
func (s *ReportService) Dismiss(ctx context.Context, actor Actor, id uuid.UUID, note string) error {
	reporter, ok, err := s.reports.Resolve(ctx, id, repository.ReportResolution{
		Status:  entities.ReportStatusDismissed,
		AdminID: actor.adminID(),
		Note:    strings.TrimSpace(note),
		At:      s.now(),
	})
	if err != nil {
		return err
	}
	if !ok {
		return s.closed(ctx, id)
	}
	s.auditor.Record(ctx, actor, ActionReportDismiss, "report", id.String(), map[string]any{"note": strings.TrimSpace(note)})
	s.tellReporters(ctx, []uuid.UUID{reporter})
	return nil
}

// ActInput is the action a moderator takes on a report.
type ActInput struct {
	// UserID is whom to ban: the reported user, or a member of the reported
	// group.
	UserID    uuid.UUID
	BanReason string
	Note      string
}

// Act bans the reported user (or a member of the reported group) and closes
// every open report on that user or group, since they are all answered by it.
// It returns how many reports it closed.
func (s *ReportService) Act(ctx context.Context, actor Actor, id uuid.UUID, in ActInput) (int64, error) {
	// Banning is its own permission; handling reports must not bypass it.
	if !actor.Principal.Can(rbac.UsersManage) {
		return 0, fmt.Errorf("%w: banning users needs the %q permission", ErrForbidden, rbac.UsersManage)
	}
	if strings.TrimSpace(in.BanReason) == "" {
		return 0, fmt.Errorf("%w: a ban reason is required", ErrValidation)
	}
	item, err := s.get(ctx, id)
	if err != nil {
		return 0, err
	}
	if item.Status != entities.ReportStatusOpen {
		return 0, fmt.Errorf("%w: the report was already resolved", ErrConflict)
	}
	behind, err := s.behind(ctx, item)
	if err != nil {
		return 0, err
	}
	if !slices.Contains(behind, in.UserID) {
		return 0, fmt.Errorf("%w: user_id must be the reported user or a member of the reported group", ErrValidation)
	}

	if err := s.users.Ban(ctx, actor, in.UserID, in.BanReason); err != nil {
		return 0, err
	}
	reporters, err := s.reports.ResolveOpenOnEntity(ctx, item.ReportedEntityID, repository.ReportResolution{
		Status:       entities.ReportStatusActioned,
		AdminID:      actor.adminID(),
		Note:         strings.TrimSpace(in.Note),
		ActionUserID: &in.UserID,
		At:           s.now(),
	})
	if err != nil {
		return 0, err
	}
	closed := int64(len(reporters))
	s.auditor.Record(ctx, actor, ActionReportAction, "report", id.String(), map[string]any{
		"banned_user_id": in.UserID, "reports_closed": closed, "note": strings.TrimSpace(in.Note),
	})
	s.tellReporters(ctx, reporters)
	return closed, nil
}
