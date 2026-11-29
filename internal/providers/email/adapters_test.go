package email_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/pipigendut/dating-backend/internal/providers/email"
	"github.com/pipigendut/dating-backend/internal/providers/email/brevo"
	"github.com/pipigendut/dating-backend/internal/providers/email/mailpit"
	"github.com/pipigendut/dating-backend/internal/providers/email/resend"
	"github.com/pipigendut/dating-backend/internal/providers/email/zeptomail"
)

var from = email.From{Address: "no-reply@swipee.test", Name: "Swipee"}

var msg = email.Message{To: "ana@example.com", ToName: "Ana", Subject: "Your code", HTML: "<b>123456</b>", Text: "123456", Category: "verification"}

// provider answers like the provider's API and records what it was sent.
type provider struct {
	status int
	answer string
	path   string
	header http.Header
	body   map[string]any
}

func (p *provider) server(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.path, p.header = r.URL.Path, r.Header
		_ = json.NewDecoder(r.Body).Decode(&p.body)
		w.WriteHeader(p.status)
		_, _ = w.Write([]byte(p.answer))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestAdaptersSendWhatTheirAPIsExpect(t *testing.T) {
	cases := []struct {
		name   string
		answer string
		build  func(url string) email.Sender
		check  func(t *testing.T, p *provider)
		wantID string
	}{
		{
			name:   "resend",
			answer: `{"id":"re_1"}`,
			build: func(url string) email.Sender {
				return resend.New(resend.Config{APIKey: "key", From: from, BaseURL: url})
			},
			check: func(t *testing.T, p *provider) {
				if p.path != "/emails" || p.header.Get("Authorization") != "Bearer key" || p.body["from"] != "Swipee <no-reply@swipee.test>" {
					t.Fatalf("path %s, auth %q, from %v", p.path, p.header.Get("Authorization"), p.body["from"])
				}
			},
			wantID: "re_1",
		},
		{
			name:   "zeptomail",
			answer: `{"data":[{"code":"EM_104"}],"message":"OK","request_id":"zm_1"}`,
			build: func(url string) email.Sender {
				// Copied from the dashboard with its prefix.
				return zeptomail.New(zeptomail.Config{APIKey: "Zoho-enczapikey tok", From: from, BaseURL: url})
			},
			check: func(t *testing.T, p *provider) {
				to := p.body["to"].([]any)[0].(map[string]any)["email_address"].(map[string]any)
				if p.path != "/v1.1/email" || p.header.Get("Authorization") != "Zoho-enczapikey tok" || to["address"] != "ana@example.com" || p.body["htmlbody"] != "<b>123456</b>" {
					t.Fatalf("path %s, auth %q, body %v", p.path, p.header.Get("Authorization"), p.body)
				}
			},
			wantID: "zm_1",
		},
		{
			name:   "brevo",
			answer: `{"messageId":"<br_1@smtp-relay>"}`,
			build: func(url string) email.Sender {
				return brevo.New(brevo.Config{APIKey: "key", From: from, BaseURL: url})
			},
			check: func(t *testing.T, p *provider) {
				sender := p.body["sender"].(map[string]any)
				if p.path != "/v3/smtp/email" || p.header.Get("Api-Key") != "key" || sender["email"] != from.Address || p.body["textContent"] != "123456" {
					t.Fatalf("path %s, key %q, body %v", p.path, p.header.Get("Api-Key"), p.body)
				}
			},
			wantID: "<br_1@smtp-relay>",
		},
		{
			name:   "mailpit",
			answer: `{"ID":"mp_1"}`,
			build: func(url string) email.Sender {
				return mailpit.New(mailpit.Config{URL: url + "/", From: from})
			},
			check: func(t *testing.T, p *provider) {
				to := p.body["To"].([]any)[0].(map[string]any)
				sender := p.body["From"].(map[string]any)
				if p.path != "/api/v1/send" || to["Email"] != "ana@example.com" || sender["Email"] != from.Address || p.body["Tags"].([]any)[0] != "verification" {
					t.Fatalf("path %s, body %v", p.path, p.body)
				}
			},
			wantID: "mp_1",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := &provider{status: http.StatusOK, answer: tc.answer}
			s := tc.build(p.server(t))
			id, err := s.Send(context.Background(), msg)
			if err != nil {
				t.Fatal(err)
			}
			if id != tc.wantID {
				t.Fatalf("id = %q, want %q", id, tc.wantID)
			}
			tc.check(t, p)
		})
	}
}

func TestRefusalsThatRetryingCannotFixArePermanent(t *testing.T) {
	cases := []struct {
		status    int
		permanent bool
	}{
		{http.StatusUnprocessableEntity, true}, // invalid address
		{http.StatusUnauthorized, true},        // bad key
		{http.StatusTooManyRequests, false},
		{http.StatusInternalServerError, false},
	}
	for _, tc := range cases {
		p := &provider{status: tc.status, answer: `{"message":"no"}`}
		s := resend.New(resend.Config{APIKey: "key", From: from, BaseURL: p.server(t)})
		_, err := s.Send(context.Background(), msg)
		if err == nil || email.IsPermanent(err) != tc.permanent {
			t.Fatalf("status %d: err = %v, permanent = %v, want %v", tc.status, err, email.IsPermanent(err), tc.permanent)
		}
	}
}

func TestRegistryListsConfiguredProviders(t *testing.T) {
	r := email.NewRegistry(resend.New(resend.Config{APIKey: "k", From: from}), mailpit.New(mailpit.Config{URL: "http://mailpit", From: from}))
	if got := r.Configured(); len(got) != 2 || got[0] != email.Mailpit || got[1] != email.Resend {
		t.Fatalf("configured = %v", got)
	}
	if _, ok := r.Get(email.Brevo); ok {
		t.Fatal("an unconfigured provider was found")
	}
}
