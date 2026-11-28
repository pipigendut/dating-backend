package seeds

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/pipigendut/dating-backend/internal/pages"
)

// The starting pages are what an admin's save keeps: saving one unchanged
// in the dashboard changes nothing.
func TestStartingPagesSurviveSanitizing(t *testing.T) {
	for _, c := range appConfigs {
		if !pages.IsPage(c.Key) {
			continue
		}
		var html string
		if err := json.Unmarshal([]byte(c.Value), &html); err != nil || html == "" {
			t.Fatalf("%s: %v", c.Key, err)
		}
		if got := pages.Sanitize(html); got != html {
			t.Errorf("%s changes when sanitized:\n%s", c.Key, firstDiff(html, got))
		}
		for _, kept := range []string{"<h1>", "<mark>"} {
			if c.Key != pages.Help && !strings.Contains(html, kept) {
				t.Errorf("%s lost %s", c.Key, kept)
			}
		}
	}
}

func firstDiff(a, b string) string {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			from := max(0, i-60)
			return "want …" + a[from:min(len(a), i+60)] + "\n got …" + b[from:min(len(b), i+60)]
		}
	}
	return "lengths differ"
}
