package dtov1

import "github.com/google/uuid"

type NotificationSettingResponse struct {
	ID           uuid.UUID `json:"id"`
	Type         string    `json:"type"`
	Title        string    `json:"title"`
	Description  string    `json:"description"`
	IsEnable     bool      `json:"is_enable"`
	IsUserEnable bool      `json:"is_user_enable"`
}
