// Package storage abstracts object storage behind named storages, each backed
// by a driver. The rest of the app never talks to a provider SDK directly: it
// asks the Registry for a storage by name and uses the Driver interface.
package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// ErrObjectNotFound is returned by Stat and Open when the key does not exist.
var ErrObjectNotFound = errors.New("storage: object not found")

// ObjectInfo describes a stored object.
type ObjectInfo struct {
	Size        int64
	ContentType string
}

// PutRequest describes a direct upload a client is about to make.
type PutRequest struct {
	Key         string
	ContentType string
	// Size is the exact byte length the client declared. Drivers that can bind
	// it into the signature do so, so a larger body is rejected by the provider.
	Size    int64
	Expires time.Duration
}

// SignedRequest is what the client needs to perform the upload.
type SignedRequest struct {
	URL    string
	Method string
	// Headers the client must send unchanged; they are part of the signature.
	Headers map[string]string
}

// Driver is implemented once per provider family.
type Driver interface {
	PresignPut(ctx context.Context, req PutRequest) (*SignedRequest, error)
	PresignGet(ctx context.Context, key string, expires time.Duration) (string, error)
	Stat(ctx context.Context, key string) (ObjectInfo, error)
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
}

// Storage is one configured bucket: a driver plus how its objects are addressed.
type Storage struct {
	Name   string
	Bucket string
	// PublicBaseURL is the base URL under which objects are publicly readable
	// (the bucket's public URL or a CDN in front of it). Empty means objects are
	// only reachable through signed URLs.
	PublicBaseURL string
	Driver
}

// PublicURL returns the public URL of key, or false when this storage has no
// public base URL.
func (s *Storage) PublicURL(key string) (string, bool) {
	if s.PublicBaseURL == "" {
		return "", false
	}
	return strings.TrimRight(s.PublicBaseURL, "/") + "/" + strings.TrimLeft(key, "/"), true
}

// Registry holds every configured storage by name. Media rows record the name
// of the storage they live in, so files stay readable after the default storage
// for new uploads is switched to another provider.
type Registry struct {
	storages map[string]*Storage
}

func NewRegistry(storages ...*Storage) *Registry {
	r := &Registry{storages: make(map[string]*Storage, len(storages))}
	for _, s := range storages {
		r.storages[s.Name] = s
	}
	return r
}

func (r *Registry) Get(name string) (*Storage, error) {
	if r == nil {
		return nil, fmt.Errorf("storage %q is not configured", name)
	}
	s, ok := r.storages[name]
	if !ok {
		return nil, fmt.Errorf("storage %q is not configured", name)
	}
	return s, nil
}

// Names lists the configured storages in a stable order.
func (r *Registry) Names() []string {
	if r == nil {
		return nil
	}
	names := make([]string, 0, len(r.storages))
	for name := range r.storages {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
