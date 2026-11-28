package admindto

// MetaResponse lists the fixed choices the dashboard's forms offer.
type MetaResponse struct {
	Permissions     any      `json:"permissions"`
	ConsumableTypes []string `json:"consumable_types"`
	// ProductKinds, OrderStatuses, Platforms and MethodGroups are the
	// choices of products and the filters of orders.
	ProductKinds  []string `json:"product_kinds"`
	OrderStatuses []string `json:"order_statuses"`
	Platforms     []string `json:"platforms"`
	MethodGroups  []string `json:"method_groups"`
	// AnnouncementFrequencies and AnnouncementAudiences are the choices of
	// an announcement; AnnouncementAppTargets the in-app destinations of its
	// button ({id} stands for an ID), besides https:// URLs.
	AnnouncementFrequencies []string `json:"announcement_frequencies"`
	AnnouncementAudiences   []string `json:"announcement_audiences"`
	AnnouncementAppTargets  []string `json:"announcement_app_targets"`
	MediaPurposes           []string `json:"media_purposes"`
}
