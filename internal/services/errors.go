package services

import "errors"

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
	ErrDailySwipeLimitReached   = errors.New("Daily swipe limit reached")  //nolint:staticcheck // ST1005: user-facing text

	ErrFaceVerificationLimitExceeded = errors.New("daily face verification limit exceeded")
	ErrAlreadyVerified               = errors.New("user is already verified")
	ErrNoProfilePhoto                = errors.New("add a main profile photo before verifying")
	ErrVerificationPending           = errors.New("a verification request is already waiting for review")
	ErrVerificationNotFound          = errors.New("verification request not found")
	ErrVerificationNotPending        = errors.New("verification request has already been decided")
	ErrInvalidVerification           = errors.New("invalid verification request")
	// ErrFaceVerificationFailed: the face matcher could not run (for example
	// the ONNX model is missing). The cause is logged, not shown to the user,
	// and the attempt does not count against the daily limit when the matcher
	// is unavailable.
	ErrFaceVerificationFailed = errors.New("face verification failed, please try again later")
	ErrUserBanned             = errors.New("this account has been banned")

	// Blocking
	ErrEntityNotFound = errors.New("user or group not found")
	// ErrCannotBlockSelf: blocking yourself or a group you are a member of.
	ErrCannotBlockSelf = errors.New("you cannot block yourself or your own group")
	ErrBlockNotFound   = errors.New("not blocked")
	// ErrBlocked: the two sides blocked each other; the target is treated as
	// not existing, or (in a chat) the conversation is locked.
	ErrBlocked = errors.New("this conversation is no longer available")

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
