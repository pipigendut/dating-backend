package dtov1

import "time"

type CheckEmailResponse struct {
	Exists bool `json:"exists" example:"true"`
	// Methods are how the account signs in: password, google, apple.
	Methods []string `json:"methods" example:"password,google"`
}

// ProviderSignInResponse is a signed-in user (status signed_in) or a sign-up
// to finish after onboarding (status sign_up).
type ProviderSignInResponse struct {
	Status       string                  `json:"status" enums:"signed_in,sign_up"`
	Token        string                  `json:"token,omitempty"`
	RefreshToken string                  `json:"refresh_token,omitempty"`
	User         *OwnProfileResponse     `json:"user,omitempty"`
	Signup       *ProviderSignupResponse `json:"signup,omitempty"`
}

// ProviderSignupResponse is what the provider shared, to prefill onboarding.
type ProviderSignupResponse struct {
	SignupToken string    `json:"signup_token"`
	ExpiresAt   time.Time `json:"expires_at"`
	Email       string    `json:"email"`
	FullName    string    `json:"full_name"`
	Picture     string    `json:"picture"`
}

// AppleNonceResponse is the nonce of one Sign in with Apple request.
type AppleNonceResponse struct {
	// Nonce goes, as is, into the request: nonce of signInAsync on iOS,
	// AppleID.auth.init on the web. It is good for one sign-in.
	Nonce     string    `json:"nonce"`
	ExpiresAt time.Time `json:"expires_at"`
}

// SignInMethodsResponse is the account's ways in, for Settings.
type SignInMethodsResponse struct {
	Email       string                       `json:"email"`
	HasPassword bool                         `json:"has_password"`
	Linked      []LinkedSignInMethodResponse `json:"linked"`
	// Available are the providers the server accepts.
	Available []string `json:"available" example:"google,apple"`
}

type LinkedSignInMethodResponse struct {
	Provider string    `json:"provider" example:"google"`
	Email    string    `json:"email"`
	LinkedAt time.Time `json:"linked_at"`
}

// SignInMethodsErrorResponse is in "errors" when a sign-in or sign-up is
// refused because the email signs in another way.
type SignInMethodsErrorResponse struct {
	Code    string   `json:"code" enums:"email_registered,provider_not_linked,password_not_set"`
	Methods []string `json:"methods"`
}

// AuthResponse is a signed-in user. RefreshToken is left out for the web app,
// which gets it as the httpOnly cookie swipee_refresh.
type AuthResponse struct {
	Token        string             `json:"token" example:"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9..."`
	RefreshToken string             `json:"refresh_token,omitempty" example:"abcdef123456..."`
	User         OwnProfileResponse `json:"user"`
}

// TokenResponse is a refreshed session; the web app's refresh token is the cookie.
type TokenResponse struct {
	Token        string `json:"token" example:"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9..."`
	RefreshToken string `json:"refresh_token,omitempty" example:"abcdef123456..."`
}

// EmailCodeSentResponse says until when the code works and when another can
// be asked. A password_reset request answers the same whether or not the
// email has an account.
type EmailCodeSentResponse struct {
	ExpiresAt time.Time `json:"expires_at"`
	ResendAt  time.Time `json:"resend_at"`
}

// EmailVerifiedResponse carries the token an email sign-up presents.
type EmailVerifiedResponse struct {
	EmailToken string    `json:"email_token"`
	ExpiresAt  time.Time `json:"expires_at"`
}
