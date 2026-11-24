package admindto

// MetaResponse lists the fixed choices the dashboard's forms offer.
type MetaResponse struct {
	Permissions     any      `json:"permissions"`
	ConsumableTypes []string `json:"consumable_types"`
	DurationTypes   []string `json:"duration_types"`
	AdSources       []string `json:"ad_sources"`
	AdPlacements    []string `json:"ad_placements"`
	MediaPurposes   []string `json:"media_purposes"`
}
