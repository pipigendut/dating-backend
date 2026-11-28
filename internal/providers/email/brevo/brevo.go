// Package brevo sends email with Brevo's transactional API (brevo.com).
package brevo

import (
	"context"
	"fmt"
	"net/http"

	"github.com/pipigendut/dating-backend/internal/providers/email"
	"github.com/pipigendut/dating-backend/internal/providers/email/httpapi"
)

const defaultBaseURL = "https://api.brevo.com"

type Config struct {
	APIKey  string
	From    email.From
	BaseURL string       // for tests
	Client  *http.Client // for tests
}

type sender struct{ cfg Config }

func New(cfg Config) email.Sender {
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultBaseURL
	}
	if cfg.Client == nil {
		cfg.Client = httpapi.Client
	}
	return &sender{cfg: cfg}
}

func (s *sender) Code() string { return email.Brevo }

type contact struct {
	Email string `json:"email"`
	Name  string `json:"name,omitempty"`
}

type request struct {
	Sender      contact   `json:"sender"`
	To          []contact `json:"to"`
	Subject     string    `json:"subject"`
	HTMLContent string    `json:"htmlContent,omitempty"`
	TextContent string    `json:"textContent,omitempty"`
	Tags        []string  `json:"tags,omitempty"`
}

func (s *sender) Send(ctx context.Context, m email.Message) (string, error) {
	body := request{
		Sender:      contact{Email: s.cfg.From.Address, Name: s.cfg.From.Name},
		To:          []contact{{Email: m.To, Name: m.ToName}},
		Subject:     m.Subject,
		HTMLContent: m.HTML,
		TextContent: m.Text,
	}
	if m.Category != "" {
		body.Tags = []string{m.Category}
	}
	var out struct {
		MessageID string `json:"messageId"`
	}
	header := http.Header{"Api-Key": {s.cfg.APIKey}}
	if err := httpapi.PostJSON(ctx, s.cfg.Client, s.cfg.BaseURL+"/v3/smtp/email", header, body, &out); err != nil {
		return "", fmt.Errorf("brevo: %w", err)
	}
	return out.MessageID, nil
}
