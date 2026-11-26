package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"reflect"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/providers/faceverify"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

// ConfigFaceVerificationMode is the app config that selects how face
// verification requests are decided.
const ConfigFaceVerificationMode = "face_verification_mode"

// Values of the face_verification_mode app config.
const (
	// FaceVerificationAutoONNX: the ONNX face matcher decides immediately.
	FaceVerificationAutoONNX = "auto_onnx"
	// FaceVerificationAutoMock: the mock matcher approves every selfie.
	// For development only.
	FaceVerificationAutoMock = "auto_mock"
	// FaceVerificationManual: an admin decides from the dashboard.
	FaceVerificationManual = "manual"
)

// FaceVerificationModes lists the allowed face_verification_mode values.
var FaceVerificationModes = []string{FaceVerificationAutoONNX, FaceVerificationAutoMock, FaceVerificationManual}

// faceMatchThreshold is the ArcFace cosine similarity above which two faces
// are taken to be the same person. Typical values are 0.45-0.50; images are
// only center-cropped (no landmark alignment), so the lower end is used.
const faceMatchThreshold = 0.45

// verificationMedia is what verification needs from the media service.
type verificationMedia interface {
	Attach(ctx context.Context, mediaID uuid.UUID, ownerID uuid.UUID, purpose entities.MediaPurpose) (*entities.Media, error)
	Open(ctx context.Context, media *entities.Media) (io.ReadCloser, error)
	DeleteObject(ctx context.Context, media *entities.Media)
}

// verificationNotifier tells users about decisions made by an admin.
type verificationNotifier interface {
	TriggerVerificationNotification(ctx context.Context, payload VerificationNotificationPayload) error
}

// VerificationService handles face verification (KYC) for both sides: users
// submit a selfie from the app, and admins review requests in manual mode.
type VerificationService struct {
	users    repository.UserRepository
	requests repository.VerificationRepository
	media    verificationMedia
	engines  faceverify.Engines
	redis    *redis.Client
	config   ConfigService
	notify   verificationNotifier // nil when background jobs are not configured
	now      func() time.Time
}

func NewVerificationService(
	users repository.UserRepository,
	requests repository.VerificationRepository,
	media verificationMedia,
	engines faceverify.Engines,
	redis *redis.Client,
	config ConfigService,
	notify verificationNotifier,
) *VerificationService {
	return &VerificationService{
		users:    users,
		requests: requests,
		media:    media,
		engines:  engines,
		redis:    redis,
		config:   config,
		notify:   notify,
		now:      time.Now,
	}
}

// Mode reports who decides new requests: auto (a face matcher) or manual (an
// admin). It is what the app and the dashboard show.
func (s *VerificationService) Mode() entities.VerificationMode {
	mode, _ := s.setting()
	return mode
}

// setting reads face_verification_mode: who decides and, for auto, which
// engine. "auto" is the value used before engines were named in the config
// and means ONNX. A missing or unknown value falls back to manual, so a typo
// never approves selfies automatically.
func (s *VerificationService) setting() (entities.VerificationMode, faceverify.Engine) {
	if s.config == nil {
		return entities.VerificationModeManual, ""
	}
	raw := strings.ToLower(strings.Trim(strings.TrimSpace(s.config.GetString(ConfigFaceVerificationMode, FaceVerificationManual)), `"`))
	switch raw {
	case FaceVerificationAutoONNX, "auto":
		return entities.VerificationModeAuto, faceverify.EngineONNX
	case FaceVerificationAutoMock:
		return entities.VerificationModeAuto, faceverify.EngineMock
	case FaceVerificationManual:
		return entities.VerificationModeManual, ""
	default:
		log.Printf("[verification] unknown %s %q, using manual", ConfigFaceVerificationMode, raw)
		return entities.VerificationModeManual, ""
	}
}

// Submit records a verification request for the selfie the user uploaded
// through the media flow (purpose verification_selfie). In automatic mode it
// is decided immediately; in manual mode it waits for an admin.
func (s *VerificationService) Submit(ctx context.Context, userID, selfieMediaID uuid.UUID) (*entities.VerificationRequest, error) {
	user, err := s.users.GetWithRelations(userID)
	if err != nil {
		return nil, fmt.Errorf("user not found: %w", err)
	}
	if user.VerifiedAt != nil {
		return nil, ErrAlreadyVerified
	}
	mainPhoto := user.GetMainPhotoProfile()
	if mainPhoto == nil || mainPhoto.Media == nil {
		return nil, ErrNoProfilePhoto
	}

	pending, err := s.requests.HasPending(ctx, userID)
	if err != nil {
		return nil, err
	}
	if pending {
		return nil, ErrVerificationPending
	}

	// Resolve the face matcher before counting the attempt, so a missing ONNX
	// model does not use up the user's daily attempts.
	mode, engine := s.setting()
	var matcher faceverify.Provider
	if mode == entities.VerificationModeAuto {
		matcher, err = s.engines.Get(engine)
		if err != nil {
			log.Printf("[verification] user %s: face matcher %q unavailable: %v", userID, engine, err)
			return nil, ErrFaceVerificationFailed
		}
	}

	if err := s.checkDailyLimit(ctx, userID); err != nil {
		return nil, err
	}

	selfie, err := s.media.Attach(ctx, selfieMediaID, userID, entities.MediaPurposeVerificationSelfie)
	if err != nil {
		return nil, err
	}

	req := &entities.VerificationRequest{
		UserID:        userID,
		SelfieMediaID: &selfie.ID,
		Mode:          mode,
		Status:        entities.VerificationStatusPending,
	}
	req.ID = uuid.New()

	if req.Mode == entities.VerificationModeManual {
		if err := s.requests.Create(ctx, req); err != nil {
			return nil, err
		}
		return req, nil
	}

	score, err := s.compare(ctx, matcher, mainPhoto.Media, selfie)
	if err != nil {
		log.Printf("[verification] user %s: face matcher %q failed: %v", userID, engine, err)
		return nil, ErrFaceVerificationFailed
	}
	now := s.now()
	req.Score = &score
	req.ReviewedAt = &now
	if score > faceMatchThreshold {
		req.Status = entities.VerificationStatusApproved
	} else {
		req.Status = entities.VerificationStatusRejected
		req.ReviewNote = "The selfie did not match your main profile photo."
	}
	if err := s.requests.RecordAutomatic(ctx, req); err != nil {
		return nil, err
	}
	return req, nil
}

// Latest returns the user's most recent request, or nil when there is none.
func (s *VerificationService) Latest(ctx context.Context, userID uuid.UUID) (*entities.VerificationRequest, error) {
	return s.requests.Latest(ctx, userID)
}

// List returns requests for the admin queue.
func (s *VerificationService) List(ctx context.Context, filter repository.VerificationFilter) ([]entities.VerificationRequest, int64, error) {
	return s.requests.List(ctx, filter)
}

// Get returns one request with everything a reviewer needs.
func (s *VerificationService) Get(ctx context.Context, id uuid.UUID) (*entities.VerificationRequest, error) {
	req, err := s.requests.GetByID(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrVerificationNotFound
	}
	return req, err
}

// Approve marks a pending request approved and the user verified.
func (s *VerificationService) Approve(ctx context.Context, id, adminID uuid.UUID) (*entities.VerificationRequest, error) {
	return s.decide(ctx, id, adminID, entities.VerificationStatusApproved, "")
}

// Reject marks a pending request rejected. The note is shown to the user.
func (s *VerificationService) Reject(ctx context.Context, id, adminID uuid.UUID, note string) (*entities.VerificationRequest, error) {
	note = strings.TrimSpace(note)
	if note == "" {
		return nil, fmt.Errorf("%w: a reason is required to reject a request", ErrInvalidVerification)
	}
	return s.decide(ctx, id, adminID, entities.VerificationStatusRejected, note)
}

func (s *VerificationService) decide(ctx context.Context, id, adminID uuid.UUID, status entities.VerificationStatus, note string) (*entities.VerificationRequest, error) {
	if _, err := s.Get(ctx, id); err != nil {
		return nil, err
	}
	decided, err := s.requests.Decide(ctx, id, status, &adminID, note, s.now())
	if err != nil {
		return nil, err
	}
	if !decided {
		return nil, ErrVerificationNotPending
	}

	req, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	s.notifyDecision(ctx, req)
	return req, nil
}

// DeleteSelfie deletes the selfie of a decided request, which is biometric
// data, when an admin chooses to. The request stays as the audit trail.
func (s *VerificationService) DeleteSelfie(ctx context.Context, id, adminID uuid.UUID) (*entities.VerificationRequest, error) {
	media, err := s.requests.DeleteSelfie(ctx, id, &adminID, s.now())
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return nil, ErrVerificationNotFound
	case errors.Is(err, repository.ErrVerificationSelfieNotDecided):
		return nil, ErrVerificationSelfiePending
	case errors.Is(err, repository.ErrVerificationSelfieGone):
		return nil, ErrVerificationSelfieDeleted
	case err != nil:
		return nil, err
	}
	// The row is gone; the stored file goes after the commit.
	s.media.DeleteObject(ctx, media)
	return s.Get(ctx, id)
}

// notifyDecision pushes the outcome of a review to the user's devices. Only
// manual decisions need it: in automatic mode the user sees the result on
// screen. A failure to enqueue is logged; the decision stands either way.
func (s *VerificationService) notifyDecision(ctx context.Context, req *entities.VerificationRequest) {
	if s.notify == nil || isNilInterface(s.notify) {
		return
	}
	err := s.notify.TriggerVerificationNotification(ctx, VerificationNotificationPayload{
		RequestID:  req.ID,
		UserID:     req.UserID,
		Status:     string(req.Status),
		ReviewNote: req.ReviewNote,
	})
	if err != nil {
		log.Printf("[Verification] failed to queue the decision notification for request %s: %v", req.ID, err)
	}
}

// isNilInterface reports a typed nil stored in an interface.
func isNilInterface(v any) bool {
	rv := reflect.ValueOf(v)
	return rv.Kind() == reflect.Pointer && rv.IsNil()
}

func (s *VerificationService) compare(ctx context.Context, matcher faceverify.Provider, profile, selfie *entities.Media) (float64, error) {
	profileBytes, err := s.read(ctx, profile)
	if err != nil {
		return 0, fmt.Errorf("failed to read profile photo: %w", err)
	}
	selfieBytes, err := s.read(ctx, selfie)
	if err != nil {
		return 0, fmt.Errorf("failed to read selfie: %w", err)
	}
	score, err := matcher.CompareFaces(ctx, profileBytes, selfieBytes)
	if err != nil {
		return 0, fmt.Errorf("comparison error: %w", err)
	}
	return score, nil
}

func (s *VerificationService) read(ctx context.Context, media *entities.Media) ([]byte, error) {
	body, err := s.media.Open(ctx, media)
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	return io.ReadAll(body)
}

// checkDailyLimit caps submissions per user per day.
func (s *VerificationService) checkDailyLimit(ctx context.Context, userID uuid.UUID) error {
	if s.redis == nil || s.config == nil {
		return nil
	}
	key := fmt.Sprintf("verify_face_limit:%s:%s", userID, s.now().Format("2006-01-02"))
	limit := int64(s.config.GetInt("max_limit_face_verification_per_day", 5))

	count, err := s.redis.Incr(ctx, key).Result()
	if err != nil {
		return fmt.Errorf("failed to check rate limit: %w", err)
	}
	if count == 1 {
		s.redis.Expire(ctx, key, 24*time.Hour)
	}
	if count > limit {
		return fmt.Errorf("%w (max %d/day), please try again tomorrow", ErrFaceVerificationLimitExceeded, limit)
	}
	return nil
}
