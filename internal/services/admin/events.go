package adminsvc

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
)

// EventService lets admins create events, pick their organizers and, when
// needed, move them along (organizers normally start and end them).
type EventService struct {
	events  repository.EventRepository
	users   *UserService
	media   mediaStore
	results resultsNotifier // may be nil
	auditor *Auditor
	now     func() time.Time
}

// resultsNotifier tells participants the ranking of an ended event is out.
type resultsNotifier interface {
	NotifyResults(ctx context.Context, eventID uuid.UUID)
}

func NewEventService(events repository.EventRepository, users *UserService, media mediaStore, results resultsNotifier, auditor *Auditor) *EventService {
	return &EventService{events: events, users: users, media: media, results: results, auditor: auditor, now: time.Now}
}

// SaveEventInput is the editable part of an event.
type SaveEventInput struct {
	Title          string
	Description    string
	Location       string
	City           string // for the app's City filter ("Jakarta")
	StartsAt       time.Time
	EndsAt         time.Time
	Quota          int
	MaxQuota       int
	PrimaryColor   string
	SecondaryColor string
	// Visibility: public (listed for everyone, who can request to join) or
	// private (invitations and the share link only).
	Visibility   entities.EventVisibility
	CoverMediaID *uuid.UUID
}

// EventDetail is an event with its participant count.
type EventDetail struct {
	*entities.Event
	ParticipantCount int64
}

var hexColor = regexp.MustCompile(`^#[0-9A-F]{6}$`)

func normalizeColor(field, v string) (string, error) {
	v = strings.ToUpper(strings.TrimSpace(v))
	if !strings.HasPrefix(v, "#") {
		v = "#" + v
	}
	if !hexColor.MatchString(v) {
		return "", fmt.Errorf("%w: %s must be a color like #E11D48", ErrValidation, field)
	}
	return v, nil
}

func (in *SaveEventInput) validate() error {
	in.Title = strings.TrimSpace(in.Title)
	in.Description = strings.TrimSpace(in.Description)
	in.Location = strings.TrimSpace(in.Location)
	in.City = strings.Join(strings.Fields(in.City), " ")
	switch {
	case in.Title == "" || utf8.RuneCountInString(in.Title) > 120:
		return fmt.Errorf("%w: title is required (at most 120 characters)", ErrValidation)
	case utf8.RuneCountInString(in.Description) > 4000:
		return fmt.Errorf("%w: description must be at most 4000 characters", ErrValidation)
	case utf8.RuneCountInString(in.Location) > 300:
		return fmt.Errorf("%w: location must be at most 300 characters", ErrValidation)
	case utf8.RuneCountInString(in.City) > 60:
		return fmt.Errorf("%w: city must be at most 60 characters", ErrValidation)
	case in.StartsAt.IsZero() || in.EndsAt.IsZero() || !in.EndsAt.After(in.StartsAt):
		return fmt.Errorf("%w: the event must end after it starts", ErrValidation)
	case in.Quota < 1 || in.Quota > 100000:
		return fmt.Errorf("%w: quota must be between 1 and 100000", ErrValidation)
	case in.MaxQuota < in.Quota || in.MaxQuota > 100000:
		return fmt.Errorf("%w: the maximum quota must be at least the quota (and at most 100000)", ErrValidation)
	case in.Visibility != entities.EventPublic && in.Visibility != entities.EventPrivate:
		return fmt.Errorf("%w: visibility must be public or private", ErrValidation)
	}
	var err error
	if in.PrimaryColor, err = normalizeColor("primary_color", in.PrimaryColor); err != nil {
		return err
	}
	if in.SecondaryColor, err = normalizeColor("secondary_color", in.SecondaryColor); err != nil {
		return err
	}
	return nil
}

func (s *EventService) List(ctx context.Context, f repository.EventFilter) ([]entities.Event, int64, error) {
	switch f.Status {
	case "", entities.EventStatusDraft, entities.EventStatusPublished, entities.EventStatusOngoing,
		entities.EventStatusEnded, entities.EventStatusCancelled:
	default:
		return nil, 0, fmt.Errorf("%w: unknown status", ErrValidation)
	}
	return s.events.List(ctx, f)
}

func (s *EventService) Get(ctx context.Context, id uuid.UUID) (*EventDetail, error) {
	event, err := s.events.Get(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: event", ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	count, err := s.events.CountParticipants(ctx, id)
	if err != nil {
		return nil, err
	}
	return &EventDetail{Event: event, ParticipantCount: count}, nil
}

// Create makes a draft event. It shows in the app once published.
func (s *EventService) Create(ctx context.Context, actor Actor, in SaveEventInput) (*EventDetail, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	event := &entities.Event{
		ID: uuid.New(), Status: entities.EventStatusDraft, ParticipantKind: entities.EntityTypeUser,
		Settings: map[string]any{}, CreatedByAdminID: actor.adminID(),
	}
	if err := s.apply(ctx, event, in); err != nil {
		return nil, err
	}
	if err := s.events.Create(ctx, event); err != nil {
		return nil, err
	}
	s.auditor.Record(ctx, actor, ActionEventCreate, "event", event.ID.String(), map[string]any{"title": event.Title})
	return s.Get(ctx, event.ID)
}

// Update edits an event. A cancelled event cannot change; the quota cannot
// go below the number of participants.
func (s *EventService) Update(ctx context.Context, actor Actor, id uuid.UUID, in SaveEventInput) (*EventDetail, error) {
	current, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if current.Status == entities.EventStatusCancelled {
		return nil, fmt.Errorf("%w: a cancelled event cannot be edited", ErrConflict)
	}
	if err := in.validate(); err != nil {
		return nil, err
	}
	if int64(in.Quota) < current.ParticipantCount {
		return nil, fmt.Errorf("%w: the quota cannot be below the %d participants", ErrValidation, current.ParticipantCount)
	}
	previousCover := current.Cover
	event := current.Event
	if err := s.apply(ctx, event, in); err != nil {
		return nil, err
	}
	if err := s.events.Save(ctx, event); err != nil {
		return nil, err
	}
	// A cover replaced by another one is not used anywhere any more.
	if previousCover != nil && (event.CoverMediaID == nil || *event.CoverMediaID != previousCover.ID) {
		_ = s.media.Delete(ctx, previousCover)
	}
	s.auditor.Record(ctx, actor, ActionEventUpdate, "event", id.String(), map[string]any{"title": event.Title})
	return s.Get(ctx, id)
}

func (s *EventService) apply(ctx context.Context, event *entities.Event, in SaveEventInput) error {
	if in.CoverMediaID != nil && (event.CoverMediaID == nil || *event.CoverMediaID != *in.CoverMediaID) {
		m, err := s.media.AttachForAdmin(ctx, *in.CoverMediaID, entities.MediaPurposeEventCover)
		if err != nil {
			return err
		}
		event.CoverMediaID = &m.ID
	} else if in.CoverMediaID == nil {
		event.CoverMediaID = nil
	}
	event.Title, event.Description, event.Location, event.City = in.Title, in.Description, in.Location, in.City
	event.StartsAt, event.EndsAt = in.StartsAt, in.EndsAt
	event.Quota, event.MaxQuota = in.Quota, in.MaxQuota
	event.PrimaryColor, event.SecondaryColor = in.PrimaryColor, in.SecondaryColor
	event.Visibility = in.Visibility
	event.UpdatedAt = s.now()
	return nil
}

// Publish shows a draft in the app, so its organizers can invite people. It
// needs at least one organizer.
func (s *EventService) Publish(ctx context.Context, actor Actor, id uuid.UUID) (*EventDetail, error) {
	event, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(event.Organizers) == 0 {
		return nil, fmt.Errorf("%w: assign at least one organizer first", ErrValidation)
	}
	return s.move(ctx, actor, id, []entities.EventStatus{entities.EventStatusDraft}, entities.EventStatusPublished)
}

// Start, End and Cancel let an admin step in; organizers normally start and
// end their events from the app.
func (s *EventService) Start(ctx context.Context, actor Actor, id uuid.UUID) (*EventDetail, error) {
	return s.move(ctx, actor, id, []entities.EventStatus{entities.EventStatusPublished}, entities.EventStatusOngoing)
}

func (s *EventService) End(ctx context.Context, actor Actor, id uuid.UUID) (*EventDetail, error) {
	d, err := s.move(ctx, actor, id, []entities.EventStatus{entities.EventStatusOngoing}, entities.EventStatusEnded)
	if err == nil && s.results != nil {
		s.results.NotifyResults(ctx, id)
	}
	return d, err
}

func (s *EventService) Cancel(ctx context.Context, actor Actor, id uuid.UUID) (*EventDetail, error) {
	return s.move(ctx, actor, id, []entities.EventStatus{
		entities.EventStatusDraft, entities.EventStatusPublished, entities.EventStatusOngoing,
	}, entities.EventStatusCancelled)
}

func (s *EventService) move(ctx context.Context, actor Actor, id uuid.UUID, from []entities.EventStatus, to entities.EventStatus) (*EventDetail, error) {
	if _, err := s.Get(ctx, id); err != nil {
		return nil, err
	}
	ok, err := s.events.SetStatus(ctx, id, from, to, s.now())
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%w: the event cannot become %s from its current status", ErrConflict, to)
	}
	s.auditor.Record(ctx, actor, ActionEventStatus, "event", id.String(), map[string]any{"status": to})
	return s.Get(ctx, id)
}

// AddOrganizer makes a user an organizer. Organizers do not take part, so a
// participant cannot become one.
func (s *EventService) AddOrganizer(ctx context.Context, actor Actor, eventID, userID uuid.UUID) (*EventDetail, error) {
	event, err := s.Get(ctx, eventID)
	if err != nil {
		return nil, err
	}
	if event.Status == entities.EventStatusCancelled {
		return nil, fmt.Errorf("%w: the event is cancelled", ErrConflict)
	}
	user, err := s.users.Get(ctx, userID)
	if err != nil {
		return nil, err
	}
	if user.Status != entities.UserStatusActive {
		return nil, fmt.Errorf("%w: only an active user can organize", ErrValidation)
	}
	in, err := s.events.IsParticipant(ctx, eventID, user.EntityID)
	if err != nil {
		return nil, err
	}
	if in {
		return nil, fmt.Errorf("%w: %s takes part in this event; remove them first", ErrValidation, user.FullName)
	}
	if err := s.events.AddOrganizer(ctx, eventID, userID, actor.adminID()); err != nil {
		return nil, err
	}
	s.auditor.Record(ctx, actor, ActionEventOrganizerAdd, "event", eventID.String(), map[string]any{"user_id": userID})
	return s.Get(ctx, eventID)
}

func (s *EventService) RemoveOrganizer(ctx context.Context, actor Actor, eventID, userID uuid.UUID) (*EventDetail, error) {
	if _, err := s.Get(ctx, eventID); err != nil {
		return nil, err
	}
	ok, err := s.events.RemoveOrganizer(ctx, eventID, userID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%w: organizer", ErrNotFound)
	}
	s.auditor.Record(ctx, actor, ActionEventOrganizerRemove, "event", eventID.String(), map[string]any{"user_id": userID})
	return s.Get(ctx, eventID)
}

func (s *EventService) Participants(ctx context.Context, eventID uuid.UUID, page repository.Page) ([]repository.EventParticipantRow, int64, error) {
	if _, err := s.Get(ctx, eventID); err != nil {
		return nil, 0, err
	}
	return s.events.ListParticipants(ctx, repository.ParticipantFilter{EventID: eventID, Page: page})
}

func (s *EventService) RemoveParticipant(ctx context.Context, actor Actor, eventID, entityID uuid.UUID) error {
	if _, err := s.Get(ctx, eventID); err != nil {
		return err
	}
	ok, err := s.events.RemoveParticipant(ctx, eventID, entityID, nil, actor.adminID(), s.now())
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: participant", ErrNotFound)
	}
	s.auditor.Record(ctx, actor, ActionEventParticipantRemove, "event", eventID.String(), map[string]any{"entity_id": entityID})
	return nil
}

func (s *EventService) Invites(ctx context.Context, eventID uuid.UUID, page repository.Page) ([]entities.EventInvite, int64, error) {
	if _, err := s.Get(ctx, eventID); err != nil {
		return nil, 0, err
	}
	return s.events.ListInvites(ctx, eventID, page)
}

// Results is the frozen ranking of an ended event.
func (s *EventService) Results(ctx context.Context, eventID uuid.UUID, page repository.Page) ([]repository.EventResultRow, int64, error) {
	if _, err := s.Get(ctx, eventID); err != nil {
		return nil, 0, err
	}
	return s.events.Results(ctx, eventID, page)
}

// Comments lists every comment of the event, deleted ones included, for
// moderation.
func (s *EventService) Comments(ctx context.Context, eventID uuid.UUID, page repository.Page) ([]repository.EventCommentRow, int64, error) {
	if _, err := s.Get(ctx, eventID); err != nil {
		return nil, 0, err
	}
	return s.events.ListEventComments(ctx, eventID, page)
}

// DeleteComment removes a comment of the event (and hides its replies).
func (s *EventService) DeleteComment(ctx context.Context, actor Actor, eventID, commentID uuid.UUID) error {
	c, err := s.events.GetComment(ctx, commentID)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && c.EventID != eventID) {
		return fmt.Errorf("%w: comment", ErrNotFound)
	}
	if err != nil {
		return err
	}
	ok, err := s.events.DeleteComment(ctx, commentID, nil, actor.adminID(), s.now())
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: the comment was already deleted", ErrConflict)
	}
	s.auditor.Record(ctx, actor, ActionEventCommentDelete, "event", eventID.String(), map[string]any{"comment_id": commentID, "body": c.Body})
	return nil
}
