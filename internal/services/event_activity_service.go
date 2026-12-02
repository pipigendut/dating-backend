package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
)

// What participants do in an event: like each other (a mutual like is a
// match, with a chat), comment on profiles, and see the ranking at the end.

// ResultsTopN is how much of the ranking participants see (plus their own
// place); organizers and admins see all of it.
const ResultsTopN = 10

// ResultsLikesShown is down to which place participants see like counts,
// their own included; below it they see only the place. Organizers and
// admins see every count.
const ResultsLikesShown = 2

// viewer is someone looking at an event from the inside.
type viewer struct {
	event *entities.Event
	role  EventRole
	// entityID is set for a participant.
	entityID uuid.UUID
}

// inside loads an event for one of its organizers or participants.
func (s *EventService) inside(ctx context.Context, userID, eventID uuid.UUID) (*viewer, error) {
	event, err := s.load(ctx, eventID)
	if err != nil {
		return nil, err
	}
	role, _, err := s.role(ctx, event, userID)
	if err != nil {
		return nil, err
	}
	v := &viewer{event: event, role: role}
	switch role {
	case EventRoleOrganizer:
	case EventRoleParticipant:
		if v.entityID, err = s.memberEntity(userID); err != nil {
			return nil, err
		}
	default:
		return nil, ErrEventNotFound // only invited: not inside yet
	}
	return v, nil
}

// participant loads an event for one of its participants (likes, comments
// and matches are theirs only, not the organizers').
func (s *EventService) participant(ctx context.Context, userID, eventID uuid.UUID) (*viewer, error) {
	v, err := s.inside(ctx, userID, eventID)
	if err != nil {
		return nil, err
	}
	if v.role != EventRoleParticipant {
		return nil, ErrNotEventParticipant
	}
	return v, nil
}

// visibleTarget checks entityID takes part and is not hidden from the viewer
// by a block. Anything else looks like it does not exist.
func (s *EventService) visibleTarget(ctx context.Context, v *viewer, entityID uuid.UUID) error {
	in, err := s.events.IsParticipant(ctx, v.event.ID, entityID)
	if err != nil {
		return err
	}
	if !in {
		return ErrParticipantNotFound
	}
	if v.role == EventRoleParticipant && entityID != v.entityID {
		blocked, err := s.blocks.Between(ctx, v.entityID, entityID)
		if err != nil {
			return err
		}
		if blocked {
			return ErrParticipantNotFound
		}
	}
	return nil
}

// notice sends a worded event notification; a failure is only logged.
func (s *EventService) notice(ctx context.Context, userIDs []uuid.UUID, title, body string, data map[string]string) {
	if s.notify == nil || len(userIDs) == 0 {
		return
	}
	if err := s.notify.TriggerNotice(ctx, NoticePayload{UserIDs: userIDs, Title: title, Body: body, Data: data}); err != nil {
		eventsLogger.ErrorContext(ctx, "notice failed", "notification_type", data["notification_type"], "error", err)
	}
}

func (s *EventService) nameOf(entityID uuid.UUID) string {
	if u, err := s.users.GetByEntityID(entityID); err == nil {
		return u.FullName
	}
	return "Someone"
}

// ---- profiles and likes -------------------------------------------------------

// ParticipantProfile is a participant's profile inside an event.
type ParticipantProfile struct {
	User      *entities.User
	EntityID  uuid.UUID
	LikedByMe bool
	// ConversationID is the viewer's chat with this participant, if any.
	ConversationID *uuid.UUID
	// Match is set when the viewer and this participant matched, once the
	// event has ended: until then matches are a secret.
	Match *repository.EventMatchRow
}

// Profile shows a participant to an organizer or another participant.
func (s *EventService) Profile(ctx context.Context, userID, eventID, entityID uuid.UUID) (*ParticipantProfile, error) {
	v, err := s.inside(ctx, userID, eventID)
	if err != nil {
		return nil, err
	}
	if err := s.visibleTarget(ctx, v, entityID); err != nil {
		return nil, err
	}
	owner, err := s.users.GetByEntityID(entityID)
	if err != nil {
		return nil, ErrParticipantNotFound
	}
	user, err := s.users.GetWithRelations(owner.ID)
	if err != nil {
		return nil, err
	}
	out := &ParticipantProfile{User: user, EntityID: entityID}
	if v.role == EventRoleParticipant && entityID != v.entityID {
		liked, err := s.events.LikedBy(ctx, eventID, v.entityID, []uuid.UUID{entityID})
		if err != nil {
			return nil, err
		}
		out.LikedByMe = liked[entityID]
		if out.ConversationID, err = s.events.ChatBetween(ctx, eventID, v.entityID, entityID); err != nil {
			return nil, err
		}
		if v.event.Status == entities.EventStatusEnded {
			if out.Match, err = s.events.MatchBetween(ctx, eventID, v.entityID, entityID); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// Like likes a participant, once. A mutual like is a match, which nobody is
// told about until the event ends (NotifyResults): the answer is the same
// either way.
func (s *EventService) Like(ctx context.Context, userID, eventID, entityID uuid.UUID) error {
	v, err := s.participant(ctx, userID, eventID)
	if err != nil {
		return err
	}
	if entityID == v.entityID {
		return fmt.Errorf("%w: you cannot like yourself", ErrParticipantNotFound)
	}
	if err := s.visibleTarget(ctx, v, entityID); err != nil {
		return err
	}
	res, err := s.events.Like(ctx, eventID, v.entityID, entityID, s.now())
	if err != nil {
		return err
	}
	if res.Closed {
		return ErrEventNotOngoing
	}
	return nil
}

// OpenChat returns the viewer's chat with a participant, starting it if
// needed: anyone taking part can message anyone else while the event runs.
func (s *EventService) OpenChat(ctx context.Context, userID, eventID, entityID uuid.UUID) (uuid.UUID, error) {
	v, err := s.participant(ctx, userID, eventID)
	if err != nil {
		return uuid.Nil, err
	}
	if entityID == v.entityID {
		return uuid.Nil, fmt.Errorf("%w: you cannot message yourself", ErrParticipantNotFound)
	}
	if err := s.visibleTarget(ctx, v, entityID); err != nil {
		return uuid.Nil, err
	}
	id, closed, err := s.events.OpenChat(ctx, eventID, v.entityID, entityID, s.now())
	if err != nil {
		return uuid.Nil, err
	}
	if closed {
		return uuid.Nil, ErrEventNotOngoing
	}
	return id, nil
}

// EventChat is one of the viewer's chats in an event.
type EventChat struct {
	repository.EventChatRow
	// Open: messages can be sent (the event runs, or it ended and the pair
	// matched).
	Open bool
}

// Chats lists the viewer's chats in the event. Whether the pair matched is
// shown only once the event has ended.
func (s *EventService) Chats(ctx context.Context, userID, eventID uuid.UUID) ([]EventChat, error) {
	v, err := s.participant(ctx, userID, eventID)
	if err != nil {
		return nil, err
	}
	rows, err := s.events.Chats(ctx, eventID, v.entityID)
	if err != nil {
		return nil, err
	}
	ended := v.event.Status == entities.EventStatusEnded
	out := make([]EventChat, 0, len(rows))
	for _, r := range rows {
		blocked, err := s.blocks.Between(ctx, v.entityID, r.EntityID)
		if err != nil {
			return nil, err
		}
		if blocked {
			continue
		}
		r.Matched = r.Matched && ended
		out = append(out, EventChat{EventChatRow: r, Open: v.event.Status == entities.EventStatusOngoing || r.Matched})
	}
	return out, nil
}

// Unlike takes a like back, and the match with it if the pair had matched.
// Their chat stays.
func (s *EventService) Unlike(ctx context.Context, userID, eventID, entityID uuid.UUID) error {
	v, err := s.participant(ctx, userID, eventID)
	if err != nil {
		return err
	}
	res, err := s.events.Unlike(ctx, eventID, v.entityID, entityID, s.now())
	if err != nil {
		return err
	}
	if res.Closed {
		return ErrEventNotOngoing
	}
	return nil
}

// Matches lists the viewer's matches in the event, with their chats.
func (s *EventService) Matches(ctx context.Context, userID, eventID uuid.UUID) ([]repository.EventMatchRow, error) {
	v, err := s.participant(ctx, userID, eventID)
	if err != nil {
		return nil, err
	}
	// Matches are a secret until the event ends.
	if v.event.Status != entities.EventStatusEnded {
		return []repository.EventMatchRow{}, nil
	}
	rows, err := s.events.Matches(ctx, eventID, v.entityID)
	if err != nil {
		return nil, err
	}
	// Someone blocked since stays out of sight.
	out := rows[:0]
	for _, r := range rows {
		blocked, err := s.blocks.Between(ctx, v.entityID, r.EntityID)
		if err != nil {
			return nil, err
		}
		if !blocked {
			out = append(out, r)
		}
	}
	return out, nil
}

// ---- comments ---------------------------------------------------------------

// CommentList is a page of comments on a profile and what the viewer may do.
type CommentList struct {
	Rows  []repository.EventCommentRow
	Total int64
	// CanDelete reports, per comment ID, whether the viewer may delete it.
	CanDelete map[uuid.UUID]bool
}

// Comments lists the comments on a participant's profile, with replies.
func (s *EventService) Comments(ctx context.Context, userID, eventID, entityID uuid.UUID, page repository.Page) (*CommentList, error) {
	v, err := s.inside(ctx, userID, eventID)
	if err != nil {
		return nil, err
	}
	if err := s.visibleTarget(ctx, v, entityID); err != nil {
		return nil, err
	}
	filter := repository.CommentFilter{EventID: eventID, TargetEntityID: entityID, Page: page}
	if v.role == EventRoleParticipant {
		filter.HiddenFor = &v.entityID
	}
	rows, total, err := s.events.ListComments(ctx, filter)
	if err != nil {
		return nil, err
	}
	out := &CommentList{Rows: rows, Total: total, CanDelete: map[uuid.UUID]bool{}}
	for i := range rows {
		for _, c := range append([]repository.EventCommentRow{rows[i]}, rows[i].Replies...) {
			out.CanDelete[c.ID] = s.mayDelete(v, userID, &c.EventComment)
		}
	}
	return out, nil
}

// mayDelete: the author, the participant whose profile it is on, and the
// organizers.
func (s *EventService) mayDelete(v *viewer, userID uuid.UUID, c *entities.EventComment) bool {
	return v.role == EventRoleOrganizer || c.AuthorUserID == userID ||
		(v.role == EventRoleParticipant && c.TargetEntityID == v.entityID)
}

// AddComment comments on a participant's profile, or replies to a comment
// there. A reply to a reply goes under the same top-level comment: there is
// one level of replies.
func (s *EventService) AddComment(ctx context.Context, userID, eventID, entityID uuid.UUID, parentID *uuid.UUID, body string) (*entities.EventComment, error) {
	v, err := s.participant(ctx, userID, eventID)
	if err != nil {
		return nil, err
	}
	if v.event.Status != entities.EventStatusOngoing {
		return nil, ErrEventNotOngoing
	}
	body = strings.TrimSpace(body)
	if body == "" || utf8.RuneCountInString(body) > entities.MaxEventCommentLength {
		return nil, fmt.Errorf("%w: write 1 to %d characters", ErrInvalidComment, entities.MaxEventCommentLength)
	}
	if err := s.visibleTarget(ctx, v, entityID); err != nil {
		return nil, err
	}

	var parent *entities.EventComment
	if parentID != nil {
		parent, err = s.events.GetComment(ctx, *parentID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrCommentNotFound
		}
		if err != nil {
			return nil, err
		}
		if parent.EventID != eventID || parent.TargetEntityID != entityID || parent.DeletedAt != nil {
			return nil, ErrCommentNotFound
		}
		if parent.ParentID != nil {
			top := *parent.ParentID
			parentID = &top
		}
	}

	comment := &entities.EventComment{
		EventID: eventID, TargetEntityID: entityID, AuthorUserID: userID, ParentID: parentID, Body: body, CreatedAt: s.now(),
	}
	if err := s.events.CreateComment(ctx, comment); err != nil {
		return nil, err
	}
	s.tellComment(ctx, v.event, userID, comment, parent)
	return comment, nil
}

// tellComment tells the profile's owner, and the person replied to.
func (s *EventService) tellComment(ctx context.Context, event *entities.Event, authorID uuid.UUID, c *entities.EventComment, parent *entities.EventComment) {
	author := "Someone"
	if u, err := s.users.GetByID(authorID); err == nil {
		author = u.FullName
	}
	snippet := c.Body
	if utf8.RuneCountInString(snippet) > 80 {
		snippet = string([]rune(snippet)[:80]) + "…"
	}
	data := map[string]string{
		"notification_type": "event_comment", "event_id": event.ID.String(),
		"entity_id": c.TargetEntityID.String(), "comment_id": c.ID.String(),
	}
	told := map[uuid.UUID]bool{authorID: true}
	owners, err := s.events.EntityUserIDs(ctx, c.TargetEntityID)
	if err != nil {
		eventsLogger.ErrorContext(ctx, "comment notice failed", "error", err)
	}
	var toOwners []uuid.UUID
	for _, id := range owners {
		if !told[id] {
			told[id] = true
			toOwners = append(toOwners, id)
		}
	}
	s.notice(ctx, toOwners, event.Title, fmt.Sprintf("%s commented on your profile: %s", author, snippet), data)
	if parent != nil && !told[parent.AuthorUserID] {
		s.notice(ctx, []uuid.UUID{parent.AuthorUserID}, event.Title, fmt.Sprintf("%s replied to your comment: %s", author, snippet), data)
	}
}

// DeleteComment removes a comment (and hides its replies), for its author,
// the participant whose profile it is on, and the organizers.
func (s *EventService) DeleteComment(ctx context.Context, userID, eventID, commentID uuid.UUID) error {
	v, err := s.inside(ctx, userID, eventID)
	if err != nil {
		return err
	}
	c, err := s.events.GetComment(ctx, commentID)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && (c.EventID != eventID || c.DeletedAt != nil)) {
		return ErrCommentNotFound
	}
	if err != nil {
		return err
	}
	if !s.mayDelete(v, userID, c) {
		return ErrNotEventOrganizer
	}
	ok, err := s.events.DeleteComment(ctx, commentID, &userID, nil, s.now())
	if err != nil {
		return err
	}
	if !ok {
		return ErrCommentNotFound
	}
	return nil
}

// ReportComment reports a comment's author to the moderators, with the
// comment as evidence.
func (s *EventService) ReportComment(ctx context.Context, userID, eventID, commentID uuid.UUID, reason entities.ReportReason, details string) error {
	if _, err := s.inside(ctx, userID, eventID); err != nil {
		return err
	}
	c, err := s.events.GetComment(ctx, commentID)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && c.EventID != eventID) {
		return ErrCommentNotFound
	}
	if err != nil {
		return err
	}
	if s.reports == nil {
		return errors.New("reports are not available")
	}
	author, err := s.users.GetByID(c.AuthorUserID)
	if err != nil {
		return ErrCommentNotFound
	}
	return s.reports.Report(ctx, userID, ReportInput{
		EntityID: author.EntityID, Reason: reason, Details: details,
		EventID: &eventID, EventComment: c, EventCommentAuthor: author.FullName,
	})
}

// ---- results ----------------------------------------------------------------

// Results is the frozen ranking as one viewer sees it.
type Results struct {
	Rows  []repository.EventResultRow
	Total int64
	// Mine is the viewer's own place, for a participant.
	Mine *repository.EventResultRow
	// LikesShownTo is the last place whose like count the viewer may see;
	// 0 means every place.
	LikesShownTo int
}

// ShowsLikes reports whether the viewer may see the like count of a place.
func (r *Results) ShowsLikes(rank int) bool {
	return r.LikesShownTo == 0 || rank <= r.LikesShownTo
}

// Results shows the ranking of an ended event: the top ResultsTopN and their
// own place to a participant, with like counts of the first
// ResultsLikesShown places only; every place and count (paged) to an
// organizer.
func (s *EventService) Results(ctx context.Context, userID, eventID uuid.UUID, page repository.Page) (*Results, error) {
	v, err := s.inside(ctx, userID, eventID)
	if err != nil {
		return nil, err
	}
	if v.event.Status != entities.EventStatusEnded {
		return nil, ErrResultsNotReady
	}
	if v.role == EventRoleParticipant {
		page = repository.Page{Number: 1, Size: ResultsTopN}
	}
	rows, total, err := s.events.Results(ctx, eventID, page)
	if err != nil {
		return nil, err
	}
	out := &Results{Rows: rows, Total: total}
	if v.role == EventRoleParticipant {
		out.LikesShownTo = ResultsLikesShown
		if out.Mine, err = s.events.ResultFor(ctx, eventID, v.entityID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// MatchPairs lists the event's matches for its organizers, with totals.
func (s *EventService) MatchPairs(ctx context.Context, organizerID, eventID uuid.UUID, q string, page repository.Page) ([]repository.EventMatchPairRow, int64, repository.EventMatchStats, error) {
	if _, err := s.organized(ctx, organizerID, eventID); err != nil {
		return nil, 0, repository.EventMatchStats{}, err
	}
	rows, total, err := s.events.MatchPairs(ctx, eventID, q, page)
	if err != nil {
		return nil, 0, repository.EventMatchStats{}, err
	}
	stats, err := s.events.MatchStats(ctx, eventID)
	return rows, total, stats, err
}

// NotifyResults runs once the event has ended: matches are revealed (each
// matched pair gets a chat that stays open) and every participant is told,
// with their number of matches if they have any.
func (s *EventService) NotifyResults(ctx context.Context, eventID uuid.UUID) {
	event, err := s.events.Get(ctx, eventID)
	if err != nil {
		eventsLogger.ErrorContext(ctx, "results notice failed", "error", err)
		return
	}
	counts, err := s.events.RevealMatches(ctx, eventID, s.now())
	if err != nil {
		eventsLogger.ErrorContext(ctx, "match reveal failed", "error", err)
	}
	users, err := s.events.ParticipantUserIDs(ctx, eventID)
	if err != nil {
		eventsLogger.ErrorContext(ctx, "results notice failed", "error", err)
		return
	}
	matched := map[uuid.UUID]bool{}
	for entityID, n := range counts {
		ids, err := s.events.EntityUserIDs(ctx, entityID)
		if err != nil {
			eventsLogger.ErrorContext(ctx, "matches notice failed", "error", err)
			continue
		}
		body := fmt.Sprintf("You have %d matches! See who, and say hi.", n)
		if n == 1 {
			body = "You have a match! See who, and say hi."
		}
		s.notice(ctx, ids, event.Title+" has ended", body,
			map[string]string{"notification_type": "event_matches", "event_id": eventID.String()})
		for _, id := range ids {
			matched[id] = true
		}
	}
	rest := make([]uuid.UUID, 0, len(users))
	for _, id := range users {
		if !matched[id] {
			rest = append(rest, id)
		}
	}
	s.notice(ctx, rest, event.Title+" has ended", "The ranking is out. See where you placed!",
		map[string]string{"notification_type": "event_results", "event_id": eventID.String()})
}
