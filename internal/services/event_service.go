package services

import (
	"context"
	"crypto/rand"
	"encoding/base64"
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
	EventRoleInvited     EventRole = "invited" // has a pending invite
	// EventRoleVisitor: someone not in the event looking at it, a public one
	// or a private one opened from its share link. They can request to join.
	EventRoleVisitor EventRole = "visitor"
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
	config  ConfigService
	now     func() time.Time
}

func NewEventService(events repository.EventRepository, users repository.UserRepository, blocks repository.BlockRepository, reports *ReportService, notify eventNotifier, config ConfigService) *EventService {
	return &EventService{events: events, users: users, blocks: blocks, reports: reports, notify: notify, config: config, now: time.Now}
}

// EventView is an event as one user sees it.
type EventView struct {
	Event            *entities.Event
	Role             EventRole
	ParticipantCount int64
	// InviteID is the user's pending invite, when Role is invited.
	InviteID *uuid.UUID
	// Request is a visitor's request to join, when it is pending or was
	// rejected less than the cooldown ago; nil when they can request.
	Request *JoinRequestState
	// PendingRequests is how many wait for an answer (organizers).
	PendingRequests int64
}

// JoinRequestState is where someone's request to join stands.
type JoinRequestState struct {
	Status entities.EventJoinRequestStatus // pending or rejected
	// RetryAt is when a rejected person can ask again.
	RetryAt *time.Time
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
	if event.Visibility == entities.EventPublic && event.TakesRequests() {
		return EventRoleVisitor, nil, nil
	}
	return "", nil, ErrEventNotFound
}

// EventsOverview is event mode's list: the user's invitations, events and
// organized events, and the public ones they can request, with where their
// requests to those stand.
type EventsOverview struct {
	repository.MyEvents
	// Requests holds the public events' request states (missing: can request).
	Requests map[uuid.UUID]JoinRequestState
}

// MyEvents lists what event mode shows a user.
func (s *EventService) MyEvents(ctx context.Context, userID uuid.UUID) (*EventsOverview, error) {
	entityID, err := s.memberEntity(userID)
	if err != nil {
		return nil, err
	}
	mine, err := s.events.MyEvents(ctx, userID, []uuid.UUID{entityID}, s.now())
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(mine.Public))
	for i := range mine.Public {
		ids[i] = mine.Public[i].ID
	}
	latest, err := s.events.LatestJoinRequests(ctx, userID, ids)
	if err != nil {
		return nil, err
	}
	out := &EventsOverview{MyEvents: mine, Requests: map[uuid.UUID]JoinRequestState{}}
	for id, q := range latest {
		if st := s.requestState(&q); st != nil {
			out.Requests[id] = *st
		}
	}
	return out, nil
}

// requestState is where request q stands, or nil when its person can ask
// (again): it was cancelled, approved (and they left), or rejected longer
// than the cooldown ago.
func (s *EventService) requestState(q *entities.EventJoinRequest) *JoinRequestState {
	switch q.Status {
	case entities.EventRequestPending:
		return &JoinRequestState{Status: q.Status}
	case entities.EventRequestRejected:
		if q.DecidedAt == nil {
			return nil
		}
		retry := q.DecidedAt.Add(s.requestCooldown())
		if s.now().Before(retry) {
			return &JoinRequestState{Status: q.Status, RetryAt: &retry}
		}
	}
	return nil
}

// requestCooldown is how long after a rejection someone can ask again (the
// event_request_cooldown_minutes app config).
func (s *EventService) requestCooldown() time.Duration {
	return time.Duration(s.config.Int("event_request_cooldown_minutes")) * time.Minute
}

// latestRequest is userID's request state for the event.
func (s *EventService) latestRequest(ctx context.Context, eventID, userID uuid.UUID) (*JoinRequestState, error) {
	latest, err := s.events.LatestJoinRequests(ctx, userID, []uuid.UUID{eventID})
	if err != nil {
		return nil, err
	}
	q, ok := latest[eventID]
	if !ok {
		return nil, nil
	}
	return s.requestState(&q), nil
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
	return s.view(ctx, event, role, inviteID, userID)
}

// view is the event as userID sees it in their role.
func (s *EventService) view(ctx context.Context, event *entities.Event, role EventRole, inviteID *uuid.UUID, userID uuid.UUID) (*EventView, error) {
	count, err := s.events.CountParticipants(ctx, event.ID)
	if err != nil {
		return nil, err
	}
	v := &EventView{Event: event, Role: role, ParticipantCount: count, InviteID: inviteID}
	switch role {
	case EventRoleVisitor:
		if v.Request, err = s.latestRequest(ctx, event.ID, userID); err != nil {
			return nil, err
		}
	case EventRoleOrganizer:
		if v.PendingRequests, err = s.events.CountPendingJoinRequests(ctx, event.ID); err != nil {
			return nil, err
		}
	}
	return v, nil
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
	case EventRoleVisitor:
		return nil, ErrNotEventParticipant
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
		EventID: eventID, InviterUserID: &organizerID,
		InviteeUserID: invitee.ID, Status: entities.EventInvitePending, ExpiresAt: now.Add(entities.EventInviteTTL),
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

// Invites lists the event's invites, for its organizers.
func (s *EventService) Invites(ctx context.Context, organizerID, eventID uuid.UUID, page repository.Page) ([]entities.EventInvite, int64, error) {
	if _, err := s.organized(ctx, organizerID, eventID); err != nil {
		return nil, 0, err
	}
	return s.events.ListInvites(ctx, eventID, page)
}

// RevokeInvite withdraws a pending invite.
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

// ---- share link and requests to join ---------------------------------------

// ShareLink is the event's share link, made on first use. Whoever opens it
// can request to join.
func (s *EventService) ShareLink(ctx context.Context, organizerID, eventID uuid.UUID) (string, error) {
	event, err := s.organized(ctx, organizerID, eventID)
	if err != nil {
		return "", err
	}
	if event.ShareToken != nil {
		return weblinks.EventShare(*event.ShareToken), nil
	}
	return s.newShareLink(ctx, event.ID)
}

// NewShareLink replaces the event's share link: the old one stops working.
func (s *EventService) NewShareLink(ctx context.Context, organizerID, eventID uuid.UUID) (string, error) {
	if _, err := s.organized(ctx, organizerID, eventID); err != nil {
		return "", err
	}
	return s.newShareLink(ctx, eventID)
}

func (s *EventService) newShareLink(ctx context.Context, eventID uuid.UUID) (string, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	if err := s.events.SetShareToken(ctx, eventID, token); err != nil {
		return "", err
	}
	return weblinks.EventShare(token), nil
}

// sharedEvent is the event a share link leads to.
func (s *EventService) sharedEvent(ctx context.Context, token string) (*entities.Event, error) {
	event, err := s.events.GetByShareToken(ctx, strings.TrimSpace(token))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrShareLinkUnusable
	}
	if err != nil {
		return nil, err
	}
	if !event.IsVisibleInApp() {
		return nil, ErrShareLinkUnusable
	}
	return event, nil
}

// PreviewShareLink is the event a share link leads to, as userID sees it:
// someone not in a private event sees it too, as a visitor.
func (s *EventService) PreviewShareLink(ctx context.Context, userID uuid.UUID, token string) (*EventView, error) {
	event, err := s.sharedEvent(ctx, token)
	if err != nil {
		return nil, err
	}
	role, inviteID, err := s.role(ctx, event, userID)
	if errors.Is(err, ErrEventNotFound) {
		role, err = EventRoleVisitor, nil
	}
	if err != nil {
		return nil, err
	}
	return s.view(ctx, event, role, inviteID, userID)
}

// RequestToJoin asks to join a public event, from the app.
func (s *EventService) RequestToJoin(ctx context.Context, userID, eventID uuid.UUID) (*entities.EventJoinRequest, error) {
	event, err := s.load(ctx, eventID)
	if err != nil {
		return nil, err
	}
	if event.Visibility != entities.EventPublic {
		// A private event is asked for through its share link only.
		if _, _, err := s.role(ctx, event, userID); err != nil {
			return nil, err
		}
		return nil, ErrEventNotJoinable
	}
	return s.request(ctx, event, userID, entities.EventRequestViaList)
}

// RequestByShareLink asks to join the event a share link leads to.
func (s *EventService) RequestByShareLink(ctx context.Context, userID uuid.UUID, token string) (*entities.EventJoinRequest, error) {
	event, err := s.sharedEvent(ctx, token)
	if err != nil {
		return nil, err
	}
	return s.request(ctx, event, userID, entities.EventRequestViaLink)
}

func (s *EventService) request(ctx context.Context, event *entities.Event, userID uuid.UUID, via entities.EventJoinRequestVia) (*entities.EventJoinRequest, error) {
	if !event.TakesRequests() {
		return nil, ErrEventNotJoinable
	}
	role, _, err := s.role(ctx, event, userID)
	if err != nil && !errors.Is(err, ErrEventNotFound) {
		return nil, err
	}
	switch role {
	case EventRoleOrganizer:
		return nil, ErrOrganizerNotInvited
	case EventRoleParticipant:
		return nil, ErrAlreadyParticipant
	case EventRoleInvited:
		return nil, ErrInvitedToEvent
	}
	state, err := s.latestRequest(ctx, event.ID, userID)
	if err != nil {
		return nil, err
	}
	if state != nil {
		if state.Status == entities.EventRequestPending {
			return nil, ErrAlreadyRequested
		}
		return nil, &RequestCooldownError{RetryAt: *state.RetryAt}
	}

	request := &entities.EventJoinRequest{
		EventID: event.ID, UserID: userID, Via: via, Status: entities.EventRequestPending, CreatedAt: s.now(),
	}
	created, err := s.events.CreateJoinRequest(ctx, request)
	if err != nil {
		return nil, err
	}
	if !created {
		return nil, ErrAlreadyRequested
	}
	organizers := make([]uuid.UUID, len(event.Organizers))
	for i, o := range event.Organizers {
		organizers[i] = o.UserID
	}
	name := "Someone"
	if u, err := s.users.GetByID(userID); err == nil && u.FullName != "" {
		name = u.FullName
	}
	s.notice(ctx, organizers, "New request to join", fmt.Sprintf("%s wants to join %s.", name, event.Title),
		map[string]string{"notification_type": "event_request", "event_id": event.ID.String()})
	return request, nil
}

// CancelRequest withdraws userID's pending request.
func (s *EventService) CancelRequest(ctx context.Context, userID, eventID uuid.UUID) error {
	ok, err := s.events.CancelJoinRequest(ctx, eventID, userID, s.now())
	if err != nil {
		return err
	}
	if !ok {
		return ErrRequestNotFound
	}
	return nil
}

// Requests lists the pending requests to join, for organizers.
func (s *EventService) Requests(ctx context.Context, organizerID, eventID uuid.UUID, filter repository.JoinRequestFilter) ([]repository.JoinRequestRow, int64, error) {
	if _, err := s.organized(ctx, organizerID, eventID); err != nil {
		return nil, 0, err
	}
	filter.EventID, filter.Today = eventID, s.now()
	return s.events.ListJoinRequests(ctx, filter)
}

// DecideRequests approves or rejects pending requests, for organizers.
// Approvals past the quota stay pending (Full in the result).
func (s *EventService) DecideRequests(ctx context.Context, organizerID, eventID uuid.UUID, requestIDs []uuid.UUID, approve bool) (repository.JoinDecision, error) {
	event, err := s.organized(ctx, organizerID, eventID)
	if err != nil {
		return repository.JoinDecision{}, err
	}
	if approve && !event.TakesRequests() {
		return repository.JoinDecision{}, ErrEventNotJoinable
	}
	out, err := s.events.DecideJoinRequests(ctx, eventID, requestIDs, approve, organizerID, s.now())
	if err != nil {
		return out, err
	}
	data := func(kind string) map[string]string {
		return map[string]string{"notification_type": kind, "event_id": eventID.String()}
	}
	s.notice(ctx, out.Approved, "You're in 🎉", fmt.Sprintf("Your request to join %s was approved.", event.Title), data("event_request_approved"))
	s.notice(ctx, out.Rejected, "Request not approved", fmt.Sprintf("The organizers of %s didn't approve your request this time.", event.Title), data("event_request_rejected"))
	return out, nil
}

// ---- invitees ---------------------------------------------------------------

// AcceptInvite accepts an invite addressed to userID.
func (s *EventService) AcceptInvite(ctx context.Context, userID, inviteID uuid.UUID) (uuid.UUID, error) {
	invite, err := s.events.GetInvite(ctx, inviteID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return uuid.Nil, ErrInviteUnusable
	}
	if err != nil {
		return uuid.Nil, err
	}
	if invite.InviteeUserID != userID {
		return uuid.Nil, ErrInviteUnusable
	}
	return invite.EventID, s.join(ctx, userID, invite.ID)
}

// DeclineInvite declines an invite addressed to userID.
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
