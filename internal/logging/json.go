package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"
)

// jsonHandler writes one JSON object per line, its keys in a fixed order:
//
//	{"time":…,"level":"WARN","uuid":"9ebf…","component":"payments","msg":"charge refused","order":…,"user_id":…}
//
// Durations are written as text ("1.156s"), errors as their message.
type jsonHandler struct {
	w     io.Writer
	mu    *sync.Mutex
	level slog.Leveler
	attrs []slog.Attr
	group string
}

func newJSONHandler(w io.Writer, level slog.Leveler) *jsonHandler {
	return &jsonHandler{w: w, mu: &sync.Mutex{}, level: level}
}

func (h *jsonHandler) Enabled(_ context.Context, l slog.Level) bool { return l >= h.level.Level() }

func (h *jsonHandler) Handle(_ context.Context, r slog.Record) error {
	all := append([]slog.Attr{}, h.attrs...)
	r.Attrs(func(a slog.Attr) bool {
		all = append(all, h.grouped(a))
		return true
	})
	f := sortFields(all)

	var b bytes.Buffer
	b.WriteByte('{')
	field(&b, "time", r.Time.Format(time.RFC3339Nano), true)
	field(&b, "level", r.Level.String(), false)
	if f.uuid != "" {
		field(&b, keyUUID, f.uuid, false)
	}
	if f.component != "" {
		field(&b, keyComponent, f.component, false)
	}
	field(&b, "msg", r.Message, false)
	for _, a := range append(f.rest, f.last...) {
		field(&b, a.Key, jsonValue(a.Value), false)
	}
	b.WriteString("}\n")

	h.mu.Lock()
	defer h.mu.Unlock()
	_, err := h.w.Write(b.Bytes())
	return err
}

func field(b *bytes.Buffer, key string, value any, first bool) {
	if !first {
		b.WriteByte(',')
	}
	k, _ := json.Marshal(key)
	b.Write(k)
	b.WriteByte(':')
	v, err := json.Marshal(value)
	if err != nil {
		v, _ = json.Marshal(fmt.Sprint(value))
	}
	b.Write(v)
}

func jsonValue(v slog.Value) any {
	v = v.Resolve()
	switch v.Kind() {
	case slog.KindDuration:
		return v.Duration().String()
	case slog.KindTime:
		return v.Time().Format(time.RFC3339Nano)
	case slog.KindGroup:
		m := map[string]any{}
		for _, a := range v.Group() {
			m[a.Key] = jsonValue(a.Value)
		}
		return m
	case slog.KindAny:
		if err, ok := v.Any().(error); ok {
			return err.Error()
		}
		if s, ok := v.Any().(fmt.Stringer); ok {
			return s.String()
		}
		return v.Any()
	}
	return v.Any()
}

func (h *jsonHandler) grouped(a slog.Attr) slog.Attr {
	if h.group != "" {
		a.Key = h.group + "." + a.Key
	}
	return a
}

func (h *jsonHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	c := *h
	c.attrs = append(append([]slog.Attr{}, h.attrs...), mapAttrs(attrs, h.grouped)...)
	return &c
}

func (h *jsonHandler) WithGroup(name string) slog.Handler {
	c := *h
	if c.group != "" {
		name = c.group + "." + name
	}
	c.group = name
	return &c
}
