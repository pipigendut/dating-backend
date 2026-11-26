package ratelimit

import (
	"strings"
	"testing"
	"time"
)

func TestParseOverrides(t *testing.T) {
	known := func(s string) bool { return s == "profile-update" || s == "chat-message" }

	o, err := ParseOverrides(`{"profile-update": {"max": 60, "window_seconds": 120}, "chat-message": {"max": 5}}`, known)
	if err != nil {
		t.Fatal(err)
	}
	if o["profile-update"] != (Override{Max: 60, WindowSeconds: 120}) || o["chat-message"] != (Override{Max: 5}) {
		t.Fatalf("parsed = %+v", o)
	}
	for _, empty := range []string{"", "null", "{}"} {
		if o, err := ParseOverrides(empty, known); err != nil || len(o) != 0 {
			t.Fatalf("%q: %v %v, want no overrides", empty, o, err)
		}
	}

	bad := map[string]string{
		`[1,2]`:                                                   "must be an object",
		`{"profile-update": 30}`:                                  "profile-update: must be like",
		`{"profile-updte": {"max": 30}}`:                          `unknown scope "profile-updte"`,
		`{"profile-update": {"window": "1m"}}`:                    "profile-update: must be like",
		`{"profile-update": {"max": 0}}`:                          "max must be between 1",
		`{"profile-update": {"max": 2000000}}`:                    "max must be between 1",
		`{"profile-update": {"max": 1, "window_seconds": 90000}}`: "window_seconds must be between 1 and 86400",
		`{"profile-update": {"max": 1, "window_seconds": -5}}`:    "window_seconds must be between",
	}
	for raw, want := range bad {
		if _, err := ParseOverrides(raw, known); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", raw, err, want)
		}
	}

	// Without a list of known scopes, any scope is accepted (runtime reading).
	if _, err := ParseOverrides(`{"anything": {"max": 3}}`, nil); err != nil {
		t.Fatalf("no known list: %v", err)
	}
}

func TestCatalogResolveFollowsTheConfig(t *testing.T) {
	c := NewCatalog()
	def := Limit{Max: 30, Window: time.Minute}
	c.Declare("profile-update", "user", def)
	c.Declare("profile-update", "user", Limit{Max: 999, Window: time.Hour}) // a second route: the first wins

	if got := c.Resolve("profile-update", def); got != def {
		t.Fatalf("without overrides: %+v", got)
	}

	raw := `{"profile-update": {"max": 5}}`
	c.UseOverrides(func() string { return raw })
	if got := c.Resolve("profile-update", def); got != (Limit{Max: 5, Window: time.Minute}) {
		t.Fatalf("max override keeps the default window: %+v", got)
	}
	if got := c.Resolve("other", Limit{Max: 7, Window: time.Second}); got != (Limit{Max: 7, Window: time.Second}) {
		t.Fatalf("a scope without override: %+v", got)
	}

	// A change of the config applies at once.
	raw = `{"profile-update": {"max": 8, "window_seconds": 3600}}`
	if got := c.Resolve("profile-update", def); got != (Limit{Max: 8, Window: time.Hour}) {
		t.Fatalf("after the change: %+v", got)
	}

	// A broken value (edited in the database) falls back to the defaults.
	raw = `{"profile-update": {"max": 0}}`
	if got := c.Resolve("profile-update", def); got != def {
		t.Fatalf("broken config: %+v, want the default", got)
	}
}

func TestCatalogList(t *testing.T) {
	c := NewCatalog()
	c.Declare("swipe", "user", Limit{Max: 60, Window: time.Minute})
	c.Declare("auth-login", "ip", Limit{Max: 20, Window: time.Minute})
	c.UseOverrides(func() string { return `{"swipe": {"max": 100, "window_seconds": 30}}` })

	list := c.List()
	if len(list) != 2 || list[0].Scope != "auth-login" || list[1].Scope != "swipe" {
		t.Fatalf("list = %+v, want sorted by scope", list)
	}
	want := Info{Scope: "swipe", Per: "user", DefaultMax: 60, DefaultWindowSeconds: 60, Max: 100, WindowSeconds: 30, Overridden: true}
	if list[1] != want {
		t.Fatalf("swipe = %+v, want %+v", list[1], want)
	}
	if list[0].Overridden || list[0].Max != 20 || list[0].WindowSeconds != 60 || list[0].Per != "ip" {
		t.Fatalf("auth-login = %+v", list[0])
	}
	if !c.Known("swipe") || c.Known("nope") {
		t.Fatal("Known")
	}
}
