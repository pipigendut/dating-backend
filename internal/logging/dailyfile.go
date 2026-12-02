package logging

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// dailyFile writes to <dir>/<prefix>-YYYY-MM-DD.log, a new file each day
// (local time), and removes that prefix's files older than keepDays.
type dailyFile struct {
	dir, prefix string
	keepDays    int

	mu   sync.Mutex
	day  string
	file *os.File
	now  func() time.Time
}

func newDailyFile(dir, prefix string, keepDays int) (*dailyFile, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("logging: %w", err)
	}
	f := &dailyFile{dir: dir, prefix: prefix, keepDays: keepDays, now: time.Now}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.open(); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *dailyFile) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.now().Format(time.DateOnly) != f.day {
		if err := f.open(); err != nil {
			return 0, err
		}
	}
	return f.file.Write(p)
}

func (f *dailyFile) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.file == nil {
		return nil
	}
	err := f.file.Close()
	f.file = nil
	return err
}

// open switches to today's file and removes the old ones. Called with mu held.
func (f *dailyFile) open() error {
	day := f.now().Format(time.DateOnly)
	file, err := os.OpenFile(f.path(day), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("logging: %w", err)
	}
	if f.file != nil {
		_ = f.file.Close()
	}
	f.file, f.day = file, day
	f.prune()
	return nil
}

func (f *dailyFile) path(day string) string {
	return filepath.Join(f.dir, f.prefix+"-"+day+".log")
}

// prune removes this prefix's files of days before the kept ones.
func (f *dailyFile) prune() {
	matches, _ := filepath.Glob(filepath.Join(f.dir, f.prefix+"-*.log"))
	sort.Strings(matches)
	oldest := f.now().AddDate(0, 0, -(f.keepDays - 1)).Format(time.DateOnly)
	for _, m := range matches {
		day := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(m), f.prefix+"-"), ".log")
		if len(day) == len(time.DateOnly) && day < oldest {
			_ = os.Remove(m)
		}
	}
}
