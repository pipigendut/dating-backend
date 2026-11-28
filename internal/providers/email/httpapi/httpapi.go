// Package httpapi is what the email providers' HTTP adapters share: a JSON
// POST, and telling a refusal that retrying cannot fix from one it can.
package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/pipigendut/dating-backend/internal/providers/email"
)

// Client is the HTTP client adapters use by default.
var Client = &http.Client{Timeout: 15 * time.Second}

// PostJSON sends body to url and decodes a 2xx answer into out (when not nil).
// A 4xx other than 408 and 429 is permanent: the provider refused this
// message as it is. Everything else (5xx, 429, timeouts) may pass on retry.
func PostJSON(ctx context.Context, client *http.Client, url string, header http.Header, body, out any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return email.Permanent(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return email.Permanent(err)
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		err := fmt.Errorf("status %d: %s", resp.StatusCode, bytes.TrimSpace(raw))
		if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusRequestTimeout && resp.StatusCode != http.StatusTooManyRequests {
			return email.Permanent(err)
		}
		return err
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			// Sent: only the answer is unreadable. Do not send again.
			return email.Permanent(fmt.Errorf("reading the answer: %w", err))
		}
	}
	return nil
}
