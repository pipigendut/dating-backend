// Package zeptomail sends email with Zoho ZeptoMail (zeptomail.com).
package zeptomail

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/pipigendut/dating-backend/internal/providers/email"
	"github.com/pipigendut/dating-backend/internal/providers/email/httpapi"
)

// DefaultBaseURL is the US data center; accounts elsewhere use their own
// (https://api.zeptomail.eu, https://api.zeptomail.in, ...).
const DefaultBaseURL = "https://api.zeptomail.com"

type Config struct {
	// APIKey is the Send Mail token, with or without its "Zoho-enczapikey" prefix.
	APIKey  string
	From    email.From
	BaseURL string
	Client  *http.Client // for tests
}

type sender struct{ cfg Config }

func New(cfg Config) email.Sender {
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if cfg.Client == nil {
		cfg.Client = httpapi.Client
	}
	cfg.APIKey = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(cfg.APIKey), "Zoho-enczapikey"))
	return &sender{cfg: cfg}
}

func (s *sender) Code() string { return email.ZeptoMail }

type address struct {
	Address string `json:"address"`
	Name    string `json:"name,omitempty"`
}

type recipient struct {
	EmailAddress address `json:"email_address"`
}

type request struct {
	From     address     `json:"from"`
	To       []recipient `json:"to"`
	Subject  string      `json:"subject"`
	HTMLBody string      `json:"htmlbody,omitempty"`
	TextBody string      `json:"textbody,omitempty"`
}

func (s *sender) Send(ctx context.Context, m email.Message) (string, error) {
	body := request{
		From:     address{Address: s.cfg.From.Address, Name: s.cfg.From.Name},
		To:       []recipient{{EmailAddress: address{Address: m.To, Name: m.ToName}}},
		Subject:  m.Subject,
		HTMLBody: m.HTML,
		TextBody: m.Text,
	}
	var out struct {
		RequestID string `json:"request_id"`
	}
	header := http.Header{"Authorization": {"Zoho-enczapikey " + s.cfg.APIKey}}
	if err := httpapi.PostJSON(ctx, s.cfg.Client, s.cfg.BaseURL+"/v1.1/email", header, body, &out); err != nil {
		return "", fmt.Errorf("zeptomail: %w", err)
	}
	return out.RequestID, nil
}
