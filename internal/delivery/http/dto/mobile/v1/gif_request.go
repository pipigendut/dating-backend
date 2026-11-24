package dtov1

import "github.com/google/uuid"

type SendGifRequest struct {
	ConversationID uuid.UUID `json:"conversation_id" binding:"required"`
	URL            string    `json:"url" binding:"required"`
	Width          int       `json:"width"`
	Height         int       `json:"height"`
}
