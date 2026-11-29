// Package email sends email through a provider: Resend, ZeptoMail, Brevo, or
// Mailpit in development.
//
// An adapter is registered only when its credentials are configured
// (environment variables), so secrets never live in the database. Which
// registered provider sends, and which one takes over when it fails, is an app
// config an admin changes from the dashboard (see services.MailService).
package email

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// Message is one email to one recipient.
type Message struct {
	To      string `json:"to"`
	ToName  string `json:"to_name,omitempty"`
	Subject string `json:"subject"`
	HTML    string `json:"html"`
	Text    string `json:"text"`
	// Category groups messages in the provider's dashboard (verification,
	// password_reset, test...).
	Category string `json:"category,omitempty"`
}

// From is the sender every provider uses.
type From struct {
	Address string
	Name    string
}

// Sender is one provider.
type Sender interface {
	// Code names the provider in the email_provider app config.
	Code() string
	// Send delivers m and returns the provider's ID of the message. A
	// *PermanentError means retrying cannot help (the address is invalid, the
	// sender is not verified); any other error may be temporary.
	Send(ctx context.Context, m Message) (string, error)
}

// PermanentError is a refusal that retrying, or another provider, will not
// change for this message.
type PermanentError struct{ Err error }

func (e *PermanentError) Error() string { return e.Err.Error() }
func (e *PermanentError) Unwrap() error { return e.Err }

// Permanent marks err as permanent.
func Permanent(err error) error { return &PermanentError{Err: err} }

// IsPermanent reports whether err is permanent.
func IsPermanent(err error) bool {
	var p *PermanentError
	return errors.As(err, &p)
}

// Provider codes, in the order the dashboard offers them.
const (
	Resend    = "resend"
	ZeptoMail = "zeptomail"
	Brevo     = "brevo"
	// Mailpit catches the email in a local inbox instead of delivering it. It
	// is only registered outside production.
	Mailpit = "mailpit"
)

// Codes lists every provider this server knows, configured or not.
var Codes = []string{Resend, ZeptoMail, Brevo, Mailpit}

// Registry holds the providers whose credentials are configured.
type Registry struct {
	mu      sync.RWMutex
	senders map[string]Sender
}

func NewRegistry(senders ...Sender) *Registry {
	r := &Registry{senders: map[string]Sender{}}
	for _, s := range senders {
		r.Add(s)
	}
	return r
}

// Add registers a provider.
func (r *Registry) Add(s Sender) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.senders[s.Code()]; dup {
		panic(fmt.Sprintf("email: provider %q registered twice", s.Code()))
	}
	r.senders[s.Code()] = s
}

// Get returns a registered provider.
func (r *Registry) Get(code string) (Sender, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.senders[code]
	return s, ok
}

// Configured lists the registered providers, sorted.
func (r *Registry) Configured() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.senders))
	for code := range r.senders {
		out = append(out, code)
	}
	sort.Strings(out)
	return out
}
