// Package logging is the server's logger: structured (log/slog), with a
// level on every line, the piece of work it belongs to, and files kept per
// day.
//
// Where lines go:
//   - the console (stdout): readable text in development, JSON lines in
//     production (where docker or a log shipper collects them);
//   - when LOG_DIR is set, one file per day in it, app-YYYY-MM-DD.log, as
//     JSON lines; files older than LOG_RETENTION_DAYS are removed. Problems
//     are found by level (jq 'select(.level=="ERROR")').
//
// Every piece of work has a uuid, carried by its context and written right
// after the level on each of its lines: an HTTP request (its X-Request-ID),
// a run of a scheduled job, a queued task (it keeps the uuid of the work
// that queued it), a WebSocket message. Start gives a context one; lines
// written with it (InfoContext, ErrorContext...) carry it, with who is
// signed in (user_id, or admin_id on the dashboard). The standard library's
// log package is routed here too.
package logging

import (
	"context"
	"io"
	"log"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/google/uuid"
)

// Config is how the logger is set up; ConfigFromEnv reads it.
type Config struct {
	// Level is the lowest level written: debug, info, warn or error.
	Level slog.Level
	// JSON writes the console as JSON lines instead of readable text.
	JSON bool
	// Dir, when set, keeps a file per day there.
	Dir string
	// RetentionDays is how many days of files are kept.
	RetentionDays int
}

// ConfigFromEnv reads LOG_LEVEL (info), LOG_FORMAT (text in development,
// json otherwise), LOG_DIR (none) and LOG_RETENTION_DAYS (14).
func ConfigFromEnv(development bool) Config {
	cfg := Config{Level: slog.LevelInfo, JSON: !development, Dir: os.Getenv("LOG_DIR"), RetentionDays: 14}
	if lvl := os.Getenv("LOG_LEVEL"); lvl != "" {
		_ = cfg.Level.UnmarshalText([]byte(lvl))
	}
	switch strings.ToLower(os.Getenv("LOG_FORMAT")) {
	case "json":
		cfg.JSON = true
	case "text":
		cfg.JSON = false
	}
	if days, err := strconv.Atoi(os.Getenv("LOG_RETENTION_DAYS")); err == nil && days > 0 {
		cfg.RetentionDays = days
	}
	return cfg
}

// Setup makes the logger the default (slog and the log package) and
// returns a function closing its files.
func Setup(cfg Config) (func() error, error) {
	var console slog.Handler
	if cfg.JSON {
		console = newJSONHandler(os.Stdout, cfg.Level)
	} else {
		console = newTextHandler(os.Stdout, cfg.Level)
	}
	handlers := []slog.Handler{console}
	var closers []io.Closer
	if cfg.Dir != "" {
		file, err := newDailyFile(cfg.Dir, "app", cfg.RetentionDays)
		if err != nil {
			// Without its files the server still logs to the console: better
			// than not starting.
			slog.New(console).Warn("log files unavailable, logging to the console only", "dir", cfg.Dir, "error", err)
		} else {
			closers = append(closers, file)
			handlers = append(handlers, newJSONHandler(file, cfg.Level))
		}
	}
	root := &contextHandler{fanout(handlers)}
	current.Store(&handlerBox{root})
	slog.SetDefault(slog.New(root))
	// What still uses the log package is written at info, without its own
	// date prefix (the handler adds the time).
	log.SetFlags(0)
	return func() error {
		for _, c := range closers {
			_ = c.Close()
		}
		return nil
	}, nil
}

// Component is the logger of one part of the server: its lines carry
// component=name (payments, chat, auth...). It may be made before Setup (as
// a package variable): it writes through whatever Setup installed.
func Component(name string) *slog.Logger {
	return slog.New(&deferred{attrs: []slog.Attr{slog.String("component", name)}})
}

type handlerBox struct{ h slog.Handler }

// current is the handler Setup installed; until then, slog's default.
var current atomic.Pointer[handlerBox]

func active() slog.Handler {
	if b := current.Load(); b != nil {
		return b.h
	}
	return slog.Default().Handler()
}

// deferred resolves the active handler when a line is written.
type deferred struct {
	attrs []slog.Attr
	group string
}

func (d *deferred) resolve() slog.Handler {
	h := active().WithAttrs(d.attrs)
	if d.group != "" {
		h = h.WithGroup(d.group)
	}
	return h
}

func (d *deferred) Enabled(ctx context.Context, l slog.Level) bool {
	return active().Enabled(ctx, l)
}

func (d *deferred) Handle(ctx context.Context, r slog.Record) error {
	return d.resolve().Handle(ctx, r)
}

func (d *deferred) WithAttrs(attrs []slog.Attr) slog.Handler {
	if d.group != "" {
		return &wrapped{d.resolve().WithAttrs(attrs)}
	}
	return &deferred{attrs: append(append([]slog.Attr{}, d.attrs...), attrs...)}
}

func (d *deferred) WithGroup(name string) slog.Handler {
	if d.group != "" {
		name = d.group + "." + name
	}
	return &deferred{attrs: d.attrs, group: name}
}

// wrapped is an already resolved handler (rare: attributes after a group).
type wrapped struct{ slog.Handler }

type ctxKey int

const (
	uuidKey ctxKey = iota
	userIDKey
	adminIDKey
)

// Start returns ctx for a new piece of work (a scheduled run, a WebSocket
// message...): it carries a new uuid.
func Start(ctx context.Context) context.Context {
	return context.WithValue(ctx, uuidKey, uuid.NewString())
}

// Continue returns ctx carrying id when it is a UUID (from a header, a
// queued task), so the work goes on under it; otherwise a new uuid.
func Continue(ctx context.Context, id string) context.Context {
	if _, err := uuid.Parse(id); err != nil {
		return Start(ctx)
	}
	return context.WithValue(ctx, uuidKey, id)
}

// UUID is the uuid of the work ctx belongs to, or "".
func UUID(ctx context.Context) string {
	id, _ := ctx.Value(uuidKey).(string)
	return id
}

// WithUserID returns ctx carrying the signed-in user's id.
func WithUserID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, userIDKey, id)
}

// WithAdminID returns ctx carrying the signed-in admin's id (the dashboard).
func WithAdminID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, adminIDKey, id)
}

// contextHandler adds the uuid and who is signed in, from the context a line is
// written with.
type contextHandler struct{ slog.Handler }

func (h *contextHandler) Handle(ctx context.Context, r slog.Record) error {
	if ctx != nil {
		if id := UUID(ctx); id != "" {
			r.AddAttrs(slog.String("uuid", id))
		}
		if id, _ := ctx.Value(userIDKey).(string); id != "" {
			r.AddAttrs(slog.String("user_id", id))
		}
		if id, _ := ctx.Value(adminIDKey).(string); id != "" {
			r.AddAttrs(slog.String("admin_id", id))
		}
	}
	return h.Handler.Handle(ctx, r)
}

func (h *contextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &contextHandler{h.Handler.WithAttrs(attrs)}
}

func (h *contextHandler) WithGroup(name string) slog.Handler {
	return &contextHandler{h.Handler.WithGroup(name)}
}

// Fatal writes an error and stops the server: for what it cannot start
// without (a database, a required setting).
func Fatal(msg string, args ...any) {
	slog.Error(msg, args...)
	os.Exit(1)
}

// MaskEmail is an email address as logs show it: its first letter and its
// domain ("a***@example.com"), enough to tell whose without exposing it.
func MaskEmail(addr string) string {
	at := strings.LastIndex(addr, "@")
	if at < 1 {
		return "***"
	}
	return addr[:1] + "***" + addr[at:]
}
