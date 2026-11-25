package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
)

const (
	// MaxReportDetails bounds the free text of a report, in characters.
	MaxReportDetails = 1000
	// reportEvidenceMessages is how many of the last chat messages a report
	// made from a chat keeps.
	reportEvidenceMessages = 30
)

// ReportService lets users report other users or groups to the moderators.
type ReportService struct {
	reports  repository.ReportRepository
	entities repository.EntityRepository
	blocks   *BlockService // may be nil
	now      func() time.Time
}

func NewReportService(reports repository.ReportRepository, entityRepo repository.EntityRepository, blocks *BlockService) *ReportService {
	return &ReportService{reports: reports, entities: entityRepo, blocks: blocks, now: time.Now}
}

// RecentEndedChats lists who the user chatted with in chats that ended
// within EndedChatRetention (an unmatch, or their account was deleted). Those
// chats are gone from the app, so this is where they can still be reported;
// a report on one of them carries the ended chat as evidence.
func (s *ReportService) RecentEndedChats(ctx context.Context, userID uuid.UUID) ([]repository.EndedChatPartner, error) {
	return s.reports.RecentEndedChats(ctx, userID, s.now().Add(-entities.EndedChatRetention))
}

// ReportInput is what a user fills in to report someone.
type ReportInput struct {
	EntityID uuid.UUID
	Reason   entities.ReportReason
	Details  string
	// ConversationID is set when reporting from a chat: its last messages are
	// kept with the report. Without it, the most recent chat with them (open,
	// or ended by an unmatch within EndedChatRetention) is used, if any.
	ConversationID *uuid.UUID
	// AlsoBlock blocks the reported entity as well.
	AlsoBlock bool
}

// Report files a report. Reporting the same entity again while the first
// report is still open succeeds without filing a second one (a block asked
// for is still applied).
func (s *ReportService) Report(ctx context.Context, userID uuid.UUID, in ReportInput) error {
	if !in.Reason.IsValid() {
		return fmt.Errorf("%w: unknown reason", ErrInvalidReport)
	}
	details := strings.TrimSpace(in.Details)
	if utf8.RuneCountInString(details) > MaxReportDetails {
		return fmt.Errorf("%w: details must be at most %d characters", ErrInvalidReport, MaxReportDetails)
	}
	if in.Reason == entities.ReportReasonOther && details == "" {
		return fmt.Errorf("%w: describe the problem when the reason is \"other\"", ErrInvalidReport)
	}

	if _, err := s.entities.GetByID(ctx, in.EntityID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrEntityNotFound
		}
		return err
	}
	own, err := s.entities.IsOwnedBy(ctx, in.EntityID, userID)
	if err != nil {
		return err
	}
	if own {
		return ErrCannotReportSelf
	}

	targetType, targetName, targetUsers, err := s.reports.TargetSnapshot(ctx, in.EntityID)
	if err != nil {
		return err
	}
	report := &entities.UserReport{
		ReporterUserID:   userID,
		ReportedEntityID: in.EntityID,
		Reason:           in.Reason,
		Details:          details,
		Status:           entities.ReportStatusOpen,
		TargetType:       targetType,
		TargetName:       targetName,
		TargetUserIDs:    targetUsers,
	}
	if in.ConversationID != nil {
		msgs, ok, err := s.reports.ChatEvidence(ctx, *in.ConversationID, userID, in.EntityID, reportEvidenceMessages)
		if err != nil {
			return err
		}
		if !ok {
			return ErrReportNotInChat
		}
		report.ConversationID = in.ConversationID
		report.Evidence = msgs
	} else {
		since := s.now().Add(-entities.EndedChatRetention)
		convID, msgs, ok, err := s.reports.LatestChatEvidence(ctx, userID, in.EntityID, since, reportEvidenceMessages)
		if err != nil {
			return err
		}
		if ok {
			report.ConversationID = &convID
			report.Evidence = msgs
		}
	}
	if _, err := s.reports.Create(ctx, report); err != nil {
		return err
	}

	if in.AlsoBlock && s.blocks != nil {
		return s.blocks.Block(ctx, userID, in.EntityID)
	}
	return nil
}
