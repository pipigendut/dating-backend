package dtov1

type UpdateProfileRequest struct {
	FullName         *string         `json:"full_name"`
	Username         *string         `json:"username"`      // a leading @ and capitals are fine
	DateOfBirth      *string         `json:"date_of_birth"` // YYYY-MM-DD
	Status           *string         `json:"status"`        // onboarding, active
	Gender           *string         `json:"gender"`
	HeightCM         *int            `json:"height_cm"`
	Bio              *string         `json:"bio" binding:"omitempty,max=500"`
	InterestedIn     *string         `json:"interested_in"`
	RelationshipType *string         `json:"relationship_type"`
	LocationCity     *string         `json:"location_city"`
	LocationCountry  *string         `json:"location_country"`
	Latitude         *float64        `json:"latitude"`
	Longitude        *float64        `json:"longitude"`
	Interests        *[]string       `json:"interests" binding:"omitempty,min=3,max=5"`
	Languages        *[]string       `json:"languages"`
	Photos           *[]PhotoRequest `json:"photos"` // List of photo objects
	// ShowInSwipe: in Swipe, or events only (hidden from Swipe).
	ShowInSwipe *bool `json:"show_in_swipe"`
}
