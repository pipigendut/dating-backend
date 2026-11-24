package faceverify

import (
	"context"
	"sync"
)

// Lazy is a Provider that builds the real provider the first time it is
// needed. Face verification can run in manual mode, where no provider is used,
// so the ONNX model and runtime library are only required once automatic
// verification is actually used. A failed build is not cached: the next call
// tries again, so restoring the files fixes it without a restart.
type Lazy struct {
	build func() (Provider, error)

	mu sync.Mutex
	p  Provider
}

// NewLazy returns a Provider that calls build on first use.
func NewLazy(build func() (Provider, error)) *Lazy {
	return &Lazy{build: build}
}

// Load builds the provider now if it is not built yet. Call it at startup to
// fail fast when automatic verification is on.
func (l *Lazy) Load() error {
	_, err := l.get()
	return err
}

func (l *Lazy) get() (Provider, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.p != nil {
		return l.p, nil
	}
	p, err := l.build()
	if err != nil {
		return nil, err
	}
	l.p = p
	return p, nil
}

func (l *Lazy) CompareFaces(ctx context.Context, face1, face2 []byte) (float64, error) {
	p, err := l.get()
	if err != nil {
		return 0, err
	}
	return p.CompareFaces(ctx, face1, face2)
}

// Close closes the provider if it was built, and does nothing otherwise.
func (l *Lazy) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.p == nil {
		return nil
	}
	return l.p.Close()
}
