package admindto

type RejectVerificationRequest struct {
	Note string `json:"note" binding:"required"`
}
