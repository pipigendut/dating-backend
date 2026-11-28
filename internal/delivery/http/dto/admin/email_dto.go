package admindto

// TestEmailRequest sends the test email to check an email provider.
type TestEmailRequest struct {
	To string `json:"to" binding:"required,email" example:"admin@swipee.app"`
	// Provider is the one to test; empty for the selected email_provider.
	Provider string `json:"provider" example:"resend"`
}

// TestEmailResponse is the provider that sent and its ID of the message.
type TestEmailResponse struct {
	Provider  string `json:"provider" example:"resend"`
	MessageID string `json:"message_id"`
}
