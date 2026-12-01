// Package weblinks builds links to pages of the web app. They are what users
// share: on a phone with the app installed they open the app (iOS Universal
// Links, Android App Links, set up in the mobile app), and otherwise the
// same page in the web app.
package weblinks

import (
	"fmt"
	"net/url"
	"os"
	"strings"
)

// Env is the web app's address, e.g. https://app.example.com.
const Env = "WEB_APP_URL"

// Validate reports a missing or malformed WEB_APP_URL, so the server refuses
// to start instead of handing out broken links.
func Validate() error {
	raw := os.Getenv(Env)
	if raw == "" {
		return fmt.Errorf("%s must be set (the web app's address)", Env)
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("%s must be an http(s) address, got %q", Env, raw)
	}
	return nil
}

func page(path string) string {
	return strings.TrimRight(os.Getenv(Env), "/") + path
}

// EventShare opens an event's share link: whoever opens it can request to
// join.
func EventShare(token string) string { return page("/event-invite/" + url.PathEscape(token)) }

// GroupInvite opens a group invite.
func GroupInvite(token string) string { return page("/invite/" + url.PathEscape(token)) }

// Order is where a gateway sends the user back after paying: the order's
// page, which follows its status.
func Order(id string) string { return page("/payments/" + url.PathEscape(id)) }

// Subscription is the user's subscription page: until when it runs, and
// extending or upgrading it.
func Subscription() string { return page("/subscription") }
