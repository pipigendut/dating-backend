package services

import (
	"errors"
	"time"
)

// Sentinel errors that handlers match with errors.Is to pick an HTTP status.
var (
	ErrConversationNotFound       = errors.New("conversation not found")
	ErrNotConversationParticipant = errors.New("not a participant of this conversation")
	ErrInvalidMessage             = errors.New("invalid message")

	// ErrNotEntityOwner: the caller tried to act as an entity (their own profile
	// or a group) they do not belong to.
	ErrNotEntityOwner = errors.New("not allowed to act as this entity")
	ErrMatchNotFound  = errors.New("match not found")

	// The two swipe messages are shown verbatim to the user in the app.
	ErrInsufficientCrushBalance = errors.New("Insufficient crush balance") //nolint:staticcheck // ST1005: user-facing text
	ErrLikeLimitReached         = errors.New("Like limit reached")         //nolint:staticcheck // ST1005: user-facing text
	// Rewinding a pass.
	ErrRewindNotInPlan = errors.New("rewind is part of a subscription")
	ErrNothingToRewind = errors.New("only your last swipe can be rewound")
	// ErrHiddenFromSwipe: the user turned Show me in Swipe off (events only),
	// so they neither appear in decks nor swipe.
	ErrHiddenFromSwipe = errors.New("turn on Show me in Swipe to swipe")
	ErrRewindOnlyPass  = errors.New("only a pass can be rewound: a like has already been sent")

	ErrFaceVerificationLimitExceeded = errors.New("daily face verification limit exceeded")
	ErrAlreadyVerified               = errors.New("user is already verified")
	ErrNoProfilePhoto                = errors.New("add a main profile photo before verifying")
	ErrVerificationPending           = errors.New("a verification request is already waiting for review")
	ErrVerificationNotFound          = errors.New("verification request not found")
	ErrVerificationNotPending        = errors.New("verification request has already been decided")
	ErrVerificationSelfiePending     = errors.New("the selfie of a pending request is needed for its review")
	ErrVerificationSelfieDeleted     = errors.New("the selfie of this request is already deleted")
	ErrInvalidVerification           = errors.New("invalid verification request")
	// ErrFaceVerificationFailed: the face matcher could not run (for example
	// the ONNX model is missing). The cause is logged, not shown to the user,
	// and the attempt does not count against the daily limit when the matcher
	// is unavailable.
	ErrFaceVerificationFailed = errors.New("face verification failed, please try again later")
	ErrUserBanned             = errors.New("this account has been banned")

	// Date of birth: an account is for adults (entities.MinimumAge).
	ErrUnderage           = errors.New("You must be at least 18 years old to use Swipee") //nolint:staticcheck // ST1005: user-facing text
	ErrInvalidDateOfBirth = errors.New("Enter your real date of birth, as YYYY-MM-DD")    //nolint:staticcheck // ST1005: user-facing text

	// Blocking
	ErrEntityNotFound = errors.New("user or group not found")
	// ErrCannotBlockSelf: blocking yourself or a group you are a member of.
	ErrCannotBlockSelf = errors.New("you cannot block yourself or your own group")
	ErrBlockNotFound   = errors.New("not blocked")
	// ErrBlocked: the two sides blocked each other; the target is treated as
	// not existing, or (in a chat) the conversation is locked.
	ErrBlocked = errors.New("this conversation is no longer available")

	// Events
	ErrEventNotFound       = errors.New("event not found")
	ErrNotEventOrganizer   = errors.New("only the event's organizers can do this")
	ErrEventNotJoinable    = errors.New("this event does not take new participants")
	ErrEventFull           = errors.New("the event is full")
	ErrInviteUnusable      = errors.New("this invitation is no longer valid")
	ErrAlreadyParticipant  = errors.New("already taking part in this event")
	ErrAlreadyInvited      = errors.New("this person already has a pending invitation")
	ErrOrganizerNotInvited = errors.New("organizers run the event; they cannot be invited to it")
	ErrInviteeNotFound     = errors.New("no account with that username")
	ErrInvitedToEvent      = errors.New("you're invited to this event: accept the invitation")
	ErrAlreadyRequested    = errors.New("you already asked to join this event")
	ErrRequestNotFound     = errors.New("no pending request to join")
	ErrShareLinkUnusable   = errors.New("this link no longer works")
	// ErrInviteCodeUnusable: no event has this code (any more).
	ErrInviteCodeUnusable  = errors.New("This code doesn't match any event. Check it, or ask the organizer: they may have made a new one.") //nolint:staticcheck // ST1005: user-facing text
	ErrEventStatus         = errors.New("the event cannot do this in its current status")
	ErrInvalidQuota        = errors.New("the quota must be between the number of participants and the event's maximum")
	ErrParticipantNotFound = errors.New("not a participant of this event")
	// ErrEventChatClosed: an event chat is read-only once the event is not
	// running (or the sender no longer takes part).
	ErrEventChatClosed = errors.New("this event chat is read-only")
	// ErrTooManyMessages: the sender passed a chat message limit. The error
	// returned is a *TooManyMessagesError, which says when to try again.
	ErrTooManyMessages = errors.New("you are sending messages too fast")
	// ErrPhotosNeedPlan: photos and videos in chats come with a subscription
	// (FeatureSendPhotos).
	ErrPhotosNeedPlan  = errors.New("Sending photos and videos is for subscribers") //nolint:staticcheck // ST1005: user-facing text
	ErrEventNotOngoing = errors.New("this is only possible while the event is running")
	// ErrOrganizesOngoingEvent: an organizer cannot delete their account while
	// an event they organize is running.
	ErrOrganizesOngoingEvent = errors.New("you organize an event that is running")
	ErrNotEventParticipant   = errors.New("only the event's participants can do this")
	ErrResultsNotReady       = errors.New("the ranking is published when the event ends")
	ErrInvalidComment        = errors.New("invalid comment")
	ErrCommentNotFound       = errors.New("comment not found")

	// Reporting
	ErrCannotReportSelf = errors.New("you cannot report yourself or your own group")
	ErrInvalidReport    = errors.New("invalid report")
	ErrReportNotInChat  = errors.New("this conversation is not between you and the reported user")

	// Media
	ErrMediaNotFound        = errors.New("media not found")
	ErrMediaForbidden       = errors.New("media does not belong to this user")
	ErrMediaNotReady        = errors.New("media upload has not been completed")
	ErrUploadIncomplete     = errors.New("no uploaded file found for this media")
	ErrUnknownMediaPurpose  = errors.New("unknown media purpose")
	ErrUnsupportedMediaType = errors.New("unsupported media type")
	ErrMediaTooLarge        = errors.New("media file is too large")
	ErrInvalidMedia         = errors.New("invalid media")
	ErrStorageNotConfigured = errors.New("media storage is not configured")
)

// TooManyMessagesError is ErrTooManyMessages with the time until the limit resets.
type TooManyMessagesError struct {
	RetryAfter time.Duration
}

func (e *TooManyMessagesError) Error() string        { return ErrTooManyMessages.Error() }
func (e *TooManyMessagesError) Is(target error) bool { return target == ErrTooManyMessages }

// RequestCooldownError: the person's last request to join was rejected less
// than the cooldown ago; they can ask again at RetryAt.
type RequestCooldownError struct{ RetryAt time.Time }

func (e *RequestCooldownError) Error() string {
	return "you can ask to join this event again later"
}
