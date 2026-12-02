// Package ratelimit keeps the catalog of rate limits: every limit the app
// declares (its scope, whom it counts and its default) and the overrides set
// from the admin dashboard in the "rate_limits" app config. Counting lives in
// the HTTP middleware; this package only decides the numbers.
package ratelimit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pipigendut/dating-backend/internal/logging"
)

var logger = logging.Component("ratelimit")

// ConfigKey is the app config that holds the overrides, a JSON object keyed
// by scope: {"profile-update": {"max": 60, "window_seconds": 60}}. Scopes not
// listed keep their default.
const ConfigKey = "rate_limits"

// Bounds of an override.
const (
	MinWindow = time.Second
	MaxWindow = 24 * time.Hour
	MaxMax    = 1_000_000
)

// Limit is at most Max hits per Window.
type Limit struct {
	Max    int
	Window time.Duration
}

// Override is one scope's entry in the config. WindowSeconds 0 keeps the
// default window.
type Override struct {
	Max           int `json:"max"`
	WindowSeconds int `json:"window_seconds,omitempty"`
}

// Info describes a declared limit for the dashboard.
type Info struct {
	Scope string `json:"scope"`
	// Per is whom it counts: "user" or "ip".
	Per                  string `json:"per"`
	DefaultMax           int    `json:"default_max"`
	DefaultWindowSeconds int    `json:"default_window_seconds"`
	// Max and WindowSeconds are what applies now.
	Max           int  `json:"max"`
	WindowSeconds int  `json:"window_seconds"`
	Overridden    bool `json:"overridden"`
}

type declared struct {
	per string
	def Limit
}

type parsed struct {
	raw       string
	overrides map[string]Override
}

// Catalog records declared limits and resolves them against the overrides.
// It is safe for concurrent use.
type Catalog struct {
	mu       sync.RWMutex
	declared map[string]declared
	source   func() string // the raw config value; nil: no overrides
	cache    atomic.Pointer[parsed]
}

func NewCatalog() *Catalog {
	return &Catalog{declared: map[string]declared{}}
}

// Declare records a limit. A scope used on several routes is declared once:
// the first declaration wins (they share one count anyway).
func (c *Catalog) Declare(scope, per string, def Limit) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.declared[scope]; !ok {
		c.declared[scope] = declared{per: per, def: def}
	}
}

// Known reports whether a scope was declared.
func (c *Catalog) Known(scope string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	_, ok := c.declared[scope]
	return ok
}

// UseOverrides sets where overrides are read from, on every request, so a
// config change applies at once. The value is parsed again only when it
// changes.
func (c *Catalog) UseOverrides(source func() string) {
	c.source = source
}

// Resolve returns the limit that applies to scope: its override, or def.
func (c *Catalog) Resolve(scope string, def Limit) Limit {
	o, ok := c.overrides()[scope]
	if !ok {
		return def
	}
	return apply(def, o)
}

// List returns every declared limit, by scope.
func (c *Catalog) List() []Info {
	overrides := c.overrides()
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]Info, 0, len(c.declared))
	for scope, d := range c.declared {
		eff := d.def
		o, overridden := overrides[scope]
		if overridden {
			eff = apply(d.def, o)
		}
		out = append(out, Info{
			Scope: scope, Per: d.per,
			DefaultMax: d.def.Max, DefaultWindowSeconds: int(d.def.Window / time.Second),
			Max: eff.Max, WindowSeconds: int(eff.Window / time.Second), Overridden: overridden,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Scope < out[j].Scope })
	return out
}

func apply(def Limit, o Override) Limit {
	l := Limit{Max: o.Max, Window: def.Window}
	if o.WindowSeconds > 0 {
		l.Window = time.Duration(o.WindowSeconds) * time.Second
	}
	return l
}

// overrides returns the current overrides, parsing the config only when it
// changed. A value that does not parse (it is validated when saved, so this
// means it was edited in the database) is ignored as a whole and logged.
func (c *Catalog) overrides() map[string]Override {
	if c == nil || c.source == nil {
		return nil
	}
	raw := c.source()
	if p := c.cache.Load(); p != nil && p.raw == raw {
		return p.overrides
	}
	o, err := ParseOverrides(raw, nil)
	if err != nil {
		logger.Warn("config ignored", "key", ConfigKey, "error", err)
		o = nil
	}
	c.cache.Store(&parsed{raw: raw, overrides: o})
	return o
}

// ParseOverrides reads and checks the config value. known, when given,
// refuses scopes the app does not declare (a typo would silently do nothing).
// An empty value means no overrides.
func ParseOverrides(raw string, known func(scope string) bool) (map[string]Override, error) {
	if raw == "" || raw == "null" {
		return nil, nil
	}
	var entries map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &entries); err != nil || entries == nil {
		return nil, fmt.Errorf(`must be an object like {"scope": {"max": 30, "window_seconds": 60}}`)
	}
	o := make(map[string]Override, len(entries))
	for scope, entry := range entries {
		// Unknown fields are refused: {"window": "1m"} must not pass as "no change".
		dec := json.NewDecoder(bytes.NewReader(entry))
		dec.DisallowUnknownFields()
		var v Override
		if err := dec.Decode(&v); err != nil {
			return nil, fmt.Errorf(`%s: must be like {"max": 30, "window_seconds": 60}`, scope)
		}
		o[scope] = v
	}
	for scope, v := range o {
		if known != nil && !known(scope) {
			return nil, fmt.Errorf("unknown scope %q", scope)
		}
		if v.Max < 1 || v.Max > MaxMax {
			return nil, fmt.Errorf("%s: max must be between 1 and %d", scope, MaxMax)
		}
		if v.WindowSeconds != 0 {
			w := time.Duration(v.WindowSeconds) * time.Second
			if w < MinWindow || w > MaxWindow {
				return nil, fmt.Errorf("%s: window_seconds must be between %d and %d", scope, int(MinWindow/time.Second), int(MaxWindow/time.Second))
			}
		}
	}
	return o, nil
}
