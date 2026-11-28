package admindto

// MetaResponse lists the fixed choices the dashboard's forms offer.
type MetaResponse struct {
	Permissions     any      `json:"permissions"`
	ConsumableTypes []string `json:"consumable_types"`
	DurationTypes   []string `json:"duration_types"`
	// AnnouncementFrequencies and AnnouncementAudiences are the choices of
	// an announcement; AnnouncementAppTargets the in-app destinations of its
	// button ({id} stands for an ID), besides https:// URLs.
	AnnouncementFrequencies []string `json:"announcement_frequencies"`
	AnnouncementAudiences   []string `json:"announcement_audiences"`
	AnnouncementAppTargets  []string `json:"announcement_app_targets"`
	MediaPurposes           []string `json:"media_purposes"`
}
