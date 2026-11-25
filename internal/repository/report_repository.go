package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

// ReportRepository stores user reports: filed from the app, reviewed in the
// dashboard.
type ReportRepository interface {
	// Create files a report. It reports false, and stores nothing, when the
	// reporter already has an open report on the same entity.
	Create(ctx context.Context, report *entities.UserReport) (bool, error)
	// ChatEvidence returns the last messages of a conversation, oldest first,
	// as report evidence. It reports false when the reporter is not in the
	// conversation or the reported entity is not part of it.
	ChatEvidence(ctx context.Context, conversationID, reporterUserID, reportedEntityID uuid.UUID, limit int) ([]entities.ReportMessage, bool, error)
	// LatestChatEvidence finds the most recent chat between the reporter and
	// the reported entity, open or ended by an unmatch since endedSince, and
	// returns its last messages like ChatEvidence. It reports false when there
	// is none.
	LatestChatEvidence(ctx context.Context, reporterUserID, reportedEntityID uuid.UUID, endedSince time.Time, limit int) (uuid.UUID, []entities.ReportMessage, bool, error)

	// RecentEndedChats returns who the user chatted with in chats that ended
	// (an unmatch or a deleted account) since the given time, one entry per
	// person or group, most recent first, so they can still be reported.
	RecentEndedChats(ctx context.Context, userID uuid.UUID, since time.Time) ([]EndedChatPartner, error)

	// List returns reports for the dashboard, newest first.
	List(ctx context.Context, filter ReportFilter) ([]ReportItem, int64, error)
	// Get returns one report, or gorm.ErrRecordNotFound.
	Get(ctx context.Context, id uuid.UUID) (*ReportItem, error)
	// EntityUserIDs returns the users behind an entity: the user itself, or
	// the members of a group.
	EntityUserIDs(ctx context.Context, entityID uuid.UUID) ([]uuid.UUID, error)
	// TargetSnapshot describes an entity as a report keeps it: its type, name
	// and the users behind it.
	TargetSnapshot(ctx context.Context, entityID uuid.UUID) (entityType, name string, userIDs []uuid.UUID, err error)
	// Resolve closes one open report and returns its reporter. It reports
	// false when the report is not open (any more).
	Resolve(ctx context.Context, id uuid.UUID, res ReportResolution) (uuid.UUID, bool, error)
	// ResolveOpenOnEntity closes every open report on an entity and returns
	// the reporters of the reports it closed (one per report).
	ResolveOpenOnEntity(ctx context.Context, entityID uuid.UUID, res ReportResolution) ([]uuid.UUID, error)
}

// EndedChatPartner is the other side of a chat that ended.
type EndedChatPartner struct {
	EntityID   uuid.UUID
	EntityType string // user or group
	Name       string
	// AccountDeleted: the other side is a user who deleted their account.
	AccountDeleted bool
	EndedAt        time.Time
	// Reported: the user already reported them since the chat ended.
	Reported bool
	// Photo is the user's main photo, when there still is one.
	Photo *entities.Media `gorm:"-"`
	// UserID is set for a user, to find the photo.
	UserID *uuid.UUID
}

// ReportFilter narrows the report list. Zero values mean no filter.
type ReportFilter struct {
	Status entities.ReportStatus
	// UserID keeps reports about this user: on them, or on a group they are in.
	UserID *uuid.UUID
	Page   Page
}

// ReportResolution is how a moderator closed a report.
type ReportResolution struct {
	Status       entities.ReportStatus // dismissed or actioned
	AdminID      *uuid.UUID
	Note         string
	ActionUserID *uuid.UUID
	At           time.Time
}

// ReportItem is a report with the names the dashboard shows.
type ReportItem struct {
	entities.UserReport

	ReporterName string
	// The reported entity.
	TargetType   string     // user or group
	TargetUserID *uuid.UUID // set for a user
	TargetName   string     // the user's name or the group's name
	// OpenOnTarget counts open reports on the same entity, from anyone.
	OpenOnTarget int64
	// TargetDeleted: the reported user or group no longer exists (a disbanded
	// group, or a deleted account); names come from the report's copy.
	TargetDeleted bool
	// ReporterTotal counts every report the reporter filed, so a moderator can
	// spot someone reporting everyone.
	ReporterTotal  int64
	ResolvedByName string
	ActionUserName string
	// EventTitle is set when the report came from inside an event.
	EventTitle string
}
