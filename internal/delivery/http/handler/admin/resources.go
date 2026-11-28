package adminhandler

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	admindto "github.com/pipigendut/dating-backend/internal/delivery/http/dto/admin"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/services"
	adminsvc "github.com/pipigendut/dating-backend/internal/services/admin"
)

func auditFilter(c *gin.Context, p repository.Page) repository.AuditFilter {
	f := repository.AuditFilter{Action: c.Query("action"), TargetType: c.Query("target_type"), TargetID: c.Query("target_id"), Page: p}
	if id, err := uuid.Parse(c.Query("admin_id")); err == nil {
		f.AdminID = &id
	}
	return f
}

// ---- overview ----------------------------------------------------------------

// Overview godoc
// @Summary  Headline statistics and signups per day
// @Tags     admin-overview
// @Security AdminBearer
// @Param    days query int false "Period in days" default(30)
// @Success  200 {object} base.BaseResponse{data=adminsvc.Overview}
// @Router   /overview [get]
func (h *Handler) Overview(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))
	overview, err := h.svc.Stats.Overview(c.Request.Context(), days)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, overview)
}

// ---- users -------------------------------------------------------------------

// ListUsers godoc
// @Summary  List app users
// @Tags     admin-users
// @Security AdminBearer
// @Param    search query string false "Name or email"
// @Param    status query string false "onboarding, active or banned"
// @Param    verified query bool false "Only verified (true) or unverified (false)"
// @Param    premium query bool false "Only premium (true) or free (false)"
// @Param    page query int false "Page" default(1)
// @Param    page_size query int false "Page size" default(20)
// @Success  200 {object} base.BaseResponse{data=admindto.Paginated[admindto.UserListItem]}
// @Router   /users [get]
func (h *Handler) ListUsers(c *gin.Context) {
	p := page(c)
	users, total, err := h.svc.Users.List(c.Request.Context(), repository.AdminUserFilter{
		Search: c.Query("search"), Status: entities.UserStatus(c.Query("status")),
		Verified: optionalBool(c, "verified"), Premium: optionalBool(c, "premium"), Page: p,
	})
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, paginated(mapEach(users, h.toUserItem), p, total))
}

// GetUser godoc
// @Summary  A user's profile, photos, subscription and balances
// @Tags     admin-users
// @Security AdminBearer
// @Param    id path string true "User ID"
// @Success  200 {object} base.BaseResponse{data=admindto.UserDetail}
// @Router   /users/{id} [get]
func (h *Handler) GetUser(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	user, err := h.svc.Users.Get(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, h.toUserDetail(user))
}

// GetUserBlocks godoc
// @Summary  Who a user blocked, and who blocked them
// @Tags     admin-users
// @Security AdminBearer
// @Param    id path string true "User ID"
// @Success  200 {object} base.BaseResponse{data=admindto.UserBlocksResponse}
// @Router   /users/{id}/blocks [get]
func (h *Handler) GetUserBlocks(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	blocks, err := h.svc.Users.Blocks(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	resp := admindto.UserBlocksResponse{
		Blocked:   make([]admindto.BlockedItem, 0, len(blocks.Blocked)),
		BlockedBy: make([]admindto.BlockerItem, 0, len(blocks.BlockedBy)),
	}
	for _, b := range blocks.Blocked {
		resp.Blocked = append(resp.Blocked, admindto.BlockedItem{
			EntityID: b.EntityID, EntityType: b.EntityType, UserID: b.UserID, Name: b.Name, CreatedAt: b.CreatedAt,
		})
	}
	for _, b := range blocks.BlockedBy {
		resp.BlockedBy = append(resp.BlockedBy, admindto.BlockerItem{
			UserID: b.UserID, Name: b.Name, GroupName: b.GroupName, CreatedAt: b.CreatedAt,
		})
	}
	base.OK(c, resp)
}

// GetUserDevices godoc
// @Summary  The devices a user signed in on, signed in or not
// @Tags     admin-users
// @Security AdminBearer
// @Param    id path string true "User ID"
// @Success  200 {object} base.BaseResponse{data=[]admindto.UserDevice}
// @Router   /users/{id}/devices [get]
func (h *Handler) GetUserDevices(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	devices, err := h.svc.Users.Devices(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	resp := make([]admindto.UserDevice, 0, len(devices))
	for _, d := range devices {
		resp = append(resp, admindto.UserDevice{
			ID: d.ID, DeviceID: d.DeviceID, Platform: string(d.Platform),
			DeviceName: d.DeviceName, DeviceModel: d.DeviceModel, OSVersion: d.OSVersion, AppVersion: d.AppVersion,
			UserAgent: d.UserAgent, LastIP: d.LastIP, Push: d.FCMToken != nil && *d.FCMToken != "",
			FirstSeenAt: d.CreatedAt, LastLoginAt: d.LastLoginAt, LastSeenAt: d.LastSeenAt, SignedOutAt: d.SignedOutAt,
		})
	}
	base.OK(c, resp)
}

// SignOutUserDevice godoc
// @Summary  Sign a user out on one device
// @Description  E.g. a phone they lost: its sessions end and it gets no more push notifications; their other devices stay signed in.
// @Tags     admin-users
// @Security AdminBearer
// @Param    id       path string true "User ID"
// @Param    deviceId path string true "Device ID (the id in the device list)"
// @Success  200 {object} base.BaseResponse{data=[]admindto.UserDevice}
// @Router   /users/{id}/devices/{deviceId}/sign-out [post]
func (h *Handler) SignOutUserDevice(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	deviceID, ok := pathID(c, "deviceId")
	if !ok {
		return
	}
	if err := h.svc.Users.SignOutDevice(c.Request.Context(), actor(c), id, deviceID); err != nil {
		fail(c, err)
		return
	}
	h.GetUserDevices(c)
}

// BanUser godoc
// @Summary  Ban a user (signs them out and blocks sign-in)
// @Tags     admin-users
// @Security AdminBearer
// @Param    id path string true "User ID"
// @Param    request body admindto.BanRequest true "Reason"
// @Success  200 {object} base.BaseResponse{data=admindto.UserDetail}
// @Router   /users/{id}/ban [post]
func (h *Handler) BanUser(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.BanRequest
	if !bind(c, &req) {
		return
	}
	if err := h.svc.Users.Ban(c.Request.Context(), actor(c), id, req.Reason); err != nil {
		fail(c, err)
		return
	}
	h.GetUser(c)
}

// UnbanUser godoc
// @Summary  Lift a ban
// @Tags     admin-users
// @Security AdminBearer
// @Param    id path string true "User ID"
// @Success  200 {object} base.BaseResponse{data=admindto.UserDetail}
// @Router   /users/{id}/unban [post]
func (h *Handler) UnbanUser(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	if err := h.svc.Users.Unban(c.Request.Context(), actor(c), id); err != nil {
		fail(c, err)
		return
	}
	h.GetUser(c)
}

// GrantSubscription godoc
// @Summary  Give a user a subscription plan for a number of days
// @Tags     admin-users
// @Security AdminBearer
// @Param    id path string true "User ID"
// @Param    request body admindto.GrantSubscriptionRequest true "Plan and duration"
// @Success  200 {object} base.BaseResponse{data=admindto.UserDetail}
// @Router   /users/{id}/subscription [post]
func (h *Handler) GrantSubscription(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.GrantSubscriptionRequest
	if !bind(c, &req) {
		return
	}
	if err := h.svc.Users.GrantSubscription(c.Request.Context(), actor(c), id, req.PlanID, req.Days); err != nil {
		fail(c, err)
		return
	}
	h.GetUser(c)
}

// GrantConsumable godoc
// @Summary  Add (or with a negative amount, remove) boosts or crushes
// @Tags     admin-users
// @Security AdminBearer
// @Param    id path string true "User ID"
// @Param    request body admindto.GrantConsumableRequest true "Item and amount"
// @Success  200 {object} base.BaseResponse{data=admindto.UserDetail}
// @Router   /users/{id}/consumables [post]
func (h *Handler) GrantConsumable(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.GrantConsumableRequest
	if !bind(c, &req) {
		return
	}
	if err := h.svc.Users.GrantConsumable(c.Request.Context(), actor(c), id, req.ItemType, req.Amount); err != nil {
		fail(c, err)
		return
	}
	h.GetUser(c)
}

// ---- verifications -------------------------------------------------------------

// ListVerifications godoc
// @Summary  Face verification requests (pending ones oldest first)
// @Tags     admin-verifications
// @Security AdminBearer
// @Param    status query string false "pending, approved or rejected"
// @Param    mode query string false "auto or manual"
// @Param    selfie query string false "kept or deleted"
// @Param    user_id query string false "User ID"
// @Param    page query int false "Page" default(1)
// @Param    page_size query int false "Page size" default(20)
// @Success  200 {object} base.BaseResponse{data=admindto.Paginated[admindto.VerificationResponse]}
// @Router   /verifications [get]
func (h *Handler) ListVerifications(c *gin.Context) {
	p := page(c)
	f := repository.VerificationFilter{
		Status: entities.VerificationStatus(c.Query("status")),
		Mode:   entities.VerificationMode(c.Query("mode")),
		Selfie: c.Query("selfie"),
		Page:   p,
	}
	if id, err := uuid.Parse(c.Query("user_id")); err == nil {
		f.UserID = &id
	}
	items, total, err := h.svc.Verifications.List(c.Request.Context(), f)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, paginated(mapEach(items, func(v *entities.VerificationRequest) admindto.VerificationResponse {
		return h.toVerification(v, false)
	}), p, total))
}

// GetVerification godoc
// @Summary  One request with the selfie and the user's profile photos
// @Tags     admin-verifications
// @Security AdminBearer
// @Param    id path string true "Request ID"
// @Success  200 {object} base.BaseResponse{data=admindto.VerificationResponse}
// @Router   /verifications/{id} [get]
func (h *Handler) GetVerification(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	v, err := h.svc.Verifications.Get(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, h.toVerification(v, true))
}

// ApproveVerification godoc
// @Summary  Approve a pending request; the user becomes verified
// @Tags     admin-verifications
// @Security AdminBearer
// @Param    id path string true "Request ID"
// @Success  200 {object} base.BaseResponse{data=admindto.VerificationResponse}
// @Router   /verifications/{id}/approve [post]
func (h *Handler) ApproveVerification(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	v, err := h.svc.Verifications.Approve(c.Request.Context(), actor(c), id)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, h.toVerification(v, true))
}

// RejectVerification godoc
// @Summary  Reject a pending request; the note is shown to the user
// @Tags     admin-verifications
// @Security AdminBearer
// @Param    id path string true "Request ID"
// @Param    request body admindto.RejectVerificationRequest true "Reason"
// @Success  200 {object} base.BaseResponse{data=admindto.VerificationResponse}
// @Router   /verifications/{id}/reject [post]
func (h *Handler) RejectVerification(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.RejectVerificationRequest
	if !bind(c, &req) {
		return
	}
	v, err := h.svc.Verifications.Reject(c.Request.Context(), actor(c), id, req.Note)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, h.toVerification(v, true))
}

// DeleteVerificationSelfie godoc
// @Summary  Delete the selfie of a decided request (biometric data); the request stays
// @Tags     admin-verifications
// @Security AdminBearer
// @Param    id path string true "Request ID"
// @Success  200 {object} base.BaseResponse{data=admindto.VerificationResponse}
// @Failure  409 {object} base.BaseResponse "Still pending, or already deleted"
// @Router   /verifications/{id}/selfie [delete]
func (h *Handler) DeleteVerificationSelfie(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	v, err := h.svc.Verifications.DeleteSelfie(c.Request.Context(), actor(c), id)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, h.toVerification(v, true))
}

// ---- media ---------------------------------------------------------------------

// ListMedia godoc
// @Summary  Uploaded files, newest first
// @Tags     admin-media
// @Security AdminBearer
// @Param    purpose query string false "profile_photo, chat_attachment, verification_selfie or advertisement"
// @Param    kind query string false "image, gif or video"
// @Param    owner_id query string false "User ID"
// @Param    page query int false "Page" default(1)
// @Param    page_size query int false "Page size" default(20)
// @Success  200 {object} base.BaseResponse{data=admindto.Paginated[admindto.MediaResponse]}
// @Router   /media [get]
func (h *Handler) ListMedia(c *gin.Context) {
	p := page(c)
	f := repository.MediaFilter{Purpose: entities.MediaPurpose(c.Query("purpose")), Kind: entities.MediaKind(c.Query("kind")), Page: p}
	if id, err := uuid.Parse(c.Query("owner_id")); err == nil {
		f.OwnerID = &id
	}
	items, total, err := h.svc.Media.List(c.Request.Context(), f)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, paginated(mapEach(items, h.toMedia), p, total))
}

// DeleteMedia godoc
// @Summary  Delete a file and remove it wherever it is used
// @Tags     admin-media
// @Security AdminBearer
// @Param    id path string true "Media ID"
// @Success  200 {object} base.BaseResponse
// @Router   /media/{id} [delete]
func (h *Handler) DeleteMedia(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	if err := h.svc.Media.Delete(c.Request.Context(), actor(c), id); err != nil {
		fail(c, err)
		return
	}
	base.OK(c, nil)
}

// CreateUpload godoc
// @Summary  Start an upload of an admin file (an ad image)
// @Tags     admin-media
// @Security AdminBearer
// @Param    request body admindto.CreateUploadRequest true "File"
// @Success  200 {object} base.BaseResponse{data=admindto.UploadTicketResponse}
// @Router   /media/uploads [post]
func (h *Handler) CreateUpload(c *gin.Context) {
	var req admindto.CreateUploadRequest
	if !bind(c, &req) {
		return
	}
	ticket, err := h.svc.Media.CreateUpload(c.Request.Context(), services.CreateUploadInput{
		Purpose: entities.MediaPurpose(req.Purpose), MimeType: req.MimeType, SizeBytes: req.SizeBytes,
	})
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, admindto.UploadTicketResponse{
		MediaID: ticket.Media.ID, UploadURL: ticket.UploadURL, Method: ticket.Method,
		Headers: ticket.Headers, ExpiresAt: ticket.ExpiresAt,
	})
}

// CompleteUpload godoc
// @Summary  Confirm an admin upload
// @Tags     admin-media
// @Security AdminBearer
// @Param    id path string true "Media ID"
// @Param    request body admindto.CompleteUploadRequest false "Dimensions"
// @Success  200 {object} base.BaseResponse{data=admindto.MediaResponse}
// @Router   /media/uploads/{id}/complete [post]
func (h *Handler) CompleteUpload(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.CompleteUploadRequest
	if c.Request.ContentLength != 0 && !bind(c, &req) {
		return
	}
	m, err := h.svc.Media.CompleteUpload(c.Request.Context(), id, services.MediaMeta{Width: req.Width, Height: req.Height})
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, h.toMedia(m))
}

// ---- configs -------------------------------------------------------------------

// ListConfigs godoc
// @Summary  App configs with descriptions and allowed values
// @Tags     admin-configs
// @Security AdminBearer
// @Success  200 {object} base.BaseResponse{data=[]adminsvc.ConfigEntry}
// @Router   /configs [get]
func (h *Handler) ListConfigs(c *gin.Context) {
	entries, err := h.svc.Configs.List(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, entries)
}

// ListRateLimits godoc
// @Summary  Every rate limit: whom it counts, its default and what applies now
// @Description Change one by saving overrides in the rate_limits config: {"scope": {"max": 30, "window_seconds": 60}}.
// @Tags     admin-configs
// @Security AdminBearer
// @Success  200 {object} base.BaseResponse{data=[]ratelimit.Info}
// @Router   /configs/rate-limits [get]
func (h *Handler) ListRateLimits(c *gin.Context) {
	base.OK(c, h.svc.Configs.RateLimits(c.Request.Context()))
}

// UpdateConfig godoc
// @Summary  Set an app config (JSON value)
// @Tags     admin-configs
// @Security AdminBearer
// @Param    key path string true "Config key"
// @Param    request body admindto.UpdateConfigRequest true "Value"
// @Success  200 {object} base.BaseResponse{data=[]adminsvc.ConfigEntry}
// @Router   /configs/{key} [put]
func (h *Handler) UpdateConfig(c *gin.Context) {
	var req admindto.UpdateConfigRequest
	if !bind(c, &req) {
		return
	}
	if err := h.svc.Configs.Update(c.Request.Context(), actor(c), c.Param("key"), req.Value); err != nil {
		fail(c, err)
		return
	}
	h.ListConfigs(c)
}

// ReloadConfigs godoc
// @Summary  Reread app configs from the database
// @Tags     admin-configs
// @Security AdminBearer
// @Success  200 {object} base.BaseResponse{data=[]adminsvc.ConfigEntry}
// @Router   /configs/reload [post]
func (h *Handler) ReloadConfigs(c *gin.Context) {
	if err := h.svc.Configs.Reload(c.Request.Context(), actor(c)); err != nil {
		fail(c, err)
		return
	}
	h.ListConfigs(c)
}

// ResetConfigs godoc
// @Summary  Restore every app config to its default
// @Tags     admin-configs
// @Security AdminBearer
// @Success  200 {object} base.BaseResponse{data=[]adminsvc.ConfigEntry}
// @Router   /configs/reset [post]
func (h *Handler) ResetConfigs(c *gin.Context) {
	if err := h.svc.Configs.Reset(c.Request.Context(), actor(c)); err != nil {
		fail(c, err)
		return
	}
	h.ListConfigs(c)
}

// ---- catalog -------------------------------------------------------------------

func planInput(req admindto.SavePlanRequest) adminsvc.SavePlanInput {
	in := adminsvc.SavePlanInput{Name: req.Name, IsActive: req.IsActive, Rank: req.Rank}
	for _, p := range req.Prices {
		in.Prices = append(in.Prices, adminsvc.PriceInput{DurationType: p.DurationType, Price: p.Price, Currency: p.Currency, ExternalSlug: p.ExternalSlug})
	}
	for _, f := range req.Features {
		in.Features = append(in.Features, adminsvc.FeatureInput{
			FeatureKey: f.FeatureKey, DisplayTitle: f.DisplayTitle, Category: f.Category, Icon: f.Icon,
			IsConsumable: f.IsConsumable, Amount: f.Amount, IsActive: f.IsActive,
		})
	}
	return in
}

// ListPlans godoc
// @Summary  Subscription plans with prices and features (active and inactive)
// @Tags     admin-subscriptions
// @Security AdminBearer
// @Success  200 {object} base.BaseResponse{data=[]entities.SubscriptionPlan}
// @Router   /plans [get]
func (h *Handler) ListPlans(c *gin.Context) {
	plans, err := h.svc.Catalog.ListPlans(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, plans)
}

// GetPlan godoc
// @Summary  One subscription plan
// @Tags     admin-subscriptions
// @Security AdminBearer
// @Param    id path string true "Plan ID"
// @Success  200 {object} base.BaseResponse{data=entities.SubscriptionPlan}
// @Router   /plans/{id} [get]
func (h *Handler) GetPlan(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	plan, err := h.svc.Catalog.GetPlan(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, plan)
}

// CreatePlan godoc
// @Summary  Create a subscription plan
// @Tags     admin-subscriptions
// @Security AdminBearer
// @Param    request body admindto.SavePlanRequest true "Plan"
// @Success  201 {object} base.BaseResponse{data=entities.SubscriptionPlan}
// @Router   /plans [post]
func (h *Handler) CreatePlan(c *gin.Context) {
	var req admindto.SavePlanRequest
	if !bind(c, &req) {
		return
	}
	plan, err := h.svc.Catalog.CreatePlan(c.Request.Context(), actor(c), planInput(req))
	if err != nil {
		fail(c, err)
		return
	}
	base.Created(c, plan)
}

// UpdatePlan godoc
// @Summary  Update a plan, replacing its prices and features
// @Tags     admin-subscriptions
// @Security AdminBearer
// @Param    id path string true "Plan ID"
// @Param    request body admindto.SavePlanRequest true "Plan"
// @Success  200 {object} base.BaseResponse{data=entities.SubscriptionPlan}
// @Router   /plans/{id} [put]
func (h *Handler) UpdatePlan(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.SavePlanRequest
	if !bind(c, &req) {
		return
	}
	plan, err := h.svc.Catalog.UpdatePlan(c.Request.Context(), actor(c), id, planInput(req))
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, plan)
}

// ListPackages godoc
// @Summary  Boost and crush packages
// @Tags     admin-subscriptions
// @Security AdminBearer
// @Success  200 {object} base.BaseResponse{data=[]entities.ConsumablePackage}
// @Router   /packages [get]
func (h *Handler) ListPackages(c *gin.Context) {
	pkgs, err := h.svc.Catalog.ListPackages(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, pkgs)
}

func packageInput(req admindto.SavePackageRequest) adminsvc.SavePackageInput {
	return adminsvc.SavePackageInput{Name: req.Name, ItemType: req.ItemType, Amount: req.Amount, Price: req.Price, IsActive: req.IsActive}
}

// CreatePackage godoc
// @Summary  Create a boost or crush package
// @Tags     admin-subscriptions
// @Security AdminBearer
// @Param    request body admindto.SavePackageRequest true "Package"
// @Success  201 {object} base.BaseResponse{data=entities.ConsumablePackage}
// @Router   /packages [post]
func (h *Handler) CreatePackage(c *gin.Context) {
	var req admindto.SavePackageRequest
	if !bind(c, &req) {
		return
	}
	pkg, err := h.svc.Catalog.CreatePackage(c.Request.Context(), actor(c), packageInput(req))
	if err != nil {
		fail(c, err)
		return
	}
	base.Created(c, pkg)
}

// UpdatePackage godoc
// @Summary  Update a package
// @Tags     admin-subscriptions
// @Security AdminBearer
// @Param    id path string true "Package ID"
// @Param    request body admindto.SavePackageRequest true "Package"
// @Success  200 {object} base.BaseResponse{data=entities.ConsumablePackage}
// @Router   /packages/{id} [put]
func (h *Handler) UpdatePackage(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.SavePackageRequest
	if !bind(c, &req) {
		return
	}
	pkg, err := h.svc.Catalog.UpdatePackage(c.Request.Context(), actor(c), id, packageInput(req))
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, pkg)
}

// DeletePackage godoc
// @Summary  Delete a package
// @Tags     admin-subscriptions
// @Security AdminBearer
// @Param    id path string true "Package ID"
// @Success  200 {object} base.BaseResponse
// @Router   /packages/{id} [delete]
func (h *Handler) DeletePackage(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	if err := h.svc.Catalog.DeletePackage(c.Request.Context(), actor(c), id); err != nil {
		fail(c, err)
		return
	}
	base.OK(c, nil)
}

// ListUserSubscriptions godoc
// @Summary  Users' subscriptions, newest first
// @Tags     admin-subscriptions
// @Security AdminBearer
// @Param    active query bool false "Only active subscriptions"
// @Param    page query int false "Page" default(1)
// @Param    page_size query int false "Page size" default(20)
// @Success  200 {object} base.BaseResponse{data=admindto.Paginated[admindto.UserSubscriptionItem]}
// @Router   /subscriptions [get]
func (h *Handler) ListUserSubscriptions(c *gin.Context) {
	p := page(c)
	subs, total, err := h.svc.Catalog.ListUserSubscriptions(c.Request.Context(), c.Query("active") == "true", p)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, paginated(mapEach(subs, func(s *entities.UserSubscription) admindto.UserSubscriptionItem {
		item := admindto.UserSubscriptionItem{ID: s.ID, UserID: s.UserID, StartedAt: s.StartedAt, ExpiredAt: s.ExpiredAt, IsActive: s.IsActive}
		if s.Plan != nil {
			item.PlanName = s.Plan.Name
		}
		return item
	}), p, total))
}

// ---- advertisements ------------------------------------------------------------

func adInput(req admindto.SaveAdRequest) adminsvc.SaveAdInput {
	return adminsvc.SaveAdInput{
		Source: req.Source, Placement: req.Placement, ImageURL: req.ImageURL, MediaID: req.MediaID,
		Link: req.Link, Sponsor: req.Sponsor, IsActive: req.IsActive, SortOrder: req.SortOrder,
	}
}

// ListAds godoc
// @Summary  Advertisements
// @Tags     admin-ads
// @Security AdminBearer
// @Param    placement query string false "Placement"
// @Param    page query int false "Page" default(1)
// @Param    page_size query int false "Page size" default(20)
// @Success  200 {object} base.BaseResponse{data=admindto.Paginated[admindto.AdResponse]}
// @Router   /ads [get]
func (h *Handler) ListAds(c *gin.Context) {
	p := page(c)
	ads, total, err := h.svc.Ads.List(c.Request.Context(), c.Query("placement"), p)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, paginated(mapEach(ads, h.toAd), p, total))
}

// GetAd godoc
// @Summary  One advertisement
// @Tags     admin-ads
// @Security AdminBearer
// @Param    id path string true "Ad ID"
// @Success  200 {object} base.BaseResponse{data=admindto.AdResponse}
// @Router   /ads/{id} [get]
func (h *Handler) GetAd(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	ad, err := h.svc.Ads.Get(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, h.toAd(ad))
}

// CreateAd godoc
// @Summary  Create an advertisement
// @Tags     admin-ads
// @Security AdminBearer
// @Param    request body admindto.SaveAdRequest true "Ad"
// @Success  201 {object} base.BaseResponse{data=admindto.AdResponse}
// @Router   /ads [post]
func (h *Handler) CreateAd(c *gin.Context) {
	var req admindto.SaveAdRequest
	if !bind(c, &req) {
		return
	}
	ad, err := h.svc.Ads.Create(c.Request.Context(), actor(c), adInput(req))
	if err != nil {
		fail(c, err)
		return
	}
	base.Created(c, h.toAd(ad))
}

// UpdateAd godoc
// @Summary  Update an advertisement
// @Tags     admin-ads
// @Security AdminBearer
// @Param    id path string true "Ad ID"
// @Param    request body admindto.SaveAdRequest true "Ad"
// @Success  200 {object} base.BaseResponse{data=admindto.AdResponse}
// @Router   /ads/{id} [put]
func (h *Handler) UpdateAd(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.SaveAdRequest
	if !bind(c, &req) {
		return
	}
	ad, err := h.svc.Ads.Update(c.Request.Context(), actor(c), id, adInput(req))
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, h.toAd(ad))
}

// DeleteAd godoc
// @Summary  Delete an advertisement and its uploaded image
// @Tags     admin-ads
// @Security AdminBearer
// @Param    id path string true "Ad ID"
// @Success  200 {object} base.BaseResponse
// @Router   /ads/{id} [delete]
func (h *Handler) DeleteAd(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	if err := h.svc.Ads.Delete(c.Request.Context(), actor(c), id); err != nil {
		fail(c, err)
		return
	}
	base.OK(c, nil)
}
