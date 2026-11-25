package admindto

import "github.com/google/uuid"

type DismissReportRequest struct {
	Note string `json:"note" binding:"max=1000"`
}

type ActOnReportRequest struct {
	// UserID is whom to ban: the reported user or a member of the reported group.
	UserID    uuid.UUID `json:"user_id" binding:"required"`
	BanReason string    `json:"ban_reason" binding:"required,max=500"`
	Note      string    `json:"note" binding:"max=1000"`
}
