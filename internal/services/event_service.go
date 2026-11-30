package services

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/username"
	"github.com/pipigendut/dating-backend/internal/weblinks"
	"gorm.io/gorm"
)

// EventRole is what a user is to an event.
type EventRole string

const (
	EventRoleOrganizer   EventRole = "organizer"
	EventRoleParticipant EventRole = "participant"
	EventRoleInvited     EventRole = "invited" // has a pending direct invite
)

// eventNotifier sends event notifications.
type eventNotifier interface {
	TriggerEventInviteNotification(ctx context.Context, p EventInviteNotificationPayload) error
	TriggerEventNotice(ctx context.Context, p EventNoticePayload) error
}

// EventService is the app side of events: what a user sees and, for
// organizers, running the event (invites, quota, participants, status).
type EventService struct {
	events  repository.EventRepository
	users   repository.UserRepository
	blocks  repository.BlockRepository
	reports *ReportService // may be nil
	notify  eventNotifier  // may be nil
	now     func() time.Time
}

func NewEventService(events repository.EventRepository, users repository.UserRepository, blocks repository.BlockRepository, reports *ReportService, notify eventNotifier) *EventService {
	return &EventService{events: events, users: users, blocks: blocks, reports: reports, notify: notify, now: time.Now}
}

// EventView is an event as one user sees it.
type EventView struct {
	Event            *entities.Event
	Role             EventRole
	ParticipantCount int64
	// InviteID is the user's pending direct invite, when Role is invited.
	InviteID *uuid.UUID
}

// memberEntity is the entity a user takes part with: their own (solo) one.
// Groups taking part will add theirs here.
func (s *EventService) memberEntity(userID uuid.UUID) (uuid.UUID, error) {
	user, err := s.users.GetByID(userID)
	if err != nil {
		return uuid.Nil, err
	}
	return user.EntityID, nil
}

func (s *EventService) load(ctx context.Context, eventID uuid.UUID) (*entities.Event, error) {
	event, err := s.events.Get(ctx, eventID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrEventNotFound
	}
	if err != nil {
		return nil, err
	}
	if !event.IsVisibleInApp() {
		return nil, ErrEventNotFound
	}
	return event, nil
}

// role works out what userID is to the event. Someone with no role does not
// see it at all (ErrEventNotFound).
func (s *EventService) role(ctx context.Context, event *entities.Event, userID uuid.UUID) (EventRole, *uuid.UUID, error) {
	for _, o := range event.Organizers {
		if o.UserID == userID {
			return EventRoleOrganizer, nil, nil
		}
	}
	entityID, err := s.memberEntity(userID)
	if err != nil {
		return "", nil, err
	}
	in, err := s.events.IsParticipant(ctx, event.ID, entityID)
	if err != nil {
		return "", nil, err
	}
	if in {
		return EventRoleParticipant, nil, nil
	}
	mine, err := s.events.MyEvents(ctx, userID, nil, s.now())
	if err != nil {
		return "", nil, err
	}
	for _, inv := range mine.Invitations {
		if inv.EventID == event.ID {
			id := inv.ID
			return EventRoleInvited, &id, nil
		}
	}
	return "", nil, ErrEventNotFound
}

// MyEvents lists a user's invitations, events and organized events.
func (s *EventService) MyEvents(ctx context.Context, userID uuid.UUID) (repository.MyEvents, error) {
	entityID, err := s.memberEntity(userID)
	if err != nil {
		return repository.MyEvents{}, err
	}
	return s.events.MyEvents(ctx, userID, []uuid.UUID{entityID}, s.now())
}

// Get returns an event for someone who organizes it, takes part in it, or is
// invited to it.
func (s *EventService) Get(ctx context.Context, userID, eventID uuid.UUID) (*EventView, error) {
	event, err := s.load(ctx, eventID)
	if err != nil {
		return nil, err
	}
	role, inviteID, err := s.role(ctx, event, userID)
	if err != nil {
		return nil, err
	}
	count, err := s.events.CountParticipants(ctx, eventID)
	if err != nil {
		return nil, err
	}
	return &EventView{Event: event, Role: role, ParticipantCount: count, InviteID: inviteID}, nil
}

// ParticipantList is a page of participants and which of them the viewer
// liked.
type ParticipantList struct {
	Rows      []repository.EventParticipantRow
	Total     int64
	LikedByMe map[uuid.UUID]bool
}

// Participants lists who takes part, for organizers and participants. A
// participant does not see themselves, nor people they blocked or who
// blocked them.
func (s *EventService) Participants(ctx context.Context, userID, eventID uuid.UUID, page repository.Page) (*ParticipantList, error) {
	event, err := s.load(ctx, eventID)
	if err != nil {
		return nil, err
	}
	role, _, err := s.role(ctx, event, userID)
	if err != nil {
		return nil, err
	}
	filter := repository.ParticipantFilter{EventID: eventID, Page: page}
	var me *uuid.UUID
	switch role {
	case EventRoleOrganizer:
	case EventRoleParticipant:
		entityID, err := s.memberEntity(userID)
		if err != nil {
			return nil, err
		}
		filter.HiddenFor, me = &entityID, &entityID
	default:
		return nil, ErrEventNotFound
	}
	rows, total, err := s.events.ListParticipants(ctx, filter)
	if err != nil {
		return nil, err
	}
	out := &ParticipantList{Rows: rows, Total: total, LikedByMe: map[uuid.UUID]bool{}}
	if me != nil {
		ids := make([]uuid.UUID, len(rows))
		for i := range rows {
			ids[i] = rows[i].EntityID
		}
		if out.LikedByMe, err = s.events.LikedBy(ctx, eventID, *me, ids); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ---- organizers -------------------------------------------------------------

// organized loads an event userID organizes.
func (s *EventService) organized(ctx context.Context, userID, eventID uuid.UUID) (*entities.Event, error) {
	event, err := s.load(ctx, eventID)
	if err != nil {
		return nil, err
	}
	for _, o := range event.Organizers {
		if o.UserID == userID {
			return event, nil
		}
	}
	// Do not reveal events to people who have nothing to do with them.
	if _, _, err := s.role(ctx, event, userID); err != nil {
		return nil, err
	}
	return nil, ErrNotEventOrganizer
}

// canInvite checks the event takes members and has room.
func (s *EventService) canInvite(ctx context.Context, event *entities.Event) error {
	if !event.AcceptsMembers() {
		return ErrEventNotJoinable
	}
	count, err := s.events.CountParticipants(ctx, event.ID)
	if err != nil {
		return err
	}
	if count >= int64(event.Quota) {
		return ErrEventFull
	}
	return nil
}

// InviteByUsername invites the account with this username (as typed: a
// leading @ and capitals are fine). Organizers never see or type an email.
func (s *EventService) InviteByUsername(ctx context.Context, organizerID, eventID uuid.UUID, name string) (*entities.EventInvite, error) {
	event, err := s.organized(ctx, organizerID, eventID)
	if err != nil {
		return nil, err
	}
	invitee, err := s.users.GetByUsername(username.Normalize(name))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrInviteeNotFound
	}
	if err != nil {
		return nil, err
	}
	if invitee.Status != entities.UserStatusActive {
		return nil, ErrInviteeNotFound
	}
	for _, o := range event.Organizers {
		if o.UserID == invitee.ID {
			return nil, ErrOrganizerNotInvited
		}
	}
	in, err := s.events.IsParticipant(ctx, eventID, invitee.EntityID)
	if err != nil {
		return nil, err
	}
	if in {
		return nil, ErrAlreadyParticipant
	}
	if err := s.canInvite(ctx, event); err != nil {
		return nil, err
	}

	now := s.now()
	invite := &entities.EventInvite{
		EventID: eventID, InviterUserID: &organizerID, Kind: entities.EventInviteDirect,
		InviteeUserID: &invitee.ID, Status: entities.EventInvitePending, ExpiresAt: now.Add(entities.EventInviteTTL),
		CreatedAt: now,
	}
	created, err := s.events.CreateInvite(ctx, invite)
	if err != nil {
		return nil, err
	}
	if !created {
		return nil, ErrAlreadyInvited
	}
	if s.notify != nil {
		if err := s.notify.TriggerEventInviteNotification(ctx, EventInviteNotificationPayload{
			UserID: invitee.ID, EventID: eventID, InviteID: invite.ID, EventTitle: event.Title,
		}); err != nil {
			log.Printf("[Events] failed to notify %s of an invite: %v", invitee.ID, err)
		}
	}
	invite.Invitee = invitee
	return invite, nil
}

// InviteLink is a new single-use link. Token is shown once; only its hash
// is stored.
type InviteLink struct {
	Invite *entities.EventInvite
	Token  string
	URL    string
}

// CreateInviteLink makes a single-use invite link.
func (s *EventService) CreateInviteLink(ctx context.Context, organizerID, eventID uuid.UUID) (*InviteLink, error) {
	event, err := s.organized(ctx, organizerID, eventID)
	if err != nil {
		return nil, err
	}
	if err := s.canInvite(ctx, event); err != nil {
		return nil, err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	hash := hashInviteToken(token)
	now := s.now()
	invite := &entities.EventInvite{
		EventID: eventID, InviterUserID: &organizerID, Kind: entities.EventInviteLink,
		TokenHash: &hash, Status: entities.EventInvitePending, ExpiresAt: now.Add(entities.EventInviteTTL),
		CreatedAt: now,
	}
	if _, err := s.events.CreateInvite(ctx, invite); err != nil {
		return nil, err
	}
	return &InviteLink{Invite: invite, Token: token, URL: weblinks.EventInvite(token)}, nil
}

func hashInviteToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Invites lists the event's invites, for its organizers.
func (s *EventService) Invites(ctx context.Context, organizerID, eventID uuid.UUID, page repository.Page) ([]entities.EventInvite, int64, error) {
	if _, err := s.organized(ctx, organizerID, eventID); err != nil {
		return nil, 0, err
	}
	return s.events.ListInvites(ctx, eventID, page)
}

// RevokeInvite withdraws a pending invite or link.
func (s *EventService) RevokeInvite(ctx context.Context, organizerID, eventID, inviteID uuid.UUID) error {
	if _, err := s.organized(ctx, organizerID, eventID); err != nil {
		return err
	}
	ok, err := s.events.RevokeInvite(ctx, eventID, inviteID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrInviteUnusable
	}
	return nil
}

// SetQuota changes how many can take part, between the current number of
// participants and the maximum the admin set.
func (s *EventService) SetQuota(ctx context.Context, organizerID, eventID uuid.UUID, quota int) error {
	if _, err := s.organized(ctx, organizerID, eventID); err != nil {
		return err
	}
	ok, err := s.events.SetQuota(ctx, eventID, quota)
	if err != nil {
		return err
	}
	if !ok {
		return ErrInvalidQuota
	}
	return nil
}

// RemoveParticipant takes someone out of the event. They can be invited again.
func (s *EventService) RemoveParticipant(ctx context.Context, organizerID, eventID, entityID uuid.UUID) error {
	if _, err := s.organized(ctx, organizerID, eventID); err != nil {
		return err
	}
	ok, err := s.events.RemoveParticipant(ctx, eventID, entityID, &organizerID, nil, s.now())
	if err != nil {
		return err
	}
	if !ok {
		return ErrParticipantNotFound
	}
	return nil
}

// Start opens a published event: likes and comments become possible.
func (s *EventService) Start(ctx context.Context, organizerID, eventID uuid.UUID) error {
	return s.move(ctx, organizerID, eventID, entities.EventStatusPublished, entities.EventStatusOngoing)
}

// End closes a running event: the ranking is frozen, participants are told,
// and from then on everything is read-only.
func (s *EventService) End(ctx context.Context, organizerID, eventID uuid.UUID) error {
	if err := s.move(ctx, organizerID, eventID, entities.EventStatusOngoing, entities.EventStatusEnded); err != nil {
		return err
	}
	s.NotifyResults(ctx, eventID)
	return nil
}

func (s *EventService) move(ctx context.Context, organizerID, eventID uuid.UUID, from, to entities.EventStatus) error {
	if _, err := s.organized(ctx, organizerID, eventID); err != nil {
		return err
	}
	ok, err := s.events.SetStatus(ctx, eventID, []entities.EventStatus{from}, to, s.now())
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: only a %s event can become %s", ErrEventStatus, from, to)
	}
	return nil
}

// ---- invitees ---------------------------------------------------------------

// AcceptInvite accepts a direct invite addressed to userID.
func (s *EventService) AcceptInvite(ctx context.Context, userID, inviteID uuid.UUID) (uuid.UUID, error) {
	invite, err := s.events.GetInvite(ctx, inviteID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return uuid.Nil, ErrInviteUnusable
	}
	if err != nil {
		return uuid.Nil, err
	}
	if invite.Kind != entities.EventInviteDirect || invite.InviteeUserID == nil || *invite.InviteeUserID != userID {
		return uuid.Nil, ErrInviteUnusable
	}
	return invite.EventID, s.join(ctx, userID, invite.ID)
}

// DeclineInvite declines a direct invite addressed to userID.
func (s *EventService) DeclineInvite(ctx context.Context, userID, inviteID uuid.UUID) error {
	ok, err := s.events.DeclineInvite(ctx, inviteID, userID, s.now())
	if err != nil {
		return err
	}
	if !ok {
		return ErrInviteUnusable
	}
	return nil
}

// LinkPreview is what an invite link leads to, before accepting it.
type LinkPreview struct {
	Event  *entities.Event
	Usable bool
}

func (s *EventService) linkInvite(ctx context.Context, token string) (*entities.EventInvite, error) {
	invite, err := s.events.GetInviteByTokenHash(ctx, hashInviteToken(strings.TrimSpace(token)))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrInviteUnusable
	}
	if err != nil {
		return nil, err
	}
	if invite.Kind != entities.EventInviteLink || invite.Event == nil || !invite.Event.IsVisibleInApp() {
		return nil, ErrInviteUnusable
	}
	return invite, nil
}

// PreviewLink shows the event a link invites to, without using it.
func (s *EventService) PreviewLink(ctx context.Context, token string) (*LinkPreview, error) {
	invite, err := s.linkInvite(ctx, token)
	if err != nil {
		return nil, err
	}
	return &LinkPreview{Event: invite.Event, Usable: invite.IsUsable(s.now()) && invite.Event.AcceptsMembers()}, nil
}

// AcceptLink joins the event a link invites to, using the link up.
func (s *EventService) AcceptLink(ctx context.Context, userID uuid.UUID, token string) (uuid.UUID, error) {
	invite, err := s.linkInvite(ctx, token)
	if err != nil {
		return uuid.Nil, err
	}
	return invite.EventID, s.join(ctx, userID, invite.ID)
}

func (s *EventService) join(ctx context.Context, userID, inviteID uuid.UUID) error {
	entityID, err := s.memberEntity(userID)
	if err != nil {
		return err
	}
	outcome, err := s.events.AcceptInvite(ctx, inviteID, userID, entityID, s.now())
	if err != nil {
		return err
	}
	switch outcome {
	case repository.Joined:
		return nil
	case repository.JoinEventFull:
		return ErrEventFull
	case repository.JoinEventClosed:
		return ErrEventNotJoinable
	case repository.JoinAlreadyMember:
		return ErrAlreadyParticipant
	case repository.JoinIsOrganizer:
		return ErrOrganizerNotInvited
	default:
		return ErrInviteUnusable
	}
}
