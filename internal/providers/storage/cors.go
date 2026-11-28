package storage

import (
	"context"
	"net/http"
	"time"
)

// CORSRule lets pages at Origins call the bucket from a browser.
type CORSRule struct {
	Origins []string
	Methods []string
	Headers []string
	Expose  []string
	MaxAge  time.Duration
}

// BrowserAccess is implemented by drivers whose bucket CORS rules can be read
// and replaced through the provider's API.
type BrowserAccess interface {
	CORS(ctx context.Context) ([]CORSRule, error)
	// SetCORS replaces every rule on the bucket with rules.
	SetCORS(ctx context.Context, rules []CORSRule) error
}

// WebAppRule is what the web app needs from a bucket: sending files to signed
// upload URLs and reading files through signed URLs.
func WebAppRule(origins []string) CORSRule {
	return CORSRule{
		Origins: origins,
		Methods: []string{http.MethodPut, http.MethodGet, http.MethodHead},
		// The signed headers (Content-Type) plus whatever the browser adds.
		Headers: []string{"*"},
		Expose:  []string{"ETag"},
		MaxAge:  time.Hour,
	}
}
