package mapper

import (
	"math"
	"time"

	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/username"
)

// Viewer is the signed-in user looking at other users: their saved location
// is where distances are measured from. Unknown when either is nil.
type Viewer struct {
	Latitude  *float64
	Longitude *float64
}

// ViewerOf is the viewer u is.
func ViewerOf(u *entities.User) Viewer {
	return Viewer{Latitude: u.Latitude, Longitude: u.Longitude}
}

// ToOwnProfileResponse maps the signed-in user's own profile. Never use it for
// anyone else: it has their email, date of birth and coordinates.
// usernameNextChange is when u may change their username again, or nil when
// they may now.
func usernameNextChange(u *entities.User, now time.Time) *time.Time {
	if u.UsernameChangedAt == nil {
		return nil
	}
	next := u.UsernameChangedAt.Add(username.ChangeEvery)
	if !now.Before(next) {
		return nil
	}
	return &next
}

func ToOwnProfileResponse(u *entities.User, storage StorageURLProvider) dtov1.OwnProfileResponse {
	resp := dtov1.OwnProfileResponse{
		ID:                   u.ID,
		EntityID:             u.EntityID,
		Email:                u.Email,
		Username:             u.Username,
		UsernameNextChangeAt: usernameNextChange(u, time.Now()),
		Status:               u.Status,
		ShowInSwipe:          !u.HiddenFromSwipe,
		FullName:             u.FullName,
		DateOfBirth:          u.DateOfBirth,
		Bio:                  u.Bio,
		HeightCM:             u.HeightCM,
		Gender:               gender(u),
		RelationshipType:     relationshipType(u),
		LocationCity:         u.LocationCity,
		LocationCountry:      u.LocationCountry,
		Latitude:             u.Latitude,
		Longitude:            u.Longitude,
		Age:                  age(u),
		VerifiedAt:           u.VerifiedAt,
		CreatedAt:            u.CreatedAt,
		UpdatedAt:            u.UpdatedAt,
		InterestedGenders:    make([]dtov1.MasterItemResponse, 0, len(u.InterestedGenders)),
		Interests:            interests(u),
		Languages:            languages(u),
		Consumables:          make([]dtov1.ConsumableItemResponse, 0, len(u.Consumables)),
	}
	resp.Photos, resp.MainPhoto = photos(u, storage)
	for _, g := range u.InterestedGenders {
		resp.InterestedGenders = append(resp.InterestedGenders, dtov1.MasterItemResponse{ID: g.ID, Name: g.Name, Icon: g.Icon})
	}

	if len(u.Subscriptions) > 0 {
		sub := u.Subscriptions[0]
		resp.Subscription = &dtov1.UserSubscriptionResponse{
			PlanID:    sub.PlanID,
			StartedAt: sub.StartedAt,
			ExpiredAt: sub.ExpiredAt,
			IsActive:  sub.IsActive,
		}
		if sub.Plan != nil {
			resp.Subscription.PlanName = sub.Plan.Name
		}
	}
	for _, cons := range u.Consumables {
		resp.Consumables = append(resp.Consumables, dtov1.ConsumableItemResponse{ItemType: cons.ItemType, Amount: cons.Amount})
	}
	return resp
}

// ToPublicProfileResponse maps another user as viewer sees them.
func ToPublicProfileResponse(u *entities.User, viewer Viewer, storage StorageURLProvider) dtov1.PublicProfileResponse {
	resp := ToPublicProfileLiteResponse(u, viewer, storage)
	resp.Interests = interests(u)
	resp.Languages = languages(u)
	resp.Photos, _ = photos(u, storage)
	return resp
}

// ToPublicProfileLiteResponse is ToPublicProfileResponse without the photo
// list, interests and languages, for lists that show a name and an avatar.
func ToPublicProfileLiteResponse(u *entities.User, viewer Viewer, storage StorageURLProvider) dtov1.PublicProfileResponse {
	resp := dtov1.PublicProfileResponse{
		ID:               u.ID,
		EntityID:         u.EntityID,
		FullName:         u.FullName,
		Age:              age(u),
		Bio:              u.Bio,
		HeightCM:         u.HeightCM,
		Gender:           gender(u),
		RelationshipType: relationshipType(u),
		LocationCity:     u.LocationCity,
		LocationCountry:  u.LocationCountry,
		IsVerified:       u.VerifiedAt != nil,
		DistanceKm:       distanceKm(viewer, u),
		Interests:        []dtov1.MasterItemResponse{},
		Languages:        []dtov1.MasterItemResponse{},
		Photos:           []dtov1.PhotoResponse{},
	}
	_, resp.MainPhoto = photos(u, storage)
	return resp
}

func age(u *entities.User) int {
	return entities.AgeOf(&u.DateOfBirth, time.Now())
}

func gender(u *entities.User) *dtov1.MasterItemResponse {
	if u.Gender != nil {
		return &dtov1.MasterItemResponse{ID: u.Gender.ID, Name: u.Gender.Name, Icon: u.Gender.Icon}
	}
	if u.GenderID != nil {
		return &dtov1.MasterItemResponse{ID: *u.GenderID}
	}
	return nil
}

func relationshipType(u *entities.User) *dtov1.MasterItemResponse {
	if u.RelationshipType != nil {
		return &dtov1.MasterItemResponse{ID: u.RelationshipType.ID, Name: u.RelationshipType.Name, Icon: u.RelationshipType.Icon}
	}
	if u.RelationshipTypeID != nil {
		return &dtov1.MasterItemResponse{ID: *u.RelationshipTypeID}
	}
	return nil
}

func interests(u *entities.User) []dtov1.MasterItemResponse {
	out := make([]dtov1.MasterItemResponse, 0, len(u.Interests))
	for _, i := range u.Interests {
		out = append(out, dtov1.MasterItemResponse{ID: i.ID, Name: i.Name, Icon: i.Icon})
	}
	return out
}

func languages(u *entities.User) []dtov1.MasterItemResponse {
	out := make([]dtov1.MasterItemResponse, 0, len(u.Languages))
	for _, l := range u.Languages {
		out = append(out, dtov1.MasterItemResponse{ID: l.ID, Name: l.Name, Icon: l.Icon})
	}
	return out
}

// photos lists the user's photos, and the URL of the main one.
func photos(u *entities.User, storage StorageURLProvider) ([]dtov1.PhotoResponse, string) {
	out := make([]dtov1.PhotoResponse, 0, len(u.Photos))
	main := ""
	for i := range u.Photos {
		p := &u.Photos[i]
		url := photoURL(p, storage)
		out = append(out, dtov1.PhotoResponse{ID: p.ID, URL: url, IsMain: p.IsMain})
		if p.IsMain {
			main = url
		}
	}
	return out, main
}

const earthRadiusKm = 6371.0

// distanceKm is the great-circle distance from the viewer to u, rounded to
// whole km; nil when either location is unknown.
func distanceKm(viewer Viewer, u *entities.User) *int {
	if viewer.Latitude == nil || viewer.Longitude == nil || u.Latitude == nil || u.Longitude == nil {
		return nil
	}
	rad := math.Pi / 180
	lat1, lat2 := *viewer.Latitude*rad, *u.Latitude*rad
	dLat := lat2 - lat1
	dLng := (*u.Longitude - *viewer.Longitude) * rad
	h := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1)*math.Cos(lat2)*math.Sin(dLng/2)*math.Sin(dLng/2)
	km := int(math.Round(2 * earthRadiusKm * math.Asin(math.Min(1, math.Sqrt(h)))))
	return &km
}

// ToVerificationResponse maps a verification request for the app.
func ToVerificationResponse(v *entities.VerificationRequest, _ entities.VerificationMode) dtov1.VerificationResponse {
	return dtov1.VerificationResponse{
		ID:          v.ID.String(),
		Status:      string(v.Status),
		Mode:        string(v.Mode),
		ReviewNote:  v.ReviewNote,
		SubmittedAt: v.CreatedAt,
		ReviewedAt:  v.ReviewedAt,
	}
}
