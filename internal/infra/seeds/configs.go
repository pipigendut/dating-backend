package seeds

import (
	"embed"
	"encoding/json"

	"github.com/pipigendut/dating-backend/internal/appversion"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/pages"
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
	// Events: minutes after a rejected request to join before asking again.
	{Key: "event_request_cooldown_minutes", Value: "60"},
	// Verification, boosts, sign-up.
	// face_verification_mode: "auto_onnx" (the ONNX face matcher decides),
	// "auto_mock" (every selfie is approved) or "manual" (an admin reviews each
	// request).
	{Key: "face_verification_mode", Value: `"manual"`},
	{Key: "max_limit_face_verification_per_day", Value: "5"},
	{Key: "max_limit_email_signup_code_per_day", Value: "5"},
	{Key: "max_limit_email_reset_code_per_day", Value: "5"},
	{Key: "boost_duration_minutes", Value: "60"},
	// Rate limit overrides by scope; empty: every limit keeps its default.
	{Key: "rate_limits", Value: "{}"},
	// Email: the provider that sends, and the one that takes over when it
	// fails ("none" for no fallback). Each must have its credentials set on the
	// server (RESEND_API_KEY, ZEPTOMAIL_API_KEY, BREVO_API_KEY).
	{Key: "email_provider", Value: `"resend"`},
	{Key: "email_fallback_provider", Value: `"none"`},
	// Media: the storage providers new public media (profile photos) and
	// private media (chat attachments) go to (s3, gcs or oracle). Each must have
	// its bucket set on the server (S3_BUCKET, GCS_BUCKET, ORACLE_BUCKET); files
	// stay readable from the one they were written to.
	{Key: "media_public_storage", Value: `"oracle"`},
	{Key: "media_private_storage", Value: `"oracle"`},
	// The website's pages (HTML), edited in the dashboard. Terms and Privacy
	// start as drafts with [[placeholders]] to fill in.
	// The oldest iOS and Android builds the server serves (MAJOR.MINOR.PATCH);
	// older ones are told to update, from these store pages. The store links
	// start as placeholders (TODO) to set once the apps are listed.
	{Key: appversion.ConfigMinIOS, Value: `"1.0.0"`},
	{Key: appversion.ConfigMinAndroid, Value: `"1.0.0"`},
	{Key: appversion.ConfigAppStoreURL, Value: `"https://apps.apple.com/app/idTODO"`},
	{Key: appversion.ConfigPlayStoreURL, Value: `"https://play.google.com/store/apps/details?id=TODO"`},
	{Key: "help_page", Value: page("help.html")},
	{Key: "terms_page", Value: page("terms.html")},
	{Key: "privacy_page", Value: page("privacy.html")},
}

//go:embed pages/*.html
var pageFiles embed.FS

// page is the starting HTML of a page config, as a JSON string, in the form
// an admin's save keeps (so saving it unchanged changes nothing).
func page(name string) string {
	html, err := pageFiles.ReadFile("pages/" + name)
	if err != nil {
		panic(err)
	}
	value, _ := json.Marshal(pages.Sanitize(string(html)))
	return string(value)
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
	// Emails (and their codes) are caught by the local Mailpit (MAILPIT_URL).
	"email_provider": `"mailpit"`,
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
