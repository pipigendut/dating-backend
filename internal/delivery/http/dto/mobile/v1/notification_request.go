package dtov1

import "github.com/google/uuid"

type NotificationSettingRequest struct {
	NotificationSettingID uuid.UUID `json:"notification_setting_id" binding:"required"`
	IsEnable              bool      `json:"is_enable"`
}
