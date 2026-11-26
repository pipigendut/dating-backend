package adminsvc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/ratelimit"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/services"
	"gorm.io/gorm"
)

// ---- verifications ---------------------------------------------------------

// VerificationService wraps the shared verification logic with the audit log.
type VerificationService struct {
	verifications *services.VerificationService
	auditor       *Auditor
}

func NewVerificationService(verifications *services.VerificationService, auditor *Auditor) *VerificationService {
	return &VerificationService{verifications: verifications, auditor: auditor}
}

func (s *VerificationService) Mode() entities.VerificationMode { return s.verifications.Mode() }

func (s *VerificationService) List(ctx context.Context, f repository.VerificationFilter) ([]entities.VerificationRequest, int64, error) {
	return s.verifications.List(ctx, f)
}

func (s *VerificationService) Get(ctx context.Context, id uuid.UUID) (*entities.VerificationRequest, error) {
	return s.verifications.Get(ctx, id)
}

func (s *VerificationService) Approve(ctx context.Context, actor Actor, id uuid.UUID) (*entities.VerificationRequest, error) {
	req, err := s.verifications.Approve(ctx, id, *actor.adminID())
	if err != nil {
		return nil, err
	}
	s.auditor.Record(ctx, actor, ActionVerificationApprove, "verification", id.String(), map[string]any{"user_id": req.UserID})
	return req, nil
}

func (s *VerificationService) Reject(ctx context.Context, actor Actor, id uuid.UUID, note string) (*entities.VerificationRequest, error) {
	req, err := s.verifications.Reject(ctx, id, *actor.adminID(), note)
	if err != nil {
		return nil, err
	}
	s.auditor.Record(ctx, actor, ActionVerificationReject, "verification", id.String(), map[string]any{"user_id": req.UserID, "note": note})
	return req, nil
}

// DeleteSelfie deletes the selfie of a decided request.
func (s *VerificationService) DeleteSelfie(ctx context.Context, actor Actor, id uuid.UUID) (*entities.VerificationRequest, error) {
	req, err := s.verifications.DeleteSelfie(ctx, id, *actor.adminID())
	if err != nil {
		return nil, err
	}
	s.auditor.Record(ctx, actor, ActionVerificationSelfieDelete, "verification", id.String(), map[string]any{"user_id": req.UserID})
	return req, nil
}

// ---- media moderation ------------------------------------------------------

type mediaStore interface {
	Get(ctx context.Context, id uuid.UUID) (*entities.Media, error)
	Delete(ctx context.Context, media *entities.Media) error
	MediaURL(media *entities.Media) string
	CreateAdminUpload(ctx context.Context, in services.CreateUploadInput) (*services.UploadTicket, error)
	CompleteAdminUpload(ctx context.Context, mediaID uuid.UUID, meta services.MediaMeta) (*entities.Media, error)
	AttachForAdmin(ctx context.Context, mediaID uuid.UUID, purpose entities.MediaPurpose) (*entities.Media, error)
}

// MediaService lets admins browse and remove uploaded files.
type MediaService struct {
	backoffice repository.BackofficeRepository
	media      mediaStore
	auditor    *Auditor
}

func NewMediaService(backoffice repository.BackofficeRepository, media mediaStore, auditor *Auditor) *MediaService {
	return &MediaService{backoffice: backoffice, media: media, auditor: auditor}
}

func (s *MediaService) List(ctx context.Context, f repository.MediaFilter) ([]entities.Media, int64, error) {
	return s.backoffice.ListMedia(ctx, f)
}

func (s *MediaService) URL(m *entities.Media) string { return s.media.MediaURL(m) }

// Delete removes a file and every reference to it: a profile photo disappears
// from the profile, a chat attachment shows as unavailable, an ad loses its image.
func (s *MediaService) Delete(ctx context.Context, actor Actor, id uuid.UUID) error {
	m, err := s.media.Get(ctx, id)
	if errors.Is(err, services.ErrMediaNotFound) {
		return fmt.Errorf("%w: media", ErrNotFound)
	}
	if err != nil {
		return err
	}
	if m.Purpose == entities.MediaPurposeVerificationSelfie {
		// Selfies are the evidence of a verification decision.
		return fmt.Errorf("%w: delete a verification selfie from its request under Verifications", ErrForbidden)
	}
	if err := s.backoffice.DetachMedia(ctx, id); err != nil {
		return err
	}
	if err := s.media.Delete(ctx, m); err != nil {
		return err
	}
	s.auditor.Record(ctx, actor, ActionMediaDelete, "media", id.String(), map[string]any{
		"purpose": m.Purpose, "owner_id": m.OwnerID, "object_key": m.ObjectKey,
	})
	return nil
}

// CreateUpload starts an upload of an admin-only file (an ad image).
func (s *MediaService) CreateUpload(ctx context.Context, in services.CreateUploadInput) (*services.UploadTicket, error) {
	return s.media.CreateAdminUpload(ctx, in)
}

func (s *MediaService) CompleteUpload(ctx context.Context, id uuid.UUID, meta services.MediaMeta) (*entities.Media, error) {
	return s.media.CompleteAdminUpload(ctx, id, meta)
}

// ---- app configs -----------------------------------------------------------

// ConfigEntry is one app config for the dashboard.
type ConfigEntry struct {
	Key         string          `json:"key"`
	Value       json.RawMessage `json:"value" swaggertype:"object"`
	Description string          `json:"description"`
	// Options lists the allowed values when there is a fixed set.
	Options []string `json:"options,omitempty"`
}

// configSpec documents known keys and restricts some of their values.
type configSpec struct {
	description string
	options     []string
	kind        string // "int", "number", "bool", "string", "json"
}

var configSpecs = map[string]configSpec{
	services.ConfigFaceVerificationMode:   {"Who decides face verification requests: the ONNX face matcher (auto_onnx), the mock matcher that approves everyone, for development only (auto_mock), or an admin (manual)", services.FaceVerificationModes, "string"},
	"max_limit_face_verification_per_day": {"Verification attempts a user may make per day", nil, "int"},
	"max_limit_likes_free":                {"Likes a user may send within like_limit_window_minutes when their plan has no unlimited_likes (passes are not limited; crushes do not count)", nil, "int"},
	"like_limit_window_minutes":           {"The window of max_limit_likes_free, rolling: 60 = per hour, 1440 = per day, 10080 = per week", nil, "int"},
	"like_expiry_hours":                   {"Hours before an unanswered like expires", nil, "int"},
	"boost_duration_minutes":              {"How long a boost lasts", nil, "int"},
	"pass_recycle_minutes":                {"Minutes before a passed profile can be shown again", nil, "int"},
	"incoming_like_delay_free":            {"Minutes before a free user sees a like (in Likes You, the count and the notification); crushes show at once", nil, "int"},
	"incoming_like_delay_premium":         {"Minutes before a premium user sees a like; crushes show at once", nil, "int"},
	"swipe_impression_cooldown_free":      {"Minutes before a free user sees the same profile again", nil, "int"},
	"swipe_impression_cooldown_premium":   {"Minutes before a premium user sees the same profile again", nil, "int"},
	"swipe_impression_cooldown_boost":     {"Minutes before a boosted profile is shown again", nil, "int"},
	"premium_score":                       {"Ranking bonus for premium users", nil, "number"},
	"boost_score":                         {"Ranking bonus for boosted profiles", nil, "number"},
	"crush_score_bonus":                   {"Ranking bonus in your deck for someone who sent you a crush, so you see them early", nil, "number"},
	"score_weight":                        {"Weight of the ranking score in the deck order (0-1)", nil, "number"},
	"random_weight":                       {"Weight of randomness in the deck order (0-1)", nil, "number"},
	"register_promotion":                  {"Give new users the registration promotion", nil, "bool"},
	ratelimit.ConfigKey:                   {"Rate limit overrides by scope; scopes not listed keep their default. Edit them under Rate limits.", nil, "json"},
}

type configStore interface {
	LoadConfigs(ctx context.Context) error
	Set(ctx context.Context, key, value string) error
	ResetDB(ctx context.Context) error
	GetAllCached(ctx context.Context) map[string]string
	Changed(ctx context.Context)
}

// rateLimitCatalog lists the app's rate limits and their current values.
type rateLimitCatalog interface {
	List() []ratelimit.Info
	Known(scope string) bool
}

// ConfigService edits app configs. Values are JSON, as stored.
type ConfigService struct {
	configs configStore
	reseed  func() error
	auditor *Auditor
	limits  rateLimitCatalog // nil: rate limits are not checked by scope
}

// WithRateLimits lets the service list rate limits and check rate_limits
// overrides against the declared scopes.
func (s *ConfigService) WithRateLimits(limits rateLimitCatalog) *ConfigService {
	s.limits = limits
	return s
}

// RateLimits returns every rate limit with its default and current value.
func (s *ConfigService) RateLimits(ctx context.Context) []ratelimit.Info {
	if s.limits == nil {
		return []ratelimit.Info{}
	}
	return s.limits.List()
}

func NewConfigService(configs configStore, reseed func() error, auditor *Auditor) *ConfigService {
	return &ConfigService{configs: configs, reseed: reseed, auditor: auditor}
}

func (s *ConfigService) List(ctx context.Context) ([]ConfigEntry, error) {
	if err := s.configs.LoadConfigs(ctx); err != nil {
		return nil, err
	}
	all := s.configs.GetAllCached(ctx)
	entries := make([]ConfigEntry, 0, len(all))
	for key, value := range all {
		spec := configSpecs[key]
		raw := json.RawMessage(value)
		if !json.Valid(raw) {
			// Stored values should be JSON; show anything else as a string.
			raw, _ = json.Marshal(value)
		}
		entries = append(entries, ConfigEntry{Key: key, Value: raw, Description: spec.description, Options: spec.options})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Key < entries[j].Key })
	return entries, nil
}

// Update sets one existing key. The value must be JSON and fit the key's type.
func (s *ConfigService) Update(ctx context.Context, actor Actor, key string, value json.RawMessage) error {
	all := s.configs.GetAllCached(ctx)
	old, exists := all[key]
	if !exists {
		return fmt.Errorf("%w: config %q", ErrNotFound, key)
	}
	if err := validateConfigValue(key, value); err != nil {
		return err
	}
	if key == ratelimit.ConfigKey {
		var known func(string) bool
		if s.limits != nil {
			known = s.limits.Known
		}
		if _, err := ratelimit.ParseOverrides(string(value), known); err != nil {
			return fmt.Errorf("%w: %s: %v", ErrValidation, key, err)
		}
	}
	if err := s.configs.Set(ctx, key, string(value)); err != nil {
		return err
	}
	s.auditor.Record(ctx, actor, ActionConfigUpdate, "config", key, map[string]any{"from": json.RawMessage(old), "to": value})
	return nil
}

// Reload rereads configs from the database on this instance.
func (s *ConfigService) Reload(ctx context.Context, actor Actor) error {
	if err := s.configs.LoadConfigs(ctx); err != nil {
		return err
	}
	s.configs.Changed(ctx) // reload on every instance
	s.auditor.Record(ctx, actor, ActionConfigReload, "config", "", nil)
	return nil
}

// Reset restores every config to the defaults in the seeder.
func (s *ConfigService) Reset(ctx context.Context, actor Actor) error {
	if err := s.configs.ResetDB(ctx); err != nil {
		return err
	}
	if err := s.reseed(); err != nil {
		return err
	}
	if err := s.configs.LoadConfigs(ctx); err != nil {
		return err
	}
	s.configs.Changed(ctx)
	s.auditor.Record(ctx, actor, ActionConfigReset, "config", "", nil)
	return nil
}

func validateConfigValue(key string, value json.RawMessage) error {
	if !json.Valid(value) {
		return fmt.Errorf("%w: value must be valid JSON", ErrValidation)
	}
	spec, known := configSpecs[key]
	if !known {
		return nil
	}
	var decoded any
	_ = json.Unmarshal(value, &decoded)
	switch spec.kind {
	case "int":
		n, ok := decoded.(float64)
		if !ok || n != float64(int64(n)) || n < 0 {
			return fmt.Errorf("%w: %s must be a whole number of 0 or more", ErrValidation, key)
		}
	case "number":
		if _, ok := decoded.(float64); !ok {
			return fmt.Errorf("%w: %s must be a number", ErrValidation, key)
		}
	case "bool":
		if _, ok := decoded.(bool); !ok {
			return fmt.Errorf("%w: %s must be true or false", ErrValidation, key)
		}
	case "string":
		str, ok := decoded.(string)
		if !ok {
			return fmt.Errorf("%w: %s must be a string", ErrValidation, key)
		}
		if len(spec.options) > 0 {
			valid := false
			for _, o := range spec.options {
				valid = valid || o == str
			}
			if !valid {
				return fmt.Errorf("%w: %s must be one of %s", ErrValidation, key, strings.Join(spec.options, ", "))
			}
		}
	}
	return nil
}

// ---- catalog: plans and packages -------------------------------------------

type PriceInput struct {
	DurationType string
	Price        float64
	Currency     string
	ExternalSlug string
}

type FeatureInput struct {
	FeatureKey   string
	DisplayTitle string
	Category     string
	Icon         string
	IsConsumable bool
	Amount       int
	IsActive     bool
}

type SavePlanInput struct {
	Name     string
	IsActive bool
	Prices   []PriceInput
	Features []FeatureInput
}

type SavePackageInput struct {
	Name     string
	ItemType string
	Amount   int
	Price    float64
	IsActive bool
}

// DurationTypes are the billing periods a plan price can have.
var DurationTypes = []string{"weekly", "monthly", "quarterly", "yearly"}

// CatalogService manages subscription plans and consumable packages.
type CatalogService struct {
	catalog    repository.CatalogRepository
	backoffice repository.BackofficeRepository
	auditor    *Auditor
}

func NewCatalogService(catalog repository.CatalogRepository, backoffice repository.BackofficeRepository, auditor *Auditor) *CatalogService {
	return &CatalogService{catalog: catalog, backoffice: backoffice, auditor: auditor}
}

func (s *CatalogService) ListPlans(ctx context.Context) ([]entities.SubscriptionPlan, error) {
	return s.catalog.ListPlans(ctx)
}

func (s *CatalogService) GetPlan(ctx context.Context, id uuid.UUID) (*entities.SubscriptionPlan, error) {
	plan, err := s.catalog.GetPlan(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: plan", ErrNotFound)
	}
	return plan, err
}

func (s *CatalogService) CreatePlan(ctx context.Context, actor Actor, in SavePlanInput) (*entities.SubscriptionPlan, error) {
	plan := &entities.SubscriptionPlan{}
	plan.ID = uuid.New()
	return s.savePlan(ctx, actor, plan, in)
}

func (s *CatalogService) UpdatePlan(ctx context.Context, actor Actor, id uuid.UUID, in SavePlanInput) (*entities.SubscriptionPlan, error) {
	plan, err := s.GetPlan(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.savePlan(ctx, actor, plan, in)
}

func (s *CatalogService) savePlan(ctx context.Context, actor Actor, plan *entities.SubscriptionPlan, in SavePlanInput) (*entities.SubscriptionPlan, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, fmt.Errorf("%w: name is required", ErrValidation)
	}
	plan.Name = name
	plan.IsActive = in.IsActive

	plan.Prices = plan.Prices[:0]
	seenDuration := map[string]bool{}
	for _, p := range in.Prices {
		duration := strings.ToLower(strings.TrimSpace(p.DurationType))
		if !contains(DurationTypes, duration) {
			return nil, fmt.Errorf("%w: duration_type must be one of %v", ErrValidation, DurationTypes)
		}
		if seenDuration[duration] {
			return nil, fmt.Errorf("%w: only one %s price per plan", ErrValidation, duration)
		}
		seenDuration[duration] = true
		if p.Price < 0 {
			return nil, fmt.Errorf("%w: price cannot be negative", ErrValidation)
		}
		currency := strings.ToUpper(strings.TrimSpace(p.Currency))
		if currency == "" {
			currency = "USD"
		}
		slug := strings.TrimSpace(p.ExternalSlug)
		if slug == "" {
			return nil, fmt.Errorf("%w: external_slug (the store product ID) is required", ErrValidation)
		}
		plan.Prices = append(plan.Prices, entities.SubscriptionPrice{DurationType: duration, Price: p.Price, Currency: currency, ExternalSlug: slug})
	}

	plan.Features = plan.Features[:0]
	seenFeature := map[string]bool{}
	for _, f := range in.Features {
		key := strings.TrimSpace(f.FeatureKey)
		if key == "" {
			return nil, fmt.Errorf("%w: feature_key is required", ErrValidation)
		}
		if seenFeature[key] {
			return nil, fmt.Errorf("%w: feature %q listed twice", ErrValidation, key)
		}
		seenFeature[key] = true
		category := strings.TrimSpace(f.Category)
		if category == "" {
			category = "General"
		}
		plan.Features = append(plan.Features, entities.SubscriptionPlanFeature{
			FeatureKey: key, DisplayTitle: strings.TrimSpace(f.DisplayTitle), Category: category, Icon: f.Icon,
			IsConsumable: f.IsConsumable, Amount: f.Amount, IsActive: f.IsActive,
		})
	}

	if err := s.catalog.SavePlan(ctx, plan); err != nil {
		if isUniqueViolation(err) {
			return nil, fmt.Errorf("%w: a plan name or store product ID is already used", ErrConflict)
		}
		return nil, err
	}
	s.auditor.Record(ctx, actor, ActionPlanSave, "plan", plan.ID.String(), map[string]any{"name": plan.Name, "is_active": plan.IsActive})
	return s.GetPlan(ctx, plan.ID)
}

func (s *CatalogService) ListPackages(ctx context.Context) ([]entities.ConsumablePackage, error) {
	return s.catalog.ListPackages(ctx)
}

func (s *CatalogService) CreatePackage(ctx context.Context, actor Actor, in SavePackageInput) (*entities.ConsumablePackage, error) {
	pkg := &entities.ConsumablePackage{}
	pkg.ID = uuid.New()
	return s.savePackage(ctx, actor, pkg, in)
}

func (s *CatalogService) UpdatePackage(ctx context.Context, actor Actor, id uuid.UUID, in SavePackageInput) (*entities.ConsumablePackage, error) {
	pkg, err := s.catalog.GetPackage(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: package", ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	return s.savePackage(ctx, actor, pkg, in)
}

func (s *CatalogService) DeletePackage(ctx context.Context, actor Actor, id uuid.UUID) error {
	if _, err := s.catalog.GetPackage(ctx, id); errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("%w: package", ErrNotFound)
	}
	if err := s.catalog.DeletePackage(ctx, id); err != nil {
		return err
	}
	s.auditor.Record(ctx, actor, ActionPackageDelete, "package", id.String(), nil)
	return nil
}

func (s *CatalogService) savePackage(ctx context.Context, actor Actor, pkg *entities.ConsumablePackage, in SavePackageInput) (*entities.ConsumablePackage, error) {
	name := strings.TrimSpace(in.Name)
	itemType := strings.ToLower(strings.TrimSpace(in.ItemType))
	switch {
	case name == "":
		return nil, fmt.Errorf("%w: name is required", ErrValidation)
	case !contains(ConsumableTypes, itemType):
		return nil, fmt.Errorf("%w: item_type must be one of %v", ErrValidation, ConsumableTypes)
	case in.Amount < 1:
		return nil, fmt.Errorf("%w: amount must be at least 1", ErrValidation)
	case in.Price < 0:
		return nil, fmt.Errorf("%w: price cannot be negative", ErrValidation)
	}
	pkg.Name, pkg.ItemType, pkg.Amount, pkg.Price, pkg.IsActive = name, itemType, in.Amount, in.Price, in.IsActive
	if err := s.catalog.SavePackage(ctx, pkg); err != nil {
		return nil, err
	}
	s.auditor.Record(ctx, actor, ActionPackageSave, "package", pkg.ID.String(), map[string]any{"name": name, "item_type": itemType, "amount": in.Amount, "price": in.Price})
	return pkg, nil
}

func (s *CatalogService) ListUserSubscriptions(ctx context.Context, activeOnly bool, page repository.Page) ([]entities.UserSubscription, int64, error) {
	return s.backoffice.ListUserSubscriptions(ctx, activeOnly, page)
}

// ---- advertisements ---------------------------------------------------------

type SaveAdInput struct {
	Source    string
	Placement string
	ImageURL  string
	MediaID   *uuid.UUID
	Link      string
	Sponsor   string
	IsActive  bool
	SortOrder int
}

var (
	AdSources    = []string{"internal", "sponsor", "admob"}
	AdPlacements = []string{"carousel", "card_deck", "popup_modal", "interstitial"}
)

// AdService manages advertisements.
type AdService struct {
	ads     repository.AdvertisementRepository
	media   mediaStore
	auditor *Auditor
}

func NewAdService(ads repository.AdvertisementRepository, media mediaStore, auditor *Auditor) *AdService {
	return &AdService{ads: ads, media: media, auditor: auditor}
}

func (s *AdService) List(ctx context.Context, placement string, page repository.Page) ([]entities.Advertisement, int64, error) {
	return s.ads.List(ctx, placement, page)
}

func (s *AdService) Get(ctx context.Context, id uuid.UUID) (*entities.Advertisement, error) {
	ad, err := s.ads.GetByID(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: advertisement", ErrNotFound)
	}
	return ad, err
}

// ImageURL is the URL the app should show for an ad.
func (s *AdService) ImageURL(ad *entities.Advertisement) string {
	if ad.Media != nil {
		return s.media.MediaURL(ad.Media)
	}
	return ad.ImageURL
}

func (s *AdService) Create(ctx context.Context, actor Actor, in SaveAdInput) (*entities.Advertisement, error) {
	ad := &entities.Advertisement{}
	ad.ID = uuid.New()
	return s.save(ctx, actor, ad, in)
}

func (s *AdService) Update(ctx context.Context, actor Actor, id uuid.UUID, in SaveAdInput) (*entities.Advertisement, error) {
	ad, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.save(ctx, actor, ad, in)
}

func (s *AdService) Delete(ctx context.Context, actor Actor, id uuid.UUID) error {
	ad, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := s.ads.Delete(ctx, id); err != nil {
		return err
	}
	if ad.Media != nil {
		_ = s.media.Delete(ctx, ad.Media)
	}
	s.auditor.Record(ctx, actor, ActionAdDelete, "ad", id.String(), map[string]any{"placement": ad.Placement})
	return nil
}

func (s *AdService) save(ctx context.Context, actor Actor, ad *entities.Advertisement, in SaveAdInput) (*entities.Advertisement, error) {
	source := strings.ToLower(strings.TrimSpace(in.Source))
	placement := strings.ToLower(strings.TrimSpace(in.Placement))
	if !contains(AdSources, source) {
		return nil, fmt.Errorf("%w: source must be one of %v", ErrValidation, AdSources)
	}
	if !contains(AdPlacements, placement) {
		return nil, fmt.Errorf("%w: placement must be one of %v", ErrValidation, AdPlacements)
	}
	imageURL := strings.TrimSpace(in.ImageURL)
	if in.MediaID == nil && imageURL == "" && source != "admob" {
		return nil, fmt.Errorf("%w: upload an image or give an image_url", ErrValidation)
	}
	if imageURL != "" && !strings.HasPrefix(imageURL, "https://") && !strings.HasPrefix(imageURL, "http://") {
		return nil, fmt.Errorf("%w: image_url must be an absolute URL", ErrValidation)
	}

	previousMedia := ad.Media
	if in.MediaID != nil && (ad.MediaID == nil || *ad.MediaID != *in.MediaID) {
		m, err := s.media.AttachForAdmin(ctx, *in.MediaID, entities.MediaPurposeAdvertisement)
		if err != nil {
			return nil, err
		}
		ad.MediaID = &m.ID
	} else if in.MediaID == nil {
		ad.MediaID = nil
	}

	ad.Source, ad.Placement, ad.ImageURL = source, placement, imageURL
	ad.Link, ad.Sponsor = strings.TrimSpace(in.Link), strings.TrimSpace(in.Sponsor)
	ad.IsActive, ad.SortOrder = in.IsActive, in.SortOrder
	if err := s.ads.Save(ctx, ad); err != nil {
		return nil, err
	}
	// An image replaced by another one is no longer used anywhere.
	if previousMedia != nil && (ad.MediaID == nil || *ad.MediaID != previousMedia.ID) {
		_ = s.media.Delete(ctx, previousMedia)
	}
	s.auditor.Record(ctx, actor, ActionAdSave, "ad", ad.ID.String(), map[string]any{"placement": placement, "is_active": ad.IsActive})
	return s.Get(ctx, ad.ID)
}

// ---- overview ----------------------------------------------------------------

// Overview is the dashboard home page.
type Overview struct {
	repository.OverviewStats
	PeriodDays       int                        `json:"period_days"`
	Signups          []repository.SignupsPerDay `json:"signups"`
	VerificationMode entities.VerificationMode  `json:"verification_mode"`
}

type StatsService struct {
	backoffice    repository.BackofficeRepository
	verifications *services.VerificationService
}

func NewStatsService(backoffice repository.BackofficeRepository, verifications *services.VerificationService) *StatsService {
	return &StatsService{backoffice: backoffice, verifications: verifications}
}

func (s *StatsService) Overview(ctx context.Context, days int) (*Overview, error) {
	if days < 1 || days > 365 {
		days = 30
	}
	since := time.Now().AddDate(0, 0, -days)
	stats, err := s.backoffice.Overview(ctx, since)
	if err != nil {
		return nil, err
	}
	signups, err := s.backoffice.SignupsPerDay(ctx, since)
	if err != nil {
		return nil, err
	}
	return &Overview{OverviewStats: stats, PeriodDays: days, Signups: signups, VerificationMode: s.verifications.Mode()}, nil
}

func contains(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

func isUniqueViolation(err error) bool {
	return err != nil && (errors.Is(err, gorm.ErrDuplicatedKey) || strings.Contains(err.Error(), "SQLSTATE 23505"))
}
