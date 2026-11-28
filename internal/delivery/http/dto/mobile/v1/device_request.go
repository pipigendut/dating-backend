package dtov1

// SetPushTokenRequest is where this device receives push notifications.
type SetPushTokenRequest struct {
	FCMToken string `json:"fcm_token" binding:"required,max=4096"`
}
