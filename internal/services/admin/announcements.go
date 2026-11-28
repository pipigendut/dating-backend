package adminsvc

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
)

var (
	AnnouncementFrequencies = []string{
		string(entities.AnnouncementOnce), string(entities.AnnouncementDaily), string(entities.AnnouncementEveryOpen),
	}
	AnnouncementAudiences = []string{
		string(entities.AnnouncementAll), string(entities.AnnouncementFree),
		string(entities.AnnouncementPremium), string(entities.AnnouncementNewUsers),
	}
	// AnnouncementAppTargets are the in-app destinations the app knows how
	// to open. {id} stands for an ID.
	AnnouncementAppTargets = []string{
		"app://events", "app://event/{id}", "app://plans", "app://likes", "app://redeem", "app://profile",
	}
)

const (
	maxAnnouncementTitle  = 80
	maxAnnouncementBody   = 500
	maxAnnouncementLabel  = 30
	maxAnnouncementTarget = 2000
)

// AnnouncementService lets admins write the announcements the app shows
// (services.AnnouncementService).
type AnnouncementService struct {
	announcements repository.AnnouncementRepository
	media         mediaStore
	auditor       *Auditor
	now           func() time.Time
}

func NewAnnouncementService(announcements repository.AnnouncementRepository, media mediaStore, auditor *Auditor) *AnnouncementService {
	return &AnnouncementService{announcements: announcements, media: media, auditor: auditor, now: time.Now}
}

// AnnouncementStatus is where an announcement stands, for display.
type AnnouncementStatus string

const (
	AnnouncementPaused    AnnouncementStatus = "paused"
	AnnouncementScheduled AnnouncementStatus = "scheduled"
	AnnouncementRunning   AnnouncementStatus = "running"
	AnnouncementEnded     AnnouncementStatus = "ended"
)

func announcementStatus(a *entities.Announcement, now time.Time) AnnouncementStatus {
	switch {
	case !a.IsActive:
		return AnnouncementPaused
	case a.StartsAt != nil && now.Before(*a.StartsAt):
		return AnnouncementScheduled
	case a.EndsAt != nil && !now.Before(*a.EndsAt):
		return AnnouncementEnded
	}
	return AnnouncementRunning
}

// AnnouncementDetail is an announcement with its status and how many users
// have seen it.
type AnnouncementDetail struct {
	*entities.Announcement
	Status    AnnouncementStatus
	ViewCount int64
	// ImageURL is the URL of the uploaded image, if any.
	ImageURL string
}

// SaveAnnouncementInput is an announcement as written in the dashboard. An
// empty Frequency is once, an empty Audience all. CTALabel and CTATarget are
// both given or both empty.
type SaveAnnouncementInput struct {
	Title     string
	Body      string
	MediaID   *uuid.UUID
	CTALabel  string
	CTATarget string
	StartsAt  *time.Time
	EndsAt    *time.Time
	Frequency entities.AnnouncementFrequency
	Audience  entities.AnnouncementAudience
	Priority  int
	IsActive  bool
}

func validateAnnouncement(in *SaveAnnouncementInput) error {
	in.Title = strings.TrimSpace(in.Title)
	in.Body = strings.TrimSpace(in.Body)
	in.CTALabel = strings.TrimSpace(in.CTALabel)
	in.CTATarget = strings.TrimSpace(in.CTATarget)
	in.Frequency = entities.AnnouncementFrequency(strings.ToLower(strings.TrimSpace(string(in.Frequency))))
	in.Audience = entities.AnnouncementAudience(strings.ToLower(strings.TrimSpace(string(in.Audience))))
	if in.Frequency == "" {
		in.Frequency = entities.AnnouncementOnce
	}
	if in.Audience == "" {
		in.Audience = entities.AnnouncementAll
	}
	switch {
	case in.Title == "" || utf8.RuneCountInString(in.Title) > maxAnnouncementTitle:
		return fmt.Errorf("%w: title is required (at most %d characters)", ErrValidation, maxAnnouncementTitle)
	case utf8.RuneCountInString(in.Body) > maxAnnouncementBody:
		return fmt.Errorf("%w: body must be at most %d characters", ErrValidation, maxAnnouncementBody)
	case (in.CTALabel == "") != (in.CTATarget == ""):
		return fmt.Errorf("%w: a button needs both cta_label and cta_target", ErrValidation)
	case utf8.RuneCountInString(in.CTALabel) > maxAnnouncementLabel:
		return fmt.Errorf("%w: cta_label must be at most %d characters", ErrValidation, maxAnnouncementLabel)
	case in.CTATarget != "" && !validCTATarget(in.CTATarget):
		return fmt.Errorf("%w: cta_target must be one of %v or an https:// URL", ErrValidation, AnnouncementAppTargets)
	case in.StartsAt != nil && in.EndsAt != nil && !in.StartsAt.Before(*in.EndsAt):
		return fmt.Errorf("%w: the announcement must end after it starts", ErrValidation)
	case !contains(AnnouncementFrequencies, string(in.Frequency)):
		return fmt.Errorf("%w: frequency must be one of %v", ErrValidation, AnnouncementFrequencies)
	case !contains(AnnouncementAudiences, string(in.Audience)):
		return fmt.Errorf("%w: audience must be one of %v", ErrValidation, AnnouncementAudiences)
	}
	return nil
}

const appEventTargetPrefix = "app://event/"

// validCTATarget accepts the app's destinations and https:// URLs.
func validCTATarget(target string) bool {
	if len(target) > maxAnnouncementTarget {
		return false
	}
	if id, ok := strings.CutPrefix(target, appEventTargetPrefix); ok {
		parsed, err := uuid.Parse(id)
		return err == nil && parsed.String() == id
	}
	if strings.HasPrefix(target, "app://") {
		return contains(AnnouncementAppTargets, target) && !strings.Contains(target, "{")
	}
	u, err := url.Parse(target)
	return err == nil && u.Scheme == "https" && u.Host != ""
}

func (s *AnnouncementService) detail(a *entities.Announcement, views int64) AnnouncementDetail {
	d := AnnouncementDetail{Announcement: a, Status: announcementStatus(a, s.now()), ViewCount: views}
	if a.Media != nil {
		d.ImageURL = s.media.MediaURL(a.Media)
	}
	return d
}

func (s *AnnouncementService) List(ctx context.Context, page repository.Page) ([]AnnouncementDetail, int64, error) {
	rows, total, err := s.announcements.List(ctx, page)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, a := range rows {
		ids = append(ids, a.ID)
	}
	views, err := s.announcements.ViewCounts(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	out := make([]AnnouncementDetail, 0, len(rows))
	for i := range rows {
		out = append(out, s.detail(&rows[i], views[rows[i].ID]))
	}
	return out, total, nil
}

func (s *AnnouncementService) Get(ctx context.Context, id uuid.UUID) (*AnnouncementDetail, error) {
	a, err := s.announcements.Get(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: announcement", ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	views, err := s.announcements.ViewCounts(ctx, []uuid.UUID{id})
	if err != nil {
		return nil, err
	}
	d := s.detail(a, views[id])
	return &d, nil
}

func (s *AnnouncementService) Create(ctx context.Context, actor Actor, in SaveAnnouncementInput) (*AnnouncementDetail, error) {
	if err := validateAnnouncement(&in); err != nil {
		return nil, err
	}
	a := &entities.Announcement{}
	a.ID = uuid.New()
	if err := s.attachImage(ctx, a, in.MediaID); err != nil {
		return nil, err
	}
	applyAnnouncement(a, in)
	if err := s.announcements.Create(ctx, a); err != nil {
		return nil, err
	}
	s.auditor.Record(ctx, actor, ActionAnnouncementCreate, "announcement", a.ID.String(), announcementDetails(a))
	return s.Get(ctx, a.ID)
}

func (s *AnnouncementService) Update(ctx context.Context, actor Actor, id uuid.UUID, in SaveAnnouncementInput) (*AnnouncementDetail, error) {
	if err := validateAnnouncement(&in); err != nil {
		return nil, err
	}
	a, err := s.announcements.Get(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: announcement", ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	previous := a.Media
	if err := s.attachImage(ctx, a, in.MediaID); err != nil {
		return nil, err
	}
	applyAnnouncement(a, in)
	a.UpdatedAt = s.now()
	if err := s.announcements.Update(ctx, a); err != nil {
		return nil, err
	}
	// A replaced or removed image is no longer used anywhere.
	if previous != nil && (a.MediaID == nil || *a.MediaID != previous.ID) {
		_ = s.media.Delete(ctx, previous)
	}
	s.auditor.Record(ctx, actor, ActionAnnouncementUpdate, "announcement", id.String(), announcementDetails(a))
	return s.Get(ctx, id)
}

// Delete removes an announcement, who saw it, and its uploaded image.
func (s *AnnouncementService) Delete(ctx context.Context, actor Actor, id uuid.UUID) error {
	a, err := s.announcements.Get(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("%w: announcement", ErrNotFound)
	}
	if err != nil {
		return err
	}
	if err := s.announcements.Delete(ctx, id); err != nil {
		return err
	}
	if a.Media != nil {
		_ = s.media.Delete(ctx, a.Media)
	}
	s.auditor.Record(ctx, actor, ActionAnnouncementDelete, "announcement", id.String(), map[string]any{"title": a.Title})
	return nil
}

// attachImage sets the announcement's image to mediaID, an upload for
// announcements.
func (s *AnnouncementService) attachImage(ctx context.Context, a *entities.Announcement, mediaID *uuid.UUID) error {
	if mediaID == nil {
		a.MediaID = nil
		return nil
	}
	if a.MediaID != nil && *a.MediaID == *mediaID {
		return nil
	}
	m, err := s.media.AttachForAdmin(ctx, *mediaID, entities.MediaPurposeAnnouncementImage)
	if err != nil {
		return err
	}
	a.MediaID = &m.ID
	return nil
}

func applyAnnouncement(a *entities.Announcement, in SaveAnnouncementInput) {
	a.Title, a.Body = in.Title, in.Body
	a.CTALabel, a.CTATarget = nil, nil
	if in.CTALabel != "" {
		label, target := in.CTALabel, in.CTATarget
		a.CTALabel, a.CTATarget = &label, &target
	}
	a.StartsAt, a.EndsAt = in.StartsAt, in.EndsAt
	a.Frequency, a.Audience = in.Frequency, in.Audience
	a.Priority, a.IsActive = in.Priority, in.IsActive
}

func announcementDetails(a *entities.Announcement) map[string]any {
	return map[string]any{
		"title": a.Title, "media_id": a.MediaID, "cta_label": a.CTALabel, "cta_target": a.CTATarget,
		"starts_at": a.StartsAt, "ends_at": a.EndsAt, "frequency": a.Frequency, "audience": a.Audience,
		"priority": a.Priority, "is_active": a.IsActive,
	}
}
