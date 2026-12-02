// Package fcm implements push.Sender with Firebase Cloud Messaging.
package fcm

import (
	"context"
	"fmt"

	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/messaging"
	"google.golang.org/api/option"

	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/providers/push"
)

var logger = logging.Component("push")

type Client struct {
	app *firebase.App
	msg *messaging.Client
}

func NewClient(serviceAccountPath string) (*Client, error) {
	if serviceAccountPath == "" {
		return nil, fmt.Errorf("FIREBAR_SERVICE_ACCOUNT_PATH is required for FCM")
	}

	opt := option.WithCredentialsFile(serviceAccountPath)
	app, err := firebase.NewApp(context.Background(), nil, opt)
	if err != nil {
		return nil, fmt.Errorf("error initializing firebase app: %v", err)
	}

	msg, err := app.Messaging(context.Background())
	if err != nil {
		return nil, fmt.Errorf("error getting firebase messaging client: %v", err)
	}

	return &Client{
		app: app,
		msg: msg,
	}, nil
}

func getChannelID(data map[string]string) string {
	channelID := "channel_messages"
	if notifType, ok := data["notification_type"]; ok {
		switch notifType {
		case "new_match":
			channelID = "channel_matches"
		case "new_like":
			channelID = "channel_likes"
		case "new_crush":
			channelID = "channel_crushes"
		case "new_message":
			channelID = "channel_messages"
		case "event_invite", "event_matches", "event_comment", "event_results", "event_message",
			"event_request", "event_request_approved", "event_request_rejected":
			// Event notices get their own channel (the app creates it).
			channelID = "channel_events"
		case "verification_result", "report_reviewed":
			// Its own channel, so muting messages does not hide the outcome
			// of a face verification or a report. The app creates it
			// (NotifeeService).
			channelID = "channel_account"
		}
	}
	return channelID
}

// webpush is how browsers get a push: right away, as the phones do. The web
// app's service worker shows the notification from the message itself.
var webpush = &messaging.WebpushConfig{Headers: map[string]string{"Urgency": "high"}}

func (c *Client) SendToToken(ctx context.Context, token string, title, body string, data map[string]string) error {
	message := &messaging.Message{
		Token: token,
		Notification: &messaging.Notification{
			Title: title,
			Body:  body,
		},
		Data: data,
		Android: &messaging.AndroidConfig{
			Priority: "high",
			Notification: &messaging.AndroidNotification{
				Sound:     "default",
				ChannelID: getChannelID(data),
				Tag:       data["conversation_id"],
			},
		},
		APNS: &messaging.APNSConfig{
			Payload: &messaging.APNSPayload{
				Aps: &messaging.Aps{
					Sound:    "default",
					ThreadID: data["conversation_id"],
				},
			},
		},
		Webpush: webpush,
	}

	_, err := c.msg.Send(ctx, message)
	if err != nil {
		logger.WarnContext(ctx, "push failed", "error", err)
		return err
	}

	return nil
}

func (c *Client) SendMulticast(ctx context.Context, tokens []string, title, body string, data map[string]string) error {
	if len(tokens) == 0 {
		return nil
	}

	message := &messaging.MulticastMessage{
		Tokens: tokens,
		Notification: &messaging.Notification{
			Title: title,
			Body:  body,
		},
		Data: data,
		Android: &messaging.AndroidConfig{
			Priority: "high",
			Notification: &messaging.AndroidNotification{
				Sound:     "default",
				ChannelID: getChannelID(data),
				Tag:       data["conversation_id"],
			},
		},
		APNS: &messaging.APNSConfig{
			Payload: &messaging.APNSPayload{
				Aps: &messaging.Aps{
					Sound:    "default",
					ThreadID: data["conversation_id"],
				},
			},
		},
		Webpush: webpush,
	}

	_, err := c.msg.SendEachForMulticast(ctx, message)
	if err != nil {
		logger.WarnContext(ctx, "multicast push failed", "error", err)
		return err
	}

	return nil
}

var _ push.Sender = (*Client)(nil)
