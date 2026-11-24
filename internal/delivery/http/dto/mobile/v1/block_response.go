package dtov1

import "time"

// BlockedResponse is one entry of the blocked list.
type BlockedResponse struct {
	Entity    EntityResponse `json:"entity"`
	BlockedAt time.Time      `json:"blocked_at"`
}
