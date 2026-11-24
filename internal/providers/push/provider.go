// Package push sends push notifications to user devices.
package push

import "context"

// Sender delivers a push notification. The fcm sub-package implements it with
// Firebase Cloud Messaging.
type Sender interface {
	SendToToken(ctx context.Context, token string, title, body string, data map[string]string) error
	SendMulticast(ctx context.Context, tokens []string, title, body string, data map[string]string) error
}
