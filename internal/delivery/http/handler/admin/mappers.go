package adminhandler

import (
	admindto "github.com/pipigendut/dating-backend/internal/delivery/http/dto/admin"
	"github.com/pipigendut/dating-backend/internal/entities"
	adminsvc "github.com/pipigendut/dating-backend/internal/services/admin"
)

func toAdmin(a *entities.Admin) admindto.AdminResponse {
	resp := admindto.AdminResponse{
		ID: a.ID, Email: a.Email, Name: a.Name, IsActive: a.IsActive,
		LastLoginAt: a.LastLoginAt, CreatedAt: a.CreatedAt,
		TwoFactorEnabled: a.HasTwoFactor(),
	}
	if a.Role != nil {
		resp.Role = &admindto.RoleSummary{ID: a.Role.ID, Name: a.Role.Name, IsSuper: a.Role.IsSuper}
	}
	return resp
}

func toMe(p *adminsvc.Principal) admindto.MeResponse {
	perms := p.Permissions.List()
	out := make([]string, 0, len(perms))
	for _, perm := range perms {
		out = append(out, string(perm))
	}
	return admindto.MeResponse{AdminResponse: toAdmin(p.Admin), Permissions: out, IsSuper: p.Permissions.IsSuper()}
}

func toRole(r *entities.Role, adminCount *int64) admindto.RoleResponse {
	perms := make([]string, 0, len(r.Permissions))
	for _, p := range r.Permissions {
		perms = append(perms, p.Permission)
	}
	return admindto.RoleResponse{
		ID: r.ID, Name: r.Name, Description: r.Description, IsSuper: r.IsSuper,
		Permissions: perms, AdminCount: adminCount, CreatedAt: r.CreatedAt,
	}
}

func (h *Handler) toMedia(m *entities.Media) admindto.MediaResponse {
	return admindto.MediaResponse{
		ID: m.ID, OwnerID: m.OwnerID, Purpose: string(m.Purpose), Kind: string(m.Kind),
		Visibility: string(m.Visibility), MimeType: m.MimeType, SizeBytes: m.SizeBytes,
		Width: m.Width, Height: m.Height, DurationMs: m.DurationMs,
		URL: h.svc.Media.URL(m), CreatedAt: m.CreatedAt,
	}
}

func (h *Handler) toUserItem(u *entities.User) admindto.UserListItem {
	item := admindto.UserListItem{
		ID: u.ID, FullName: u.FullName, Status: string(u.Status), IsPremium: u.IsPremium,
		VerifiedAt: u.VerifiedAt, BannedAt: u.BannedAt, CreatedAt: u.CreatedAt,
		LastActive: u.LastActiveAt, Age: u.Age, LocationCity: u.LocationCity,
	}
	if u.Email != nil {
		item.Email = *u.Email
	}
	if main := u.GetMainPhotoProfile(); main != nil && main.Media != nil {
		item.PhotoURL = h.svc.Media.URL(main.Media)
	}
	return item
}

func (h *Handler) toPhotos(photos []entities.Photo) []admindto.PhotoResponse {
	out := make([]admindto.PhotoResponse, 0, len(photos))
	for _, p := range photos {
		if p.Media == nil {
			continue
		}
		out = append(out, admindto.PhotoResponse{ID: p.ID, IsMain: p.IsMain, Media: h.toMedia(p.Media)})
	}
	return out
}

func (h *Handler) toUserDetail(u *entities.User) admindto.UserDetail {
	d := admindto.UserDetail{
		UserListItem: h.toUserItem(u), Bio: u.Bio, DateOfBirth: u.DateOfBirth, HeightCM: u.HeightCM,
		LocationCountry: u.LocationCountry, BanReason: u.BanReason, SwipeCountToday: u.SwipeCountToday,
		Photos: h.toPhotos(u.Photos), Consumables: map[string]int{}, Interests: []string{},
		DeviceCount: len(u.Devices),
	}
	if u.Gender != nil {
		d.Gender = u.Gender.Name
	}
	for _, c := range u.Consumables {
		d.Consumables[c.ItemType] = c.Amount
	}
	for _, i := range u.Interests {
		d.Interests = append(d.Interests, i.Name)
	}
	if len(u.Subscriptions) > 0 {
		s := u.Subscriptions[0]
		sub := &admindto.SubscriptionResponse{PlanID: s.PlanID, StartedAt: s.StartedAt, ExpiredAt: s.ExpiredAt, IsActive: s.IsActive}
		if s.Plan != nil {
			sub.PlanName = s.Plan.Name
		}
		d.Subscription = sub
	}
	return d
}

func (h *Handler) toVerification(v *entities.VerificationRequest, detail bool) admindto.VerificationResponse {
	resp := admindto.VerificationResponse{
		ID: v.ID, Mode: string(v.Mode), Status: string(v.Status), Score: v.Score,
		ReviewNote: v.ReviewNote, ReviewedAt: v.ReviewedAt, CreatedAt: v.CreatedAt,
	}
	if v.Reviewer != nil {
		r := toAdmin(v.Reviewer)
		resp.Reviewer = &r
	}
	if v.User != nil {
		u := h.toUserItem(v.User)
		resp.User = &u
		if detail {
			resp.ProfilePhotos = h.toPhotos(v.User.Photos)
		}
	}
	if v.SelfieMedia != nil {
		m := h.toMedia(v.SelfieMedia)
		resp.Selfie = &m
	}
	resp.SelfieDeletedAt = v.SelfieDeletedAt
	if v.SelfieDeleter != nil {
		d := toAdmin(v.SelfieDeleter)
		resp.SelfieDeletedBy = &d
	}
	return resp
}

func (h *Handler) toAd(a *entities.Advertisement) admindto.AdResponse {
	resp := admindto.AdResponse{
		ID: a.ID, Source: a.Source, Placement: a.Placement, ImageURL: h.svc.Ads.ImageURL(a),
		Link: a.Link, Sponsor: a.Sponsor, IsActive: a.IsActive, SortOrder: a.SortOrder, CreatedAt: a.CreatedAt,
	}
	if a.Media != nil {
		m := h.toMedia(a.Media)
		resp.Media = &m
	}
	return resp
}
