// Package resend sends email with Resend (resend.com).
package resend

import (
	"context"
	"fmt"
	"net/http"

	"github.com/pipigendut/dating-backend/internal/providers/email"
	"github.com/pipigendut/dating-backend/internal/providers/email/httpapi"
)

const defaultBaseURL = "https://api.resend.com"

type Config struct {
	APIKey string
	From   email.From
	// BaseURL and Client are for tests.
	BaseURL string
	Client  *http.Client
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

func (s *sender) Code() string { return email.Resend }

type tag struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type request struct {
	From    string   `json:"from"`
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	HTML    string   `json:"html,omitempty"`
	Text    string   `json:"text,omitempty"`
	Tags    []tag    `json:"tags,omitempty"`
}

func (s *sender) Send(ctx context.Context, m email.Message) (string, error) {
	from := s.cfg.From.Address
	if s.cfg.From.Name != "" {
		from = fmt.Sprintf("%s <%s>", s.cfg.From.Name, s.cfg.From.Address)
	}
	body := request{From: from, To: []string{m.To}, Subject: m.Subject, HTML: m.HTML, Text: m.Text}
	if m.Category != "" {
		body.Tags = []tag{{Name: "category", Value: m.Category}}
	}
	var out struct {
		ID string `json:"id"`
	}
	header := http.Header{"Authorization": {"Bearer " + s.cfg.APIKey}}
	if err := httpapi.PostJSON(ctx, s.cfg.Client, s.cfg.BaseURL+"/emails", header, body, &out); err != nil {
		return "", fmt.Errorf("resend: %w", err)
	}
	return out.ID, nil
}
