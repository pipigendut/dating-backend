package email

import (
	"context"
	"log"

	"github.com/google/uuid"
)

// logSender writes emails to the server log: in development, codes and links
// can be read there without any provider account.
type logSender struct{}

// NewLog returns the log provider. Never register it in production: it would
// print one-time codes to the log.
func NewLog() Sender { return logSender{} }

func (logSender) Code() string { return Log }

func (logSender) Send(_ context.Context, m Message) (string, error) {
	log.Printf("[email:log] to=%s category=%s subject=%q\n%s", m.To, m.Category, m.Subject, m.Text)
	return "log-" + uuid.NewString(), nil
}
