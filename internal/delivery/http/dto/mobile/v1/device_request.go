package dtov1

type RegisterDeviceRequest struct {
	DeviceID    string `json:"device_id" binding:"required"`
	DeviceName  string `json:"device_name"`
	DeviceModel string `json:"device_model"`
	OSVersion   string `json:"os_version"`
	AppVersion  string `json:"app_version"`
	FCMToken    string `json:"fcm_token"`
}

type DeactivateDeviceRequest struct {
	DeviceID string `json:"device_id" binding:"required"`
}

type UpdateFCMTokenRequest struct {
	DeviceID string `json:"device_id" binding:"required"`
	FCMToken string `json:"fcm_token" binding:"required"`
}
