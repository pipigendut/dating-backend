package seeds

import (
	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/infra"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func SeedMasterData(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {

		// 1. Seed Master Genders
		genders := []entities.MasterGender{
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("e0000000-0000-0000-0000-000000000001")}, Code: "male", Name: "Men", Icon: "👨", IsActive: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("e0000000-0000-0000-0000-000000000002")}, Code: "female", Name: "Women", Icon: "👩", IsActive: true},
		}

		for _, g := range genders {
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "id"}},
				DoUpdates: clause.AssignmentColumns([]string{"code", "name", "icon", "is_active", "updated_at"}),
			}).Create(&g).Error; err != nil {
				return err
			}
		}

		// 2. Seed Master Relationship Types
		relations := []entities.MasterRelationshipType{
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("a0000000-0000-0000-0000-000000000001")}, Code: "long_term", Name: "Long-term partner", Icon: "💍", IsActive: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("a0000000-0000-0000-0000-000000000002")}, Code: "short_term", Name: "Short-term", Icon: "🥂", IsActive: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("a0000000-0000-0000-0000-000000000003")}, Code: "short_term_fun", Name: "Short-term fun", Icon: "🎉", IsActive: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("a0000000-0000-0000-0000-000000000004")}, Code: "new_friends", Name: "New friends", Icon: "👋", IsActive: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("a0000000-0000-0000-0000-000000000005")}, Code: "figuring_out", Name: "Still figuring it out", Icon: "🤔", IsActive: true},
		}

		for _, r := range relations {
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "id"}},
				DoUpdates: clause.AssignmentColumns([]string{"code", "name", "icon", "is_active", "updated_at"}),
			}).Create(&r).Error; err != nil {
				return err
			}
		}

		// 3. Seed Master Languages
		languages := []entities.MasterLanguage{
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("b0000000-0000-0000-0000-000000000001")}, Code: "en", Name: "English", Icon: "🇺🇸", IsActive: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("b0000000-0000-0000-0000-000000000002")}, Code: "id", Name: "Indonesian", Icon: "🇮🇩", IsActive: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("b0000000-0000-0000-0000-000000000003")}, Code: "zh", Name: "Chinese", Icon: "🇨🇳", IsActive: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("b0000000-0000-0000-0000-000000000004")}, Code: "ja", Name: "Japanese", Icon: "🇯🇵", IsActive: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("b0000000-0000-0000-0000-000000000005")}, Code: "ko", Name: "Korean", Icon: "🇰🇷", IsActive: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("b0000000-0000-0000-0000-000000000006")}, Code: "es", Name: "Spanish", Icon: "🇪🇸", IsActive: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("b0000000-0000-0000-0000-000000000007")}, Code: "fr", Name: "French", Icon: "🇫🇷", IsActive: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("b0000000-0000-0000-0000-000000000008")}, Code: "de", Name: "German", Icon: "🇩🇪", IsActive: true},
		}

		for _, l := range languages {
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "id"}},
				DoUpdates: clause.AssignmentColumns([]string{"code", "name", "icon", "is_active", "updated_at"}),
			}).Create(&l).Error; err != nil {
				return err
			}
		}

		// 4. Seed Master Interests (Interests usually don't have a unique 'code', we can conflict handle on 'id' if preset)
		interests := []entities.MasterInterest{
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("c0000000-0000-0000-0000-000000000001")}, Name: "Travel", Icon: "✈️", IsActive: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("c0000000-0000-0000-0000-000000000002")}, Name: "Music", Icon: "🎵", IsActive: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("c0000000-0000-0000-0000-000000000003")}, Name: "Food", Icon: "🍕", IsActive: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("c0000000-0000-0000-0000-000000000004")}, Name: "Sports", Icon: "⚽", IsActive: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("c0000000-0000-0000-0000-000000000005")}, Name: "Photography", Icon: "📸", IsActive: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("c0000000-0000-0000-0000-000000000006")}, Name: "Art", Icon: "🎨", IsActive: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("c0000000-0000-0000-0000-000000000007")}, Name: "Gaming", Icon: "🎮", IsActive: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("c0000000-0000-0000-0000-000000000008")}, Name: "Reading", Icon: "📚", IsActive: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("c0000000-0000-0000-0000-000000000009")}, Name: "Movies", Icon: "🎬", IsActive: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("c0000000-0000-0000-0000-000000000010")}, Name: "Fitness", Icon: "💪", IsActive: true},
		}

		for _, i := range interests {
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "id"}},
				DoUpdates: clause.AssignmentColumns([]string{"name", "icon", "is_active"}),
			}).Create(&i).Error; err != nil {
				return err
			}
		}

		// 5. Seed App Configurations (see configs.go).
		configs := AppConfigs(infra.IsDevelopment())

		// Only missing keys are added: values changed from the admin dashboard
		// survive re-seeding. (Resetting configs deletes them first.)
		for _, c := range configs {
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "key"}},
				DoNothing: true,
			}).Create(&c).Error; err != nil {
				return err
			}
		}

		// 6. Seed Subscription Plans
		plusID := uuid.MustParse("d0000000-0000-0000-0000-000000000001")
		premiumID := uuid.MustParse("d0000000-0000-0000-0000-000000000002")
		ultimateID := uuid.MustParse("d0000000-0000-0000-0000-000000000003")

		plans := []entities.SubscriptionPlan{
			{BaseModel: entities.BaseModel{ID: plusID}, Name: "Plus", IsActive: true, Rank: 1},
			{BaseModel: entities.BaseModel{ID: premiumID}, Name: "Premium", IsActive: true, Rank: 2},
			{BaseModel: entities.BaseModel{ID: ultimateID}, Name: "Ultimate", IsActive: true, Rank: 3},
		}

		// A plan and its features are seeded once, when the plan is new:
		// admins edit both in the dashboard afterwards, and re-seeding (every
		// deploy) must neither revert an edit nor bring back a removed feature.
		newPlans := map[uuid.UUID]bool{}
		for _, p := range plans {
			res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&p)
			if res.Error != nil {
				return res.Error
			}
			newPlans[p.ID] = res.RowsAffected == 1
		}

		// 7. Seed Subscription Plan Features
		featureList := []struct {
			id           string
			planID       uuid.UUID
			featureKey   string
			isActive     bool
			category     string
			icon         string
			displayTitle string
			isConsumable bool
			amount       int
		}{
			{"f0000000-0000-0000-0000-000000000001", plusID, "hide_ads", true, "Take Control", "ShieldOff", "Hide Ads", false, 0},
			{"f0000000-0000-0000-0000-000000000003", plusID, "unlimited_likes", true, "Match+", "Heart", "Unlimited Likes", false, 0},
			{"f0000000-0000-0000-0000-200000000001", plusID, "send_photos", true, "Match+", "Image", "Send photos & videos in chats", false, 0},

			{"f0000000-0000-0000-0000-000000000004", premiumID, "hide_ads", true, "Take Control", "ShieldOff", "Hide Ads", false, 0},
			{"f0000000-0000-0000-0000-000000000005", premiumID, "see_likes", true, "Match+", "Eye", "See Who Likes You", false, 0},
			{"f0000000-0000-0000-0000-000000000006", premiumID, "priority_likes", true, "Match+", "Star", "Priority Likes", false, 0},
			{"f0000000-0000-0000-0000-000000000007", premiumID, "unlimited_likes", true, "Match+", "Heart", "Unlimited Likes", false, 0},
			{"f0000000-0000-0000-0000-100000000002", premiumID, "rewind", true, "Take Control", "RotateCcw", "Rewind", false, 0},
			{"f0000000-0000-0000-0000-200000000002", premiumID, "send_photos", true, "Match+", "Image", "Send photos & videos in chats", false, 0},
			{"f0000000-0000-0000-0000-000000000013", premiumID, "monthly_boost", true, "Take Control", "Zap", "1 free boost per month", true, 1},

			{"f0000000-0000-0000-0000-000000000008", ultimateID, "hide_ads", true, "Take Control", "ShieldOff", "Hide Ads", false, 0},
			{"f0000000-0000-0000-0000-000000000009", ultimateID, "see_likes", true, "Match+", "Eye", "See Who Likes You", false, 0},
			{"f0000000-0000-0000-0000-000000000010", ultimateID, "priority_likes", true, "Match+", "Star", "Priority Likes", false, 0},
			{"f0000000-0000-0000-0000-000000000011", ultimateID, "unlimited_likes", true, "Match+", "Heart", "Unlimited Likes", false, 0},
			{"f0000000-0000-0000-0000-000000000012", ultimateID, "passport_mode", true, "Take Control", "Globe", "Passport Mode", false, 0},
			{"f0000000-0000-0000-0000-000000000014", ultimateID, "monthly_boost", true, "Take Control", "Zap", "1 free boost per month", true, 1},
			{"f0000000-0000-0000-0000-000000000015", ultimateID, "monthly_crush", true, "Match+", "Crown", "5 free crushes per week", true, 5},
			{"f0000000-0000-0000-0000-100000000003", ultimateID, "rewind", true, "Take Control", "RotateCcw", "Rewind", false, 0},
			{"f0000000-0000-0000-0000-200000000003", ultimateID, "send_photos", true, "Match+", "Image", "Send photos & videos in chats", false, 0},
		}

		for _, f := range featureList {
			if !newPlans[f.planID] {
				continue
			}
			feat := entities.SubscriptionPlanFeature{
				BaseModel:    entities.BaseModel{ID: uuid.MustParse(f.id)},
				PlanID:       f.planID,
				FeatureKey:   f.featureKey,
				IsActive:     f.isActive,
				Category:     f.category,
				Icon:         f.icon,
				DisplayTitle: f.displayTitle,
				IsConsumable: f.isConsumable,
				Amount:       f.amount,
			}
			if err := tx.Create(&feat).Error; err != nil {
				return err
			}
		}

		// 8. Seed Notification Settings
		notifSettings := []entities.NotificationSetting{
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("f1000000-0000-0000-0000-000000000001")}, Type: "new_message", Title: "Messages", Description: "When you receive a new message", IsEnable: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("f1000000-0000-0000-0000-000000000002")}, Type: "new_match", Title: "Matches", Description: "When you get a new match", IsEnable: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("f1000000-0000-0000-0000-000000000003")}, Type: "new_like", Title: "Likes", Description: "When someone likes you", IsEnable: true},
			{BaseModel: entities.BaseModel{ID: uuid.MustParse("f1000000-0000-0000-0000-000000000004")}, Type: "new_crush", Title: "Crushes", Description: "When you get a new crush", IsEnable: true},
		}

		for _, ns := range notifSettings {
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "id"}},
				DoUpdates: clause.AssignmentColumns([]string{"type", "title", "description", "is_enable", "updated_at"}),
			}).Create(&ns).Error; err != nil {
				return err
			}
		}

		return nil
	})
}
