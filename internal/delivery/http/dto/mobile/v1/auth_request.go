package dtov1

type CheckEmailRequest struct {
	Email string `json:"email" binding:"required,email" example:"user@example.com"`
}

// PhotoRequest is one entry of a user's photo list. An existing photo is
// referenced by ID; a new one by the MediaID returned from the media upload flow.
type PhotoRequest struct {
	ID      *string `json:"id"`
	MediaID *string `json:"media_id"`
	IsMain  bool    `json:"is_main"`
	Destroy *bool   `json:"_destroy"`
}

type DeviceRequest struct {
	DeviceID    string `json:"device_id" binding:"required"`
	DeviceName  string `json:"device_name"`
	DeviceModel string `json:"device_model"`
	OSVersion   string `json:"os_version"`
	AppVersion  string `json:"app_version"`
	FCMToken    string `json:"fcm_token"`
}

// RegistrationProfileRequest is what onboarding collects, whichever way the
// user signs up.
type RegistrationProfileRequest struct {
	FullName        string          `json:"full_name" binding:"required" example:"John Doe"`
	DateOfBirth     string          `json:"date_of_birth" binding:"required" example:"1995-01-01"`
	Gender          *string         `json:"gender"`
	HeightCM        *int            `json:"height_cm"`
	Bio             *string         `json:"bio" binding:"omitempty,max=500"`
	InterestedIn    *string         `json:"interested_in"`
	LookingFor      *string         `json:"looking_for"`
	LocationCity    *string         `json:"location_city"`
	LocationCountry *string         `json:"location_country"`
	Latitude        *float64        `json:"latitude"`
	Longitude       *float64        `json:"longitude"`
	Interests       *[]string       `json:"interests" binding:"omitempty,min=3,max=5"`
	Languages       *[]string       `json:"languages"`
	Photos          *[]PhotoRequest `json:"photos"`
	// ShowInSwipe: false for people here for events only. Absent means true.
	ShowInSwipe *bool `json:"show_in_swipe"`
}

type RegisterEmailRequest struct {
	Email    string `json:"email" binding:"required,email" example:"user@example.com"`
	Password string `json:"password" binding:"required,min=8" example:"password123"`
	// EmailToken is what POST /auth/email-codes/verify returned for this email.
	EmailToken string `json:"email_token" binding:"required"`
	RegistrationProfileRequest
	Device DeviceRequest `json:"device"`
}

type LoginEmailRequest struct {
	Email    string        `json:"email" binding:"required,email" example:"user@example.com"`
	Password string        `json:"password" binding:"required" example:"password123"`
	Device   DeviceRequest `json:"device"`
}

// ProviderSignInRequest signs in with Google or Apple. The server reads who
// the user is from the verified ID token only.
type ProviderSignInRequest struct {
	// IDToken is the Google ID token or the Apple identity token.
	IDToken string        `json:"id_token" binding:"required"`
	Device  DeviceRequest `json:"device"`
}

// ProviderRegisterRequest finishes a Google or Apple sign-up with the
// signup_token its sign-in returned.
type ProviderRegisterRequest struct {
	SignupToken string `json:"signup_token" binding:"required"`
	RegistrationProfileRequest
	Device DeviceRequest `json:"device"`
}

// RequestEmailCodeRequest emails a code: sign_up before an email sign-up,
// password_reset to choose a new password.
type RequestEmailCodeRequest struct {
	Email   string `json:"email" binding:"required,email" example:"user@example.com"`
	Purpose string `json:"purpose" binding:"required,oneof=sign_up password_reset" enums:"sign_up,password_reset"`
}

// VerifyEmailCodeRequest proves the email of an email sign-up.
type VerifyEmailCodeRequest struct {
	Email string `json:"email" binding:"required,email" example:"user@example.com"`
	Code  string `json:"code" binding:"required,len=6,numeric" example:"123456"`
}

// ResetPasswordRequest sets a new password with a password_reset code.
type ResetPasswordRequest struct {
	Email    string `json:"email" binding:"required,email" example:"user@example.com"`
	Code     string `json:"code" binding:"required,len=6,numeric" example:"123456"`
	Password string `json:"password" binding:"required,min=8" example:"new-password"`
}

// LinkSignInMethodRequest connects a Google or Apple account in Settings.
type LinkSignInMethodRequest struct {
	IDToken string `json:"id_token" binding:"required"`
}

type RefreshTokenRequest struct {
	// RefreshToken is the phones'; the web app's is the swipee_refresh cookie.
	RefreshToken string `json:"refresh_token"`
	DeviceID     string `json:"device_id" binding:"required"`
}

type LogoutRequest struct {
	DeviceID string `json:"device_id" binding:"required"`
}
