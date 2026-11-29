// Package mailpit sends email to a Mailpit server (mailpit.axllent.org), which
// catches it instead of delivering it: in development every email, codes
// included, can be read in Mailpit's inbox.
package mailpit

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/pipigendut/dating-backend/internal/providers/email"
	"github.com/pipigendut/dating-backend/internal/providers/email/httpapi"
)

type Config struct {
	// URL is Mailpit's web address, e.g. http://localhost:8025.
	URL    string
	From   email.From
	Client *http.Client
}

type sender struct{ cfg Config }

func New(cfg Config) email.Sender {
	cfg.URL = strings.TrimRight(cfg.URL, "/")
	if cfg.Client == nil {
		cfg.Client = httpapi.Client
	}
	return &sender{cfg: cfg}
}

func (s *sender) Code() string { return email.Mailpit }

type address struct {
	Email string `json:"Email"`
	Name  string `json:"Name,omitempty"`
}

type request struct {
	From    address   `json:"From"`
	To      []address `json:"To"`
	Subject string    `json:"Subject"`
	HTML    string    `json:"HTML,omitempty"`
	Text    string    `json:"Text,omitempty"`
	Tags    []string  `json:"Tags,omitempty"`
}

// Send uses Mailpit's send API (POST /api/v1/send).
func (s *sender) Send(ctx context.Context, m email.Message) (string, error) {
	body := request{
		From:    address{Email: s.cfg.From.Address, Name: s.cfg.From.Name},
		To:      []address{{Email: m.To, Name: m.ToName}},
		Subject: m.Subject,
		HTML:    m.HTML,
		Text:    m.Text,
	}
	if m.Category != "" {
		body.Tags = []string{m.Category}
	}
	var out struct {
		ID string `json:"ID"`
	}
	if err := httpapi.PostJSON(ctx, s.cfg.Client, s.cfg.URL+"/api/v1/send", nil, body, &out); err != nil {
		return "", fmt.Errorf("mailpit: %w", err)
	}
	return out.ID, nil
}
