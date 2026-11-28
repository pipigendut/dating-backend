package adminsvc

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/services"
	"gorm.io/gorm"
)

// PromotionService lets admins set up promotions and their codes. Users claim
// them in the app (services.PromotionService). There is no delete: claims
// refer to the promotion, so it is paused instead.
type PromotionService struct {
	promotions repository.PromotionRepository
	catalog    repository.CatalogRepository
	auditor    *Auditor
	now        func() time.Time
}

func NewPromotionService(promotions repository.PromotionRepository, catalog repository.CatalogRepository, auditor *Auditor) *PromotionService {
	return &PromotionService{promotions: promotions, catalog: catalog, auditor: auditor, now: time.Now}
}

// PromotionStatus is where a promotion stands, for display.
type PromotionStatus string

const (
	PromotionPaused    PromotionStatus = "paused"
	PromotionScheduled PromotionStatus = "scheduled"
	PromotionRunning   PromotionStatus = "running"
	PromotionEnded     PromotionStatus = "ended"
)

func statusOf(p *entities.Promotion, now time.Time) PromotionStatus {
	switch {
	case !p.IsActive:
		return PromotionPaused
	case p.StartsAt != nil && now.Before(*p.StartsAt):
		return PromotionScheduled
	case p.EndsAt != nil && !now.Before(*p.EndsAt):
		return PromotionEnded
	}
	return PromotionRunning
}

// PromotionSummary is a promotion in the list.
type PromotionSummary struct {
	repository.PromotionRow
	Status PromotionStatus
}

// PromotionDetail is a promotion with its rewards, codes and counts.
type PromotionDetail struct {
	*entities.Promotion
	Status          PromotionStatus
	RedemptionCount int64
	// CodeRedemptions counts the claims per code ID.
	CodeRedemptions map[uuid.UUID]int64
}

// RewardInput is one reward: Days of PlanID, or Amount of ItemType.
type RewardInput struct {
	Kind     entities.RewardKind
	PlanID   *uuid.UUID
	Days     int
	ItemType string
	Amount   int
}

// SavePromotionInput is the editable part of a promotion. Trigger is set on
// creation and cannot change.
type SavePromotionInput struct {
	Name        string
	Description string
	Trigger     entities.PromotionTrigger
	StartsAt    *time.Time
	EndsAt      *time.Time
	IsActive    bool
	MaxTotal    *int
	MaxPerUser  *int
	Rewards     []RewardInput
}

const maxRewards = 10

func (s *PromotionService) validate(ctx context.Context, in *SavePromotionInput) ([]entities.PromotionReward, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	switch {
	case in.Name == "" || utf8.RuneCountInString(in.Name) > 120:
		return nil, fmt.Errorf("%w: name is required (at most 120 characters)", ErrValidation)
	case utf8.RuneCountInString(in.Description) > 2000:
		return nil, fmt.Errorf("%w: description must be at most 2000 characters", ErrValidation)
	case in.Trigger != entities.PromotionTriggerCode && in.Trigger != entities.PromotionTriggerRegistration:
		return nil, fmt.Errorf("%w: trigger must be code or registration", ErrValidation)
	case in.MaxTotal != nil && *in.MaxTotal < 1:
		return nil, fmt.Errorf("%w: max_total must be at least 1 (or null for no limit)", ErrValidation)
	case in.MaxPerUser != nil && *in.MaxPerUser < 1:
		return nil, fmt.Errorf("%w: max_per_user must be at least 1 (or null for no limit)", ErrValidation)
	case in.StartsAt != nil && in.EndsAt != nil && !in.StartsAt.Before(*in.EndsAt):
		return nil, fmt.Errorf("%w: the promotion must end after it starts", ErrValidation)
	case len(in.Rewards) == 0:
		return nil, fmt.Errorf("%w: add at least one reward", ErrValidation)
	case len(in.Rewards) > maxRewards:
		return nil, fmt.Errorf("%w: at most %d rewards", ErrValidation, maxRewards)
	}

	rewards := make([]entities.PromotionReward, 0, len(in.Rewards))
	seen := map[string]bool{}
	for _, r := range in.Rewards {
		switch r.Kind {
		case entities.RewardSubscription:
			if r.PlanID == nil {
				return nil, fmt.Errorf("%w: a subscription reward needs a plan_id", ErrValidation)
			}
			if r.Days < 1 || r.Days > 3650 {
				return nil, fmt.Errorf("%w: a subscription reward gives between 1 and 3650 days", ErrValidation)
			}
			// Two would add up their days on whichever plan ranks higher,
			// which is clearer said as one.
			if seen["subscription"] {
				return nil, fmt.Errorf("%w: at most one subscription reward", ErrValidation)
			}
			seen["subscription"] = true
			if _, err := s.catalog.GetPlan(ctx, *r.PlanID); errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, fmt.Errorf("%w: the plan of a subscription reward does not exist", ErrValidation)
			} else if err != nil {
				return nil, err
			}
			planID, days := *r.PlanID, r.Days
			rewards = append(rewards, entities.PromotionReward{Kind: r.Kind, PlanID: &planID, Days: &days})
		case entities.RewardConsumable:
			itemType := strings.ToLower(strings.TrimSpace(r.ItemType))
			if !contains(ConsumableTypes, itemType) {
				return nil, fmt.Errorf("%w: item_type must be one of %v", ErrValidation, ConsumableTypes)
			}
			if r.Amount < 1 || r.Amount > 1000 {
				return nil, fmt.Errorf("%w: a consumable reward gives between 1 and 1000", ErrValidation)
			}
			if seen[itemType] {
				return nil, fmt.Errorf("%w: %s is listed twice; give one reward with the total", ErrValidation, itemType)
			}
			seen[itemType] = true
			amount := r.Amount
			rewards = append(rewards, entities.PromotionReward{Kind: r.Kind, ItemType: &itemType, Amount: &amount})
		default:
			return nil, fmt.Errorf("%w: a reward kind must be subscription or consumable", ErrValidation)
		}
	}
	return rewards, nil
}

func (s *PromotionService) List(ctx context.Context, page repository.Page) ([]PromotionSummary, int64, error) {
	rows, total, err := s.promotions.List(ctx, page)
	if err != nil {
		return nil, 0, err
	}
	now := s.now()
	out := make([]PromotionSummary, 0, len(rows))
	for _, row := range rows {
		out = append(out, PromotionSummary{PromotionRow: row, Status: statusOf(&row.Promotion, now)})
	}
	return out, total, nil
}

func (s *PromotionService) Get(ctx context.Context, id uuid.UUID) (*PromotionDetail, error) {
	p, err := s.promotions.Get(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: promotion", ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	count, err := s.promotions.CountRedemptions(ctx, id)
	if err != nil {
		return nil, err
	}
	perCode, err := s.promotions.CodeRedemptionCounts(ctx, id)
	if err != nil {
		return nil, err
	}
	return &PromotionDetail{Promotion: p, Status: statusOf(p, s.now()), RedemptionCount: count, CodeRedemptions: perCode}, nil
}

func (s *PromotionService) Create(ctx context.Context, actor Actor, in SavePromotionInput) (*PromotionDetail, error) {
	rewards, err := s.validate(ctx, &in)
	if err != nil {
		return nil, err
	}
	p := &entities.Promotion{Trigger: in.Trigger}
	p.ID = uuid.New()
	applyPromotion(p, in, rewards)
	if err := s.promotions.Create(ctx, p); err != nil {
		return nil, err
	}
	s.auditor.Record(ctx, actor, ActionPromotionCreate, "promotion", p.ID.String(), promotionDetails(p))
	return s.Get(ctx, p.ID)
}

// Update edits a promotion and replaces its rewards. Past claims keep what
// they were given.
func (s *PromotionService) Update(ctx context.Context, actor Actor, id uuid.UUID, in SavePromotionInput) (*PromotionDetail, error) {
	current, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if in.Trigger != current.Trigger {
		return nil, fmt.Errorf("%w: the trigger of a promotion cannot change; create a new promotion", ErrValidation)
	}
	rewards, err := s.validate(ctx, &in)
	if err != nil {
		return nil, err
	}
	p := current.Promotion
	applyPromotion(p, in, rewards)
	p.UpdatedAt = s.now()
	if err := s.promotions.Update(ctx, p); err != nil {
		return nil, err
	}
	s.auditor.Record(ctx, actor, ActionPromotionUpdate, "promotion", id.String(), promotionDetails(p))
	return s.Get(ctx, id)
}

func applyPromotion(p *entities.Promotion, in SavePromotionInput, rewards []entities.PromotionReward) {
	p.Name, p.Description = in.Name, in.Description
	p.StartsAt, p.EndsAt = in.StartsAt, in.EndsAt
	p.IsActive, p.MaxTotal, p.MaxPerUser = in.IsActive, in.MaxTotal, in.MaxPerUser
	p.Rewards = rewards
}

func promotionDetails(p *entities.Promotion) map[string]any {
	rewards := make([]map[string]any, 0, len(p.Rewards))
	for _, r := range p.Rewards {
		if r.Kind == entities.RewardSubscription {
			rewards = append(rewards, map[string]any{"kind": r.Kind, "plan_id": r.PlanID, "days": r.Days})
		} else {
			rewards = append(rewards, map[string]any{"kind": r.Kind, "item_type": r.ItemType, "amount": r.Amount})
		}
	}
	return map[string]any{
		"name": p.Name, "trigger": p.Trigger, "is_active": p.IsActive, "starts_at": p.StartsAt, "ends_at": p.EndsAt,
		"max_total": p.MaxTotal, "max_per_user": p.MaxPerUser, "rewards": rewards,
	}
}

// ---- codes -------------------------------------------------------------------

// CreateCodesInput is either one custom Code, or Count generated codes of
// Prefix followed by Length random characters. MaxRedemptions applies to
// each code (nil: no limit of its own).
type CreateCodesInput struct {
	Code           string
	Count          int
	Length         int
	Prefix         string
	MaxRedemptions *int
}

// codeAlphabet leaves out 0/O and 1/I, which are easily misread.
const codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

var validCode = regexp.MustCompile(`^[A-Z0-9-]{4,64}$`)

const (
	maxGeneratedCodes  = 1000
	minGeneratedLength = 4
	maxGeneratedLength = 32
	// Rounds of regenerating codes that clash with existing ones before
	// giving up (the space is too crowded for this prefix and length).
	generateRounds = 5
)

// CreateCodes adds codes to a code promotion and returns them.
func (s *PromotionService) CreateCodes(ctx context.Context, actor Actor, promotionID uuid.UUID, in CreateCodesInput) ([]entities.PromoCode, error) {
	p, err := s.Get(ctx, promotionID)
	if err != nil {
		return nil, err
	}
	if p.Trigger != entities.PromotionTriggerCode {
		return nil, fmt.Errorf("%w: a registration promotion has no codes", ErrValidation)
	}
	if in.MaxRedemptions != nil && *in.MaxRedemptions < 1 {
		return nil, fmt.Errorf("%w: max_redemptions must be at least 1 (or null for no limit)", ErrValidation)
	}

	custom := strings.TrimSpace(in.Code) != ""
	var codes []string
	switch {
	case custom && in.Count != 0:
		return nil, fmt.Errorf("%w: give either a code or a count of codes to generate, not both", ErrValidation)
	case custom:
		code := services.NormalizeCode(in.Code)
		if !validCode.MatchString(code) {
			return nil, fmt.Errorf("%w: a code is 4 to 64 letters, digits or dashes", ErrValidation)
		}
		taken, err := s.promotions.ExistingCodes(ctx, []string{code})
		if err != nil {
			return nil, err
		}
		if len(taken) > 0 {
			return nil, fmt.Errorf("%w: the code %s is already used", ErrConflict, code)
		}
		codes = []string{code}
	default:
		if codes, err = s.generateCodes(ctx, in); err != nil {
			return nil, err
		}
	}

	rows := make([]entities.PromoCode, 0, len(codes))
	for _, code := range codes {
		row := entities.PromoCode{PromotionID: promotionID, Code: code, MaxRedemptions: in.MaxRedemptions, IsActive: true}
		row.ID = uuid.New()
		rows = append(rows, row)
	}
	if err := s.promotions.CreateCodes(ctx, rows); err != nil {
		if isUniqueViolation(err) {
			return nil, fmt.Errorf("%w: a code was taken meanwhile; try again", ErrConflict)
		}
		return nil, err
	}
	details := map[string]any{"count": len(rows), "max_redemptions": in.MaxRedemptions}
	if custom {
		details["code"] = codes[0]
	} else {
		details["prefix"], details["length"] = services.NormalizeCode(in.Prefix), in.Length
	}
	s.auditor.Record(ctx, actor, ActionPromotionCodesCreate, "promotion", promotionID.String(), details)
	return rows, nil
}

// generateCodes makes in.Count codes that no promotion uses yet.
func (s *PromotionService) generateCodes(ctx context.Context, in CreateCodesInput) ([]string, error) {
	prefix := services.NormalizeCode(in.Prefix)
	switch {
	case in.Count < 1 || in.Count > maxGeneratedCodes:
		return nil, fmt.Errorf("%w: give a code, or a count of codes to generate between 1 and %d", ErrValidation, maxGeneratedCodes)
	case in.Length < minGeneratedLength || in.Length > maxGeneratedLength:
		return nil, fmt.Errorf("%w: length (of the random part) must be between %d and %d", ErrValidation, minGeneratedLength, maxGeneratedLength)
	case prefix != "" && !validCode.MatchString(prefix+strings.Repeat("A", in.Length)):
		return nil, fmt.Errorf("%w: the prefix is letters, digits or dashes, and with the length at most 64 characters", ErrValidation)
	}

	picked := make(map[string]bool, in.Count)
	for round := 0; round < generateRounds && len(picked) < in.Count; round++ {
		batch := map[string]bool{}
		for len(picked)+len(batch) < in.Count {
			code, err := randomCode(prefix, in.Length)
			if err != nil {
				return nil, err
			}
			if !picked[code] {
				batch[code] = true
			}
		}
		candidates := make([]string, 0, len(batch))
		for code := range batch {
			candidates = append(candidates, code)
		}
		taken, err := s.promotions.ExistingCodes(ctx, candidates)
		if err != nil {
			return nil, err
		}
		for _, code := range taken {
			delete(batch, code)
		}
		for code := range batch {
			picked[code] = true
		}
	}
	if len(picked) < in.Count {
		return nil, fmt.Errorf("%w: not enough unused codes of this prefix and length; use a longer length", ErrValidation)
	}
	codes := make([]string, 0, len(picked))
	for code := range picked {
		codes = append(codes, code)
	}
	return codes, nil
}

func randomCode(prefix string, length int) (string, error) {
	var b strings.Builder
	b.Grow(len(prefix) + length)
	b.WriteString(prefix)
	size := big.NewInt(int64(len(codeAlphabet)))
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, size)
		if err != nil {
			return "", err
		}
		b.WriteByte(codeAlphabet[n.Int64()])
	}
	return b.String(), nil
}

// UpdateCodeInput is what can change on a code.
type UpdateCodeInput struct {
	IsActive       bool
	MaxRedemptions *int
}

// UpdateCode turns a code on or off and sets its own limit. It returns the
// code and how often it was redeemed.
func (s *PromotionService) UpdateCode(ctx context.Context, actor Actor, promotionID, codeID uuid.UUID, in UpdateCodeInput) (*entities.PromoCode, int64, error) {
	code, err := s.promotions.GetCode(ctx, codeID)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && code.PromotionID != promotionID) {
		return nil, 0, fmt.Errorf("%w: code", ErrNotFound)
	}
	if err != nil {
		return nil, 0, err
	}
	if in.MaxRedemptions != nil && *in.MaxRedemptions < 1 {
		return nil, 0, fmt.Errorf("%w: max_redemptions must be at least 1 (or null for no limit)", ErrValidation)
	}
	code.IsActive, code.MaxRedemptions, code.UpdatedAt = in.IsActive, in.MaxRedemptions, s.now()
	if err := s.promotions.UpdateCode(ctx, code); err != nil {
		return nil, 0, err
	}
	s.auditor.Record(ctx, actor, ActionPromotionCodeUpdate, "promotion", promotionID.String(), map[string]any{
		"code_id": code.ID, "code": code.Code, "is_active": code.IsActive, "max_redemptions": code.MaxRedemptions,
	})
	counts, err := s.promotions.CodeRedemptionCounts(ctx, promotionID)
	if err != nil {
		return nil, 0, err
	}
	return code, counts[code.ID], nil
}

// Redemptions lists the claims of a promotion, newest first.
func (s *PromotionService) Redemptions(ctx context.Context, promotionID uuid.UUID, page repository.Page) ([]repository.PromotionRedemptionRow, int64, error) {
	if _, err := s.Get(ctx, promotionID); err != nil {
		return nil, 0, err
	}
	return s.promotions.ListRedemptions(ctx, promotionID, page)
}
