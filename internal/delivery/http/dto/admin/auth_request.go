package admindto

type LoginRequest struct {
	Email    string `json:"email" binding:"required" example:"admin@swipee.app"`
	Password string `json:"password" binding:"required"`
}

type RefreshRequest struct {
	RefreshToken string `json:"refresh_token" binding:"required"`
}

type ChangePasswordRequest struct {
	CurrentPassword string `json:"current_password" binding:"required"`
	NewPassword     string `json:"new_password" binding:"required"`
}

// TwoFactorSetupRequest starts 2FA setup during sign-in.
type TwoFactorSetupRequest struct {
	MFAToken string `json:"mfa_token" binding:"required"`
}

// TwoFactorActivateRequest confirms setup with a code from the authenticator.
type TwoFactorActivateRequest struct {
	MFAToken string `json:"mfa_token" binding:"required"`
	Code     string `json:"code" binding:"required" example:"123456"`
}

// TwoFactorVerifyRequest finishes sign-in with a code, or a recovery code.
type TwoFactorVerifyRequest struct {
	MFAToken     string `json:"mfa_token" binding:"required"`
	Code         string `json:"code" example:"123456"`
	RecoveryCode string `json:"recovery_code" example:"K7QM-2XRA-PZ4D"`
}

// RecoveryCodesRequest asks for new recovery codes, proven with a current code.
type RecoveryCodesRequest struct {
	Code string `json:"code" binding:"required" example:"123456"`
}
