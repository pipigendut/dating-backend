package dtov2

// PhotoRequest is one entry of a user's photo list. An existing photo is
// referenced by ID; a new one by the MediaID returned from the media upload flow.
type PhotoRequest struct {
	ID      *string `json:"id"`
	MediaID *string `json:"media_id"`
	IsMain  bool    `json:"is_main"`
	Destroy *bool   `json:"destroy"`
}

type UpdateProfileRequest struct {
	FullName         *string         `json:"full_name"`
	DateOfBirth      *string         `json:"date_of_birth"` // YYYY-MM-DD
	Status           *string         `json:"status"`        // onboarding, active
	Gender           *string         `json:"gender"`
	HeightCM         *int            `json:"height_cm"`
	Bio              *string         `json:"bio"`
	InterestedIn     *string         `json:"interested_in"`
	RelationshipType *string         `json:"relationship_type"`
	LocationCity     *string         `json:"location_city"`
	LocationCountry  *string         `json:"location_country"`
	Latitude         *float64        `json:"latitude"`
	Longitude        *float64        `json:"longitude"`
	Interests        *[]string       `json:"interests"`
	Languages        *[]string       `json:"languages"`
	Photos           *[]PhotoRequest `json:"photos"` // List of photo objects
}
