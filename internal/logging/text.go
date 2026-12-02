package logging

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"
)

// textHandler writes lines for a person reading a terminal:
//
//	15:04:19.123 WARN  9ebf122f-… payments: charge refused  order=SWP-… user_id=…
//
// The level is coloured, the uuid follows it, the component leads the
// message, and who made it (user_id, admin_id) comes last.
type textHandler struct {
	w     io.Writer
	mu    *sync.Mutex
	level slog.Leveler
	attrs []slog.Attr
	group string
}

func newTextHandler(w io.Writer, level slog.Leveler) *textHandler {
	return &textHandler{w: w, mu: &sync.Mutex{}, level: level}
}

func (h *textHandler) Enabled(_ context.Context, l slog.Level) bool { return l >= h.level.Level() }

const (
	reset  = "\033[0m"
	dim    = "\033[2m"
	red    = "\033[31m"
	yellow = "\033[33m"
	blue   = "\033[34m"
	gray   = "\033[90m"
)

func levelText(l slog.Level) string {
	switch {
	case l >= slog.LevelError:
		return red + "ERROR" + reset
	case l >= slog.LevelWarn:
		return yellow + "WARN " + reset
	case l >= slog.LevelInfo:
		return blue + "INFO " + reset
	}
	return gray + "DEBUG" + reset
}

func (h *textHandler) Handle(_ context.Context, r slog.Record) error {
	all := append([]slog.Attr{}, h.attrs...)
	r.Attrs(func(a slog.Attr) bool {
		all = append(all, h.grouped(a))
		return true
	})
	f := sortFields(all)

	var b bytes.Buffer
	b.WriteString(dim + r.Time.Format("15:04:05.000") + reset + " ")
	b.WriteString(levelText(r.Level) + " ")
	if f.uuid != "" {
		b.WriteString(gray + f.uuid + reset + " ")
	}
	if f.component != "" {
		b.WriteString(f.component + ": ")
	}
	b.WriteString(r.Message)
	if len(f.rest) > 0 {
		b.WriteString(" ")
	}
	for _, a := range f.rest {
		b.WriteString(" ")
		writeAttr(&b, a)
	}
	for _, a := range f.last {
		b.WriteString(" " + gray + a.Key + "=" + a.Value.String() + reset)
	}
	b.WriteByte('\n')

	h.mu.Lock()
	defer h.mu.Unlock()
	_, err := h.w.Write(b.Bytes())
	return err
}

func (h *textHandler) grouped(a slog.Attr) slog.Attr {
	if h.group != "" {
		a.Key = h.group + "." + a.Key
	}
	return a
}

func writeAttr(b *bytes.Buffer, a slog.Attr) {
	v := a.Value.Resolve()
	if v.Kind() == slog.KindGroup {
		for i, g := range v.Group() {
			if i > 0 {
				b.WriteString(" ")
			}
			writeAttr(b, slog.Attr{Key: a.Key + "." + g.Key, Value: g.Value})
		}
		return
	}
	b.WriteString(a.Key + "=" + quote(valueText(v)))
}

func valueText(v slog.Value) string {
	switch v.Kind() {
	case slog.KindDuration:
		return v.Duration().Round(time.Microsecond).String()
	case slog.KindTime:
		return v.Time().Format(time.RFC3339)
	case slog.KindAny:
		if err, ok := v.Any().(error); ok {
			return err.Error()
		}
		return fmt.Sprint(v.Any())
	}
	return v.String()
}

// quote quotes a value with spaces or quotes, so lines split on spaces.
func quote(s string) string {
	if s == "" || strings.ContainsAny(s, " \t\n\"=") {
		return strconv.Quote(s)
	}
	return s
}

func (h *textHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	c := *h
	c.attrs = append(append([]slog.Attr{}, h.attrs...), mapAttrs(attrs, h.grouped)...)
	return &c
}

func (h *textHandler) WithGroup(name string) slog.Handler {
	c := *h
	if c.group != "" {
		name = c.group + "." + name
	}
	c.group = name
	return &c
}

func mapAttrs(attrs []slog.Attr, f func(slog.Attr) slog.Attr) []slog.Attr {
	out := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		out[i] = f(a)
	}
	return out
}
