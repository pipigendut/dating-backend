package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDailyFileRollsOverAndKeepsDays(t *testing.T) {
	dir := t.TempDir()
	day := time.Date(2026, 12, 1, 23, 59, 0, 0, time.Local)
	// Files of old days, one of them past the kept days.
	for _, d := range []string{"2026-11-20", "2026-11-28"} {
		if err := os.WriteFile(filepath.Join(dir, "app-"+d+".log"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f := &dailyFile{dir: dir, prefix: "app", keepDays: 7, now: func() time.Time { return day }}
	if err := f.open(); err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write([]byte("one\n"))
	day = day.Add(2 * time.Minute) // past midnight
	_, _ = f.Write([]byte("two\n"))
	_ = f.Close()

	read := func(d string) string {
		b, _ := os.ReadFile(filepath.Join(dir, "app-"+d+".log"))
		return string(b)
	}
	if read("2026-12-01") != "one\n" || read("2026-12-02") != "two\n" {
		t.Fatalf("days = %q / %q", read("2026-12-01"), read("2026-12-02"))
	}
	if _, err := os.Stat(filepath.Join(dir, "app-2026-11-20.log")); !os.IsNotExist(err) {
		t.Fatal("a file past the kept days was not removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "app-2026-11-28.log")); err != nil {
		t.Fatal("a kept day was removed")
	}
}

func TestSetupWritesFilesPerDayWithTheRequest(t *testing.T) {
	dir := t.TempDir()
	closeLogs, err := Setup(Config{Level: slog.LevelInfo, JSON: true, Dir: dir, RetentionDays: 3})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = closeLogs() }()
	ctx := WithUserID(Continue(context.Background(), "9ebf122f-a057-400f-82a5-95a3082d9e6b"), "user-1")
	log := Component("payments")
	log.InfoContext(ctx, "order created", "order", "SWP-1")
	log.ErrorContext(ctx, "charge refused", "status", 403)
	log.Debug("not written at info")

	today := time.Now().Format(time.DateOnly)
	lines := func(prefix string) []map[string]any {
		b, _ := os.ReadFile(filepath.Join(dir, prefix+"-"+today+".log"))
		var out []map[string]any
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			if l == "" {
				continue
			}
			var m map[string]any
			if err := json.Unmarshal([]byte(l), &m); err != nil {
				t.Fatalf("not JSON: %q", l)
			}
			out = append(out, m)
		}
		return out
	}
	all := lines("app")
	if len(all) != 2 {
		t.Fatalf("app has %d lines; want 2 (debug is not written at info)", len(all))
	}
	e := all[1]
	if e["msg"] != "charge refused" || e["component"] != "payments" || e["uuid"] != "9ebf122f-a057-400f-82a5-95a3082d9e6b" || e["user_id"] != "user-1" || e["level"] != "ERROR" {
		t.Fatalf("error line = %v", e)
	}
	if _, err := os.Stat(filepath.Join(dir, "error-"+today+".log")); !os.IsNotExist(err) {
		t.Fatal("a separate error file was written")
	}
}

func TestTextLineIsReadable(t *testing.T) {
	var b bytes.Buffer
	l := slog.New(&contextHandler{newTextHandler(&b, slog.LevelInfo)}).With("component", "payments")
	l.ErrorContext(Continue(context.Background(), "9ebf122f-a057-400f-82a5-95a3082d9e6b"), "charge refused", "order", "SWP-1", "error", "Access denied")
	line := b.String()
	for _, want := range []string{"ERROR", "payments: charge refused", "order=SWP-1", `error="Access denied"`, "9ebf122f-a057-400f-82a5-95a3082d9e6b"} {
		if !strings.Contains(line, want) {
			t.Fatalf("line %q lacks %q", line, want)
		}
	}
	level, id, component := strings.Index(line, "ERROR"), strings.Index(line, "9ebf122f"), strings.Index(line, "payments:")
	if level >= id || id >= component {
		t.Fatalf("the uuid is not right after the level: %q", line)
	}
}

// The JSON line's keys come in a fixed order: the uuid right after the level.
func TestJSONKeyOrder(t *testing.T) {
	var b bytes.Buffer
	l := slog.New(&contextHandler{newJSONHandler(&b, slog.LevelInfo)}).With("component", "http")
	ctx := WithUserID(Continue(context.Background(), "9ebf122f-a057-400f-82a5-95a3082d9e6b"), "user-1")
	l.WarnContext(ctx, "POST /x", "status", 502, "latency", 1500*time.Millisecond)
	line := b.String()
	order := []string{`"time":`, `"level":"WARN"`, `"uuid":"9ebf122f`, `"component":"http"`, `"msg":"POST /x"`, `"status":502`, `"latency":"1.5s"`, `"user_id":"user-1"`}
	at := -1
	for _, k := range order {
		i := strings.Index(line, k)
		if i <= at {
			t.Fatalf("%s out of order in %s", k, line)
		}
		at = i
	}
}

// Work started anywhere (a scheduled run, a message) gets its own uuid; a
// valid one handed on is kept.
func TestStartAndContinue(t *testing.T) {
	a, b := UUID(Start(context.Background())), UUID(Start(context.Background()))
	if a == "" || a == b {
		t.Fatalf("Start gave %q and %q", a, b)
	}
	if got := UUID(Continue(context.Background(), a)); got != a {
		t.Fatalf("Continue lost the uuid: %q", got)
	}
	if got := UUID(Continue(context.Background(), "nope")); got == "nope" || got == "" {
		t.Fatalf("Continue kept a non-UUID: %q", got)
	}
}

// A log directory that cannot be written does not stop the server: it logs
// to the console only.
func TestUnusableLogDirIsNotFatal(t *testing.T) {
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	closeLogs, err := Setup(Config{Level: slog.LevelInfo, JSON: true, Dir: filepath.Join(file, "logs"), RetentionDays: 3})
	if err != nil || closeLogs == nil {
		t.Fatalf("Setup = %v", err)
	}
	_ = closeLogs()
}
