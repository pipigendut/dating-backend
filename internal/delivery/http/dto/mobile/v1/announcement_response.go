package dtov1

// AnnouncementResponse is one announcement to show. The CTA fields are both
// set or both null; cta_target is an app:// destination (app://events,
// app://event/{id}, app://plans, app://likes, app://redeem, app://profile) or
// an https:// URL.
type AnnouncementResponse struct {
	ID        string  `json:"id" example:"uuid"`
	Title     string  `json:"title" example:"Speed dating is here"`
	Body      string  `json:"body" example:"Join our first event in Jakarta this Saturday."`
	ImageURL  *string `json:"image_url" example:"https://cdn.example.com/announcement.jpg"`
	CTALabel  *string `json:"cta_label" example:"See events"`
	CTATarget *string `json:"cta_target" example:"app://events"`
}
