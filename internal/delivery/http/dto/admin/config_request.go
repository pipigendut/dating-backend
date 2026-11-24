package admindto

import (
	"encoding/json"
)

type UpdateConfigRequest struct {
	Value json.RawMessage `json:"value" binding:"required" swaggertype:"object"`
}
