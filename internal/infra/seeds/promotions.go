package seeds

import (
	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ultimatePlanID is the Ultimate plan seeded in SeedMasterData.
var ultimatePlanID = uuid.MustParse("d0000000-0000-0000-0000-000000000003")

var welcomePromotionID = uuid.MustParse("e0000000-0000-0000-0000-000000000001")

// SeedPromotions creates the welcome promotion new users get on
// registration: a month of Ultimate, 10 crushes and 3 boosts. It is created
// once; after that it belongs to the dashboard (edit, pause or end it there).
func SeedPromotions(db *gorm.DB) error {
	ptr := func(n int) *int { return &n }
	str := func(s string) *string { return &s }
	plan := ultimatePlanID
	promo := entities.Promotion{
		BaseModel:   entities.BaseModel{ID: welcomePromotionID},
		Name:        "Welcome",
		Description: "Given to every new user on registration.",
		Trigger:     entities.PromotionTriggerRegistration,
		IsActive:    true,
		Rewards: []entities.PromotionReward{
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("e0000000-0000-0000-0001-000000000001")}, Kind: entities.RewardSubscription, PlanID: &plan, Days: ptr(30)},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("e0000000-0000-0000-0001-000000000002")}, Kind: entities.RewardConsumable, ItemType: str("crush"), Amount: ptr(10)},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("e0000000-0000-0000-0001-000000000003")}, Kind: entities.RewardConsumable, ItemType: str("boost"), Amount: ptr(3)},
		},
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var n int64
		if err := tx.Model(&entities.Promotion{}).Where("id = ?", promo.ID).Count(&n).Error; err != nil || n > 0 {
			return err
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&promo).Error
	})
}
