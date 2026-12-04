package adminsvc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/appversion"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/pages"
	"github.com/pipigendut/dating-backend/internal/providers/email"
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
// from the profile, a chat attachment shows as unavailable, an announcement loses its image.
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

// CreateUpload starts an upload of an admin-only file (an announcement image, an event cover).
func (s *MediaService) CreateUpload(ctx context.Context, in services.CreateUploadInput) (*services.UploadTicket, error) {
	return s.media.CreateAdminUpload(ctx, in)
}

func (s *MediaService) CompleteUpload(ctx context.Context, id uuid.UUID, meta services.MediaMeta) (*entities.Media, error) {
	return s.media.CompleteAdminUpload(ctx, id, meta)
}

// ---- app configs -----------------------------------------------------------

// ConfigEntry is one app config for the dashboard.
type ConfigEntry struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value" swaggertype:"object"`
	// Kind is how the dashboard edits it; empty for a key without a spec.
	Kind        string `json:"kind" enums:"int,number,bool,string,json,html,text"`
	Description string `json:"description"`
	// Options lists the allowed values when there is a fixed set.
	Options []string `json:"options,omitempty"`
}

// configSpec documents known keys and restricts some of their values.
type configSpec struct {
	description string
	options     []string
	kind        string // "int", "number", "bool", "string", "json", "html", "text"
}

var configSpecs = map[string]configSpec{
	services.ConfigFaceVerificationMode:      {"Who decides face verification requests: the ONNX face matcher (auto_onnx), the mock matcher that approves every selfie (auto_mock), or an admin (manual)", services.FaceVerificationModes, "string"},
	"max_limit_face_verification_per_day":    {"Verification attempts a user may make per day", nil, "int"},
	services.ConfigMaxEmailSignUpCodesPerDay: {"Sign-up verification code emails an address may request per 24 hours (0 = unlimited)", nil, "int"},
	services.ConfigMaxEmailResetCodesPerDay:  {"Password reset code emails an address may request per 24 hours (0 = unlimited)", nil, "int"},
	"max_limit_likes_free":                {"Likes a user may send within like_limit_window_minutes when their plan has no unlimited_likes (passes are not limited; crushes do not count)", nil, "int"},
	"like_limit_window_minutes":           {"The window of max_limit_likes_free, rolling: 60 = per hour, 1440 = per day, 10080 = per week", nil, "int"},
	"like_expiry_hours":                   {"Hours before an unanswered like expires", nil, "int"},
	"event_request_cooldown_minutes":      {"Minutes after an organizer rejects a request to join an event before that person can ask again", nil, "int"},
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
	ratelimit.ConfigKey:                   {"Rate limit overrides by scope; scopes not listed keep their default. Edit them under Rate limits.", nil, "json"},
	// The options are the providers with credentials on the server (see
	// WithEmail); these are every provider the server knows.
	services.ConfigEmailProvider:         {"The provider that sends emails (codes, password resets). Only providers whose API key is set on the server are offered.", email.Codes, "string"},
	services.ConfigEmailFallbackProvider: {"The provider that sends when the main one fails, or none", append([]string{services.EmailFallbackNone}, email.Codes...), "string"},
	// The options are the storage providers configured on the server (see
	// WithStorages).
	services.ConfigMediaPublicStorage:  {"The storage new public media (profile photos, event covers) is uploaded to. Files already uploaded stay in, and are served from, the storage they were written to. Only providers whose bucket is set on the server (S3_BUCKET, GCS_BUCKET, ORACLE_BUCKET) are offered.", nil, "string"},
	services.ConfigMediaPrivateStorage: {"The storage new private media (chat attachments, verification selfies) is uploaded to. Files already uploaded stay in, and are served from, the storage they were written to. Only providers whose bucket is set on the server (S3_BUCKET, GCS_BUCKET, ORACLE_BUCKET) are offered.", nil, "string"},
	appversion.ConfigMinIOS:            {"Oldest iPhone app version still served, as MAJOR.MINOR.PATCH (e.g. 1.4.0). Builds below this version must update before using the app: they show an Update Swipee screen that opens app_store_url.", nil, "string"},
	appversion.ConfigMinAndroid:        {"Oldest Android app version still served, as MAJOR.MINOR.PATCH (e.g. 1.4.0). Builds below this version must update before using the app: they show an Update Swipee screen that opens play_store_url.", nil, "string"},
	appversion.ConfigAppStoreURL:       {"The App Store page of the iPhone app (https), opened from the Update Swipee screen", nil, "string"},
	appversion.ConfigPlayStoreURL:      {"The Google Play page of the Android app (https), opened from the Update Swipee screen", nil, "string"},
	pages.Help:                         {"The Help & Support page of the website (/help), opened from the app's Settings. Scripts and styles are removed. It is built into the web app: a change shows after the next web deploy.", nil, "html"},
	pages.Terms:                        {"The Terms of Service (/terms), linked from Settings and where a subscription is sold. Built into the web app: a change shows after the next web deploy.", nil, "html"},
	pages.Privacy:                      {"The Privacy Policy (/privacy), linked from Settings and where a subscription is sold. Built into the web app: a change shows after the next web deploy.", nil, "html"},
}

// configFormats check the form of string configs beyond being a string.
var configFormats = map[string]func(string) error{
	appversion.ConfigMinIOS:       checkVersion,
	appversion.ConfigMinAndroid:   checkVersion,
	appversion.ConfigAppStoreURL:  checkHTTPSURL,
	appversion.ConfigPlayStoreURL: checkHTTPSURL,
}

func checkVersion(s string) error {
	_, err := appversion.Parse(s)
	return err
}

func checkHTTPSURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return fmt.Errorf("%q is not an https link", s)
	}
	return nil
}

// maxPageBytes bounds an html or text config.
const maxPageBytes = 100 << 10

// emailSender is what the dashboard needs from the email service.
type emailSender interface {
	Configured() []string
	SendTest(ctx context.Context, to, provider string) (string, string, error)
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
	mail    emailSender      // nil: email providers are not checked
	// storages lists the storages configured on the server; nil: storage
	// configs are not checked.
	storages func() []string
}

// WithEmail lets the service offer only the email providers that are
// configured, refuse the others, and send test emails.
func (s *ConfigService) WithEmail(mail emailSender) *ConfigService {
	s.mail = mail
	return s
}

// WithStorages lets the service offer, for the media storage configs, only
// the storages configured on the server, and refuse the others.
func (s *ConfigService) WithStorages(names func() []string) *ConfigService {
	s.storages = names
	return s
}

func isStorageConfig(key string) bool {
	return key == services.ConfigMediaPublicStorage || key == services.ConfigMediaPrivateStorage
}

// restricted reports whether key must be one of the server's options: an
// email provider or a storage the server has credentials for.
func (s *ConfigService) restricted(key string) bool {
	if isStorageConfig(key) {
		return s.storages != nil
	}
	return s.mail != nil && (key == services.ConfigEmailProvider || key == services.ConfigEmailFallbackProvider)
}

// options are the values the dashboard offers for key.
func (s *ConfigService) options(key string) []string {
	spec := configSpecs[key]
	if isStorageConfig(key) && s.storages != nil {
		return append([]string{}, s.storages()...)
	}
	if s.mail == nil || (key != services.ConfigEmailProvider && key != services.ConfigEmailFallbackProvider) {
		return spec.options
	}
	configured := map[string]bool{services.EmailFallbackNone: key == services.ConfigEmailFallbackProvider}
	for _, code := range s.mail.Configured() {
		configured[code] = true
	}
	out := []string{}
	for _, o := range spec.options {
		if configured[o] {
			out = append(out, o)
		}
	}
	return out
}

// SendTestEmail sends a test email through provider ("" for the selected
// one), so an admin can check a provider before or after switching to it.
func (s *ConfigService) SendTestEmail(ctx context.Context, actor Actor, to, provider string) (string, string, error) {
	if s.mail == nil {
		return "", "", fmt.Errorf("%w: email is not set up", ErrValidation)
	}
	used, id, err := s.mail.SendTest(ctx, to, provider)
	s.auditor.Record(ctx, actor, ActionConfigEmailTest, "config", services.ConfigEmailProvider, map[string]any{"provider": used, "ok": err == nil})
	if errors.Is(err, services.ErrNoEmailProvider) {
		return "", "", fmt.Errorf("%w: %v", ErrValidation, err)
	}
	if err != nil {
		return used, "", fmt.Errorf("%w: %s could not send: %v", ErrValidation, used, err)
	}
	return used, id, nil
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
		entries = append(entries, ConfigEntry{Key: key, Value: raw, Kind: spec.kind, Description: spec.description, Options: s.options(key)})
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
	if configSpecs[key].kind == "html" {
		var html string
		_ = json.Unmarshal(value, &html)
		value, _ = json.Marshal(pages.Sanitize(html))
	}
	if s.restricted(key) {
		// A provider or storage without credentials on this server cannot be used.
		opts := s.options(key)
		var chosen string
		_ = json.Unmarshal(value, &chosen)
		if !slices.Contains(opts, chosen) {
			return fmt.Errorf("%w: %s %q is not configured on the server (configured: %s)", ErrValidation, key, chosen, strings.Join(opts, ", "))
		}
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
	case "html", "text":
		str, ok := decoded.(string)
		if !ok {
			return fmt.Errorf("%w: %s must be a string", ErrValidation, key)
		}
		if len(str) > maxPageBytes {
			return fmt.Errorf("%w: %s is longer than %d KB", ErrValidation, key, maxPageBytes>>10)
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
		if check := configFormats[key]; check != nil {
			if err := check(str); err != nil {
				return fmt.Errorf("%w: %s: %v", ErrValidation, key, err)
			}
		}
	}
	return nil
}

// ---- catalog: plans and products ----------------------------------------------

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
	Rank     int
	Features []FeatureInput
}

// SaveProductInput is a product: Days of PlanID for a subscription, Amount
// of ItemType for a consumable.
type SaveProductInput struct {
	Code            string
	Name            string
	Kind            entities.ProductKind
	PlanID          *uuid.UUID
	Days            int
	ItemType        string
	Amount          int
	Price           float64
	Currency        string
	AppleProductID  string
	GoogleProductID string
	IsActive        bool
	SortOrder       int
}

// CatalogService manages subscription plans and the products that sell them,
// boosts and crushes.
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
	plan.Rank = in.Rank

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
			return nil, fmt.Errorf("%w: a plan with this name exists", ErrConflict)
		}
		return nil, err
	}
	s.auditor.Record(ctx, actor, ActionPlanSave, "plan", plan.ID.String(), map[string]any{"name": plan.Name, "is_active": plan.IsActive})
	return s.GetPlan(ctx, plan.ID)
}

func (s *CatalogService) ListProducts(ctx context.Context) ([]entities.Product, error) {
	return s.catalog.ListProducts(ctx)
}

func (s *CatalogService) GetProduct(ctx context.Context, id uuid.UUID) (*entities.Product, error) {
	p, err := s.catalog.GetProduct(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: product", ErrNotFound)
	}
	return p, err
}

func (s *CatalogService) CreateProduct(ctx context.Context, actor Actor, in SaveProductInput) (*entities.Product, error) {
	p := &entities.Product{}
	p.ID = uuid.New()
	return s.saveProduct(ctx, actor, p, in)
}

// UpdateProduct edits a product. Its code and kind stay as created: orders
// and reports know a product by them.
func (s *CatalogService) UpdateProduct(ctx context.Context, actor Actor, id uuid.UUID, in SaveProductInput) (*entities.Product, error) {
	p, err := s.GetProduct(ctx, id)
	if err != nil {
		return nil, err
	}
	if strings.ToLower(strings.TrimSpace(in.Code)) != p.Code || in.Kind != p.Kind {
		return nil, fmt.Errorf("%w: a product's code and kind cannot change; create a new product instead", ErrValidation)
	}
	return s.saveProduct(ctx, actor, p, in)
}

// DeleteProduct deletes a product nobody has bought. One that was bought is
// in the ledger, so it is switched off instead.
func (s *CatalogService) DeleteProduct(ctx context.Context, actor Actor, id uuid.UUID) error {
	p, err := s.GetProduct(ctx, id)
	if err != nil {
		return err
	}
	bought, err := s.catalog.ProductHasOrders(ctx, id)
	if err != nil {
		return err
	}
	if bought {
		return fmt.Errorf("%w: this product has orders; switch it off instead", ErrConflict)
	}
	if err := s.catalog.DeleteProduct(ctx, id); err != nil {
		return err
	}
	s.auditor.Record(ctx, actor, ActionProductDelete, "product", id.String(), map[string]any{"code": p.Code})
	return nil
}

var productCode = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)
var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

func optionalString(s string) *string {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return &s
}

func (s *CatalogService) saveProduct(ctx context.Context, actor Actor, p *entities.Product, in SaveProductInput) (*entities.Product, error) {
	code := strings.ToLower(strings.TrimSpace(in.Code))
	name := strings.TrimSpace(in.Name)
	currency := strings.ToUpper(strings.TrimSpace(in.Currency))
	if currency == "" {
		currency = "IDR"
	}
	switch {
	case !productCode.MatchString(code):
		return nil, fmt.Errorf("%w: code must be lower case letters, digits and _ (e.g. premium_1m)", ErrValidation)
	case name == "" || len(name) > 120:
		return nil, fmt.Errorf("%w: name is required (at most 120 characters)", ErrValidation)
	case in.Price < 0 || in.Price >= 1e12:
		return nil, fmt.Errorf("%w: price must be zero or more", ErrValidation)
	case !currencyCode.MatchString(currency):
		return nil, fmt.Errorf("%w: currency must be a three-letter code such as IDR", ErrValidation)
	}
	p.Code, p.Name, p.Kind = code, name, in.Kind
	p.Price, p.Currency = entities.RoundMoney(in.Price), currency
	p.AppleProductID, p.GoogleProductID = optionalString(in.AppleProductID), optionalString(in.GoogleProductID)
	p.IsActive, p.SortOrder = in.IsActive, in.SortOrder
	switch in.Kind {
	case entities.ProductSubscription:
		if in.PlanID == nil {
			return nil, fmt.Errorf("%w: a subscription product needs a plan_id", ErrValidation)
		}
		if in.Days < 1 || in.Days > 3650 {
			return nil, fmt.Errorf("%w: a subscription product gives between 1 and 3650 days", ErrValidation)
		}
		if _, err := s.catalog.GetPlan(ctx, *in.PlanID); errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("%w: the plan does not exist", ErrValidation)
		} else if err != nil {
			return nil, err
		}
		planID, days := *in.PlanID, in.Days
		p.PlanID, p.Days, p.ItemType, p.Amount = &planID, &days, nil, nil
	case entities.ProductConsumable:
		itemType := strings.ToLower(strings.TrimSpace(in.ItemType))
		if !contains(ConsumableTypes, itemType) {
			return nil, fmt.Errorf("%w: item_type must be one of %v", ErrValidation, ConsumableTypes)
		}
		if in.Amount < 1 || in.Amount > 1000 {
			return nil, fmt.Errorf("%w: a consumable product gives between 1 and 1000", ErrValidation)
		}
		amount := in.Amount
		p.PlanID, p.Days, p.ItemType, p.Amount = nil, nil, &itemType, &amount
	default:
		return nil, fmt.Errorf("%w: kind must be subscription or consumable", ErrValidation)
	}
	if err := s.catalog.SaveProduct(ctx, p); err != nil {
		if isUniqueViolation(err) {
			return nil, fmt.Errorf("%w: the code or a store product ID is already used by another product", ErrConflict)
		}
		return nil, err
	}
	s.auditor.Record(ctx, actor, ActionProductSave, "product", p.ID.String(), map[string]any{
		"code": p.Code, "kind": p.Kind, "price": p.Price, "currency": p.Currency, "is_active": p.IsActive,
	})
	return s.GetProduct(ctx, p.ID)
}

func (s *CatalogService) ListUserSubscriptions(ctx context.Context, activeOnly bool, page repository.Page) ([]entities.UserSubscription, int64, error) {
	return s.backoffice.ListUserSubscriptions(ctx, activeOnly, page)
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
