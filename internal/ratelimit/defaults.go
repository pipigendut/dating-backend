package ratelimit

import "time"

// Whom a limit counts.
const (
	// PerUser counts each signed-in user. Used wherever there is a login: many
	// phones share a carrier's address, so counting by address would limit
	// strangers together.
	PerUser = "user"
	// PerIP counts each client address, for routes without a login.
	PerIP = "ip"
)

// Default is a limit as shipped: whom it counts and how many hits per window.
type Default struct {
	Per   string
	Limit Limit
}

func user(max int, window time.Duration) Default { return Default{PerUser, Limit{max, window}} }
func ip(max int, window time.Duration) Default   { return Default{PerIP, Limit{max, window}} }

// Defaults is every rate limit of the app, by scope: the one place their
// numbers are written. Routes name a scope (limit.For("swipe")); a scope
// missing here stops the server at start.
//
// These apply unless overridden from the dashboard (App configs → Rate limits,
// stored in the rate_limits config), and again whenever that config is empty,
// reset or unreadable, so they must be sensible on their own. Routes that
// share a scope share one count.
var Defaults = map[string]Default{
	// ---- app, without login (per address) ----
	"auth-check-email":       ip(30, time.Minute),
	"auth-register":          ip(10, time.Minute),
	"auth-login":             ip(20, time.Minute),
	"auth-provider":          ip(20, time.Minute), // Google and Apple sign-in
	"auth-apple-nonce":       ip(30, time.Minute), // one per Apple sign-in or connect attempt
	"auth-email-code":        ip(20, time.Hour),   // each one sends an email; one per minute per address too
	"auth-email-code-verify": ip(30, time.Minute), // a code also stops after 5 wrong guesses
	"auth-refresh":           ip(60, time.Minute),
	"media-public-upload":    ip(30, time.Minute), // uploads during registration
	"group-invite-validate":  ip(30, time.Minute), // against guessing invite codes
	// Payment providers' notifications: few senders, bursts after an outage.
	"payment-webhook": ip(600, time.Minute),

	// ---- app, signed in (per user) ----
	// Baseline: every signed-in request counts here as well as in its route's limit.
	"api": user(300, time.Minute),

	"profile-update":        user(30, time.Minute),
	"account-delete":        user(5, time.Hour),
	"data-export":           user(3, 24*time.Hour), // download my data: each one reads the whole account
	"sign-in-methods":       user(10, time.Minute), // connecting and disconnecting Google or Apple
	"verification":          user(10, time.Hour),   // each attempt may run the face matcher
	"notification-settings": user(60, time.Minute),
	"active-status":         user(20, time.Minute), // each switch tells everyone the user chats with
	// Against guessing promo codes: per user and per address.
	"promo-redeem":    user(10, time.Hour),
	"promo-redeem-ip": ip(30, time.Hour),
	"device":          user(20, time.Minute),
	"media-upload":    user(60, time.Minute),

	"announcements":     user(60, time.Minute), // asked on each app open
	"announcement-seen": user(120, time.Minute),

	"swipe":        user(60, time.Minute), // faster than a person can swipe: a script
	"unmatch":      user(30, time.Minute), // unmatch and unlike
	"swipe-rewind": user(30, time.Minute), // subscribers taking back their last pass
	"block":        user(30, time.Minute), // block and unblock share it, so toggling cannot flood
	"report":       user(10, time.Hour),   // reports of people, groups and event comments

	"chat-message":      user(30, time.Minute), // over the WebSocket and the GIF endpoint
	"chat-message-hour": user(300, time.Hour),  // stops scripted messages to many matches
	"gif-search":        user(60, time.Minute), // each search uses the GIF provider's quota

	"group-create":        user(10, time.Hour),
	"group-invite":        user(30, time.Hour),
	"group-invite-accept": user(20, time.Minute),

	"purchase": user(10, time.Minute), // payment orders and boosts

	"event-like":           user(120, time.Minute), // like and unlike
	"event-comment":        user(30, time.Minute),
	"event-comment-delete": user(60, time.Minute),
	"event-invite":         user(60, time.Hour),
	"event-share-link":     user(30, time.Minute), // opening one, and asking to join from it
	"event-code":           user(10, time.Minute), // typing an invite code (guessing one is slow)
	"event-request":        user(30, time.Hour),   // asking to join a public event, and cancelling
	"event-invite-answer":  user(30, time.Minute),
	"event-manage":         user(60, time.Minute), // organizer actions

	// ---- admin dashboard (per address) ----
	"admin-login":      ip(10, time.Minute), // the account also locks after failures
	"admin-refresh":    ip(60, time.Minute),
	"admin-2fa":        ip(30, time.Minute),
	"admin-api":        ip(600, time.Minute),
	"admin-reauth":     ip(10, time.Hour), // password change, recovery codes
	"admin-email-test": ip(20, time.Hour), // each one sends a real email
}

// NewDefaultCatalog is a catalog with every limit in Defaults declared, so the
// dashboard lists them all, used or not.
func NewDefaultCatalog() *Catalog {
	c := NewCatalog()
	for scope, d := range Defaults {
		c.Declare(scope, d.Per, d.Limit)
	}
	return c
}
