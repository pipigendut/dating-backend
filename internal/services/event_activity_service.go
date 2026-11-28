package services

import (
	"context"
	"errors"
	"fmt"
	"log"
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
	if err := s.notify.TriggerEventNotice(ctx, EventNoticePayload{UserIDs: userIDs, Title: title, Body: body, Data: data}); err != nil {
		log.Printf("[Events] failed to send %s: %v", data["notification_type"], err)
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
	// Match is set when the viewer and this participant matched.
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
		if out.Match, err = s.events.MatchBetween(ctx, eventID, v.entityID, entityID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// LikeOutcome is what a like did.
type LikeOutcome struct {
	// Matched: this like made a match; ConversationID is its chat.
	Matched        bool
	ConversationID uuid.UUID
}

// Like likes a participant, once. A mutual like is a match: both are told,
// and they can chat inside the event.
func (s *EventService) Like(ctx context.Context, userID, eventID, entityID uuid.UUID) (*LikeOutcome, error) {
	v, err := s.participant(ctx, userID, eventID)
	if err != nil {
		return nil, err
	}
	if entityID == v.entityID {
		return nil, fmt.Errorf("%w: you cannot like yourself", ErrParticipantNotFound)
	}
	if err := s.visibleTarget(ctx, v, entityID); err != nil {
		return nil, err
	}
	res, err := s.events.Like(ctx, eventID, v.entityID, entityID, s.now())
	if err != nil {
		return nil, err
	}
	if res.Closed {
		return nil, ErrEventNotOngoing
	}
	out := &LikeOutcome{}
	if res.Match != nil {
		out.Matched, out.ConversationID = true, res.ConversationID
		s.tellMatch(ctx, v.event, v.entityID, entityID, res.ConversationID)
	}
	return out, nil
}

func (s *EventService) tellMatch(ctx context.Context, event *entities.Event, a, b, conversationID uuid.UUID) {
	for _, pair := range [][2]uuid.UUID{{a, b}, {b, a}} {
		users, err := s.events.EntityUserIDs(ctx, pair[0])
		if err != nil {
			log.Printf("[Events] match notice: %v", err)
			continue
		}
		s.notice(ctx, users, "It's a match at "+event.Title+"!",
			fmt.Sprintf("You and %s liked each other. Say hi!", s.nameOf(pair[1])),
			map[string]string{"notification_type": "event_match", "event_id": event.ID.String(), "conversation_id": conversationID.String()})
	}
}

// Unlike takes a like back. If the pair had matched, the match and its chat
// end, as after an unmatch.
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
		log.Printf("[Events] comment notice: %v", err)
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

// NotifyResults tells every participant the ranking is out.
func (s *EventService) NotifyResults(ctx context.Context, eventID uuid.UUID) {
	event, err := s.events.Get(ctx, eventID)
	if err != nil {
		log.Printf("[Events] results notice: %v", err)
		return
	}
	users, err := s.events.ParticipantUserIDs(ctx, eventID)
	if err != nil {
		log.Printf("[Events] results notice: %v", err)
		return
	}
	s.notice(ctx, users, event.Title+" has ended", "The ranking is out. See where you placed!",
		map[string]string{"notification_type": "event_results", "event_id": eventID.String()})
}
