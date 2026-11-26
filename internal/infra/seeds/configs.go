package seeds

import (
	"os"
	"strings"

	"github.com/pipigendut/dating-backend/internal/entities"
)

// appConfigs are the app configs the server needs and their starting values,
// as JSON. This list is the only place they are written: the seeder stores
// them, the server refuses to start while one is missing, and tests read them
// from here. Admins change them under App configs in the dashboard.
var appConfigs = []entities.AppConfig{
	// Discovery ranking.
	{Key: "premium_score", Value: "50"},
	{Key: "boost_score", Value: "200"},
	{Key: "crush_score_bonus", Value: "500"},
	{Key: "score_weight", Value: "0.7"},
	{Key: "random_weight", Value: "0.3"},
	// Minutes before a shown profile comes back to the deck.
	{Key: "swipe_impression_cooldown_free", Value: "60"},
	{Key: "swipe_impression_cooldown_premium", Value: "10"},
	{Key: "swipe_impression_cooldown_boost", Value: "3"},
	{Key: "pass_recycle_minutes", Value: "4320"}, // 3 days
	// Likes.
	{Key: "incoming_like_delay_free", Value: "60"},
	{Key: "incoming_like_delay_premium", Value: "10"},
	{Key: "like_expiry_hours", Value: "72"}, // 3 days
	{Key: "max_limit_likes_free", Value: "50"},
	{Key: "like_limit_window_minutes", Value: "1440"}, // 1 day
	// Verification, boosts, sign-up.
	// face_verification_mode: "auto_onnx" (the ONNX face matcher decides),
	// "auto_mock" (every selfie is approved, development only) or "manual" (an
	// admin reviews each request).
	{Key: "face_verification_mode", Value: `"manual"`},
	{Key: "max_limit_face_verification_per_day", Value: "5"},
	{Key: "boost_duration_minutes", Value: "60"},
	{Key: "register_promotion", Value: "true"},
	// Rate limit overrides by scope; empty: every limit keeps its default.
	{Key: "rate_limits", Value: "{}"},
}

// devConfigs are the values development uses instead, to try things out
// quickly: passed profiles and likes come back within minutes, and profiles and
// likes show without the usual delays.
var devConfigs = map[string]string{
	"swipe_impression_cooldown_free":    "10",
	"swipe_impression_cooldown_premium": "0",
	"swipe_impression_cooldown_boost":   "0",
	"incoming_like_delay_free":          "0",
	"incoming_like_delay_premium":       "0",
	"pass_recycle_minutes":              "1",
	"like_expiry_hours":                 "1",
}

// AppConfigs returns the app configs with their starting values; development
// gets the quicker ones.
func AppConfigs(development bool) []entities.AppConfig {
	out := make([]entities.AppConfig, len(appConfigs))
	copy(out, appConfigs)
	if development {
		for i := range out {
			if v, ok := devConfigs[out[i].Key]; ok {
				out[i].Value = v
			}
		}
	}
	return out
}

// ConfigKeys lists every app config the server needs.
func ConfigKeys() []string {
	keys := make([]string, len(appConfigs))
	for i, c := range appConfigs {
		keys[i] = c.Key
	}
	return keys
}

// isDevelopment reports whether APP_ENV says development. Anything else,
// including no APP_ENV, gets the production values: a server that forgot to
// set it must not run with the quick ones.
func isDevelopment() bool {
	env := strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	return env == "development" || env == "dev" || env == "local"
}
