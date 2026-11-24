package faceverify

import (
	"context"
	"errors"
	"testing"
)

func TestLazyBuildsOnFirstUseAndRetriesFailures(t *testing.T) {
	calls := 0
	fail := true
	l := NewLazy(func() (Provider, error) {
		calls++
		if fail {
			return nil, errors.New("model missing")
		}
		return NewMockProvider(), nil
	})

	if calls != 0 {
		t.Fatalf("built before first use: %d calls", calls)
	}
	if err := l.Close(); err != nil {
		t.Fatalf("Close before load: %v", err)
	}

	if err := l.Load(); err == nil {
		t.Fatal("Load succeeded while build fails")
	}
	if _, err := l.CompareFaces(context.Background(), nil, nil); err == nil {
		t.Fatal("CompareFaces succeeded while build fails")
	}
	if calls != 2 {
		t.Fatalf("failed build was cached: %d calls, want 2", calls)
	}

	fail = false
	if err := l.Load(); err != nil {
		t.Fatalf("Load after files restored: %v", err)
	}
	if err := l.Load(); err != nil {
		t.Fatalf("second Load: %v", err)
	}
	if calls != 3 {
		t.Fatalf("successful build not cached: %d calls, want 3", calls)
	}
}
