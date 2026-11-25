package fcm

import "testing"

// The channel IDs must match the ones the app creates (NotifeeService.ts in
// dating-mobile); Android files an unknown one under a fallback channel.
func TestGetChannelID(t *testing.T) {
	cases := map[string]string{
		"new_match":           "channel_matches",
		"new_like":            "channel_likes",
		"new_crush":           "channel_crushes",
		"new_message":         "channel_messages",
		"verification_result": "channel_account",
		"report_reviewed":     "channel_account",
		"event_invite":        "channel_events",
		"event_match":         "channel_events",
		"event_message":       "channel_events",
		"something_new":       "channel_messages",
	}
	for notifType, want := range cases {
		if got := getChannelID(map[string]string{"notification_type": notifType}); got != want {
			t.Errorf("%s: channel = %s, want %s", notifType, got, want)
		}
	}
	if got := getChannelID(nil); got != "channel_messages" {
		t.Errorf("no type: channel = %s, want channel_messages", got)
	}
}
