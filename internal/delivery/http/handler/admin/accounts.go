package adminhandler

import (
	"github.com/gin-gonic/gin"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	admindto "github.com/pipigendut/dating-backend/internal/delivery/http/dto/admin"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/rbac"
	adminsvc "github.com/pipigendut/dating-backend/internal/services/admin"
)

// ListAdmins godoc
// @Summary  List admin accounts
// @Tags     admin-accounts
// @Security AdminBearer
// @Param    search query string false "Name or email"
// @Param    page query int false "Page" default(1)
// @Param    page_size query int false "Page size" default(20)
// @Success  200 {object} base.BaseResponse{data=admindto.Paginated[admindto.AdminResponse]}
// @Router   /admins [get]
func (h *Handler) ListAdmins(c *gin.Context) {
	p := page(c)
	admins, total, err := h.svc.Accounts.ListAdmins(c.Request.Context(), c.Query("search"), p)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, paginated(mapEach(admins, toAdmin), p, total))
}

// CreateAdmin godoc
// @Summary  Create an admin account
// @Tags     admin-accounts
// @Security AdminBearer
// @Param    request body admindto.CreateAdminRequest true "Admin"
// @Success  201 {object} base.BaseResponse{data=admindto.AdminResponse}
// @Router   /admins [post]
func (h *Handler) CreateAdmin(c *gin.Context) {
	var req admindto.CreateAdminRequest
	if !bind(c, &req) {
		return
	}
	admin, err := h.svc.Accounts.CreateAdmin(c.Request.Context(), actor(c), adminsvc.CreateAdminInput{
		Email: req.Email, Name: req.Name, Password: req.Password, RoleID: req.RoleID,
	})
	if err != nil {
		fail(c, err)
		return
	}
	base.Created(c, toAdmin(admin))
}

// UpdateAdmin godoc
// @Summary  Change an admin's name, role or active state
// @Tags     admin-accounts
// @Security AdminBearer
// @Param    id path string true "Admin ID"
// @Param    request body admindto.UpdateAdminRequest true "Changes"
// @Success  200 {object} base.BaseResponse{data=admindto.AdminResponse}
// @Router   /admins/{id} [patch]
func (h *Handler) UpdateAdmin(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.UpdateAdminRequest
	if !bind(c, &req) {
		return
	}
	admin, err := h.svc.Accounts.UpdateAdmin(c.Request.Context(), actor(c), id, adminsvc.UpdateAdminInput{
		Name: req.Name, RoleID: req.RoleID, IsActive: req.IsActive,
	})
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, toAdmin(admin))
}

// ResetAdminPassword godoc
// @Summary  Set a new password for an admin (signs them out everywhere)
// @Tags     admin-accounts
// @Security AdminBearer
// @Param    id path string true "Admin ID"
// @Param    request body admindto.ResetPasswordRequest true "New password"
// @Success  200 {object} base.BaseResponse
// @Router   /admins/{id}/password [post]
func (h *Handler) ResetAdminPassword(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.ResetPasswordRequest
	if !bind(c, &req) {
		return
	}
	if err := h.svc.Accounts.ResetPassword(c.Request.Context(), actor(c), id, req.Password); err != nil {
		fail(c, err)
		return
	}
	base.OK(c, nil)
}

// ListRoles godoc
// @Summary  List roles with their permissions
// @Tags     admin-roles
// @Security AdminBearer
// @Success  200 {object} base.BaseResponse{data=[]admindto.RoleResponse}
// @Router   /roles [get]
func (h *Handler) ListRoles(c *gin.Context) {
	roles, err := h.svc.Accounts.ListRoles(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]admindto.RoleResponse, 0, len(roles))
	for i := range roles {
		count := roles[i].AdminCount
		out = append(out, toRole(&roles[i].Role, &count))
	}
	base.OK(c, out)
}

func roleInput(req admindto.SaveRoleRequest) adminsvc.SaveRoleInput {
	perms := make([]rbac.Permission, 0, len(req.Permissions))
	for _, p := range req.Permissions {
		perms = append(perms, rbac.Permission(p))
	}
	return adminsvc.SaveRoleInput{Name: req.Name, Description: req.Description, IsSuper: req.IsSuper, Permissions: perms}
}

// CreateRole godoc
// @Summary  Create a role
// @Tags     admin-roles
// @Security AdminBearer
// @Param    request body admindto.SaveRoleRequest true "Role"
// @Success  201 {object} base.BaseResponse{data=admindto.RoleResponse}
// @Router   /roles [post]
func (h *Handler) CreateRole(c *gin.Context) {
	var req admindto.SaveRoleRequest
	if !bind(c, &req) {
		return
	}
	role, err := h.svc.Accounts.CreateRole(c.Request.Context(), actor(c), roleInput(req))
	if err != nil {
		fail(c, err)
		return
	}
	base.Created(c, toRole(role, nil))
}

// UpdateRole godoc
// @Summary  Change a role and replace its permissions
// @Tags     admin-roles
// @Security AdminBearer
// @Param    id path string true "Role ID"
// @Param    request body admindto.SaveRoleRequest true "Role"
// @Success  200 {object} base.BaseResponse{data=admindto.RoleResponse}
// @Router   /roles/{id} [put]
func (h *Handler) UpdateRole(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.SaveRoleRequest
	if !bind(c, &req) {
		return
	}
	role, err := h.svc.Accounts.UpdateRole(c.Request.Context(), actor(c), id, roleInput(req))
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, toRole(role, nil))
}

// DeleteRole godoc
// @Summary  Delete a role no admin holds
// @Tags     admin-roles
// @Security AdminBearer
// @Param    id path string true "Role ID"
// @Success  200 {object} base.BaseResponse
// @Router   /roles/{id} [delete]
func (h *Handler) DeleteRole(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	if err := h.svc.Accounts.DeleteRole(c.Request.Context(), actor(c), id); err != nil {
		fail(c, err)
		return
	}
	base.OK(c, nil)
}

// Meta godoc
// @Summary  Fixed choices for the dashboard's forms (permissions, item types, ...)
// @Tags     admin-meta
// @Security AdminBearer
// @Success  200 {object} base.BaseResponse{data=admindto.MetaResponse}
// @Router   /meta [get]
func (h *Handler) Meta(c *gin.Context) {
	base.OK(c, admindto.MetaResponse{
		Permissions:     rbac.Catalog,
		ConsumableTypes: adminsvc.ConsumableTypes,
		ProductKinds:    []string{string(entities.ProductSubscription), string(entities.ProductConsumable)},
		OrderStatuses:   orderStatuses(),
		Platforms:       []string{string(entities.PlatformWeb), string(entities.PlatformIOS), string(entities.PlatformAndroid)},
		MethodGroups: []string{
			string(entities.MethodGroupQRIS), string(entities.MethodGroupEwallet), string(entities.MethodGroupVA),
			string(entities.MethodGroupCard), string(entities.MethodGroupStore),
		},
		AnnouncementFrequencies: adminsvc.AnnouncementFrequencies,
		AnnouncementAudiences:   adminsvc.AnnouncementAudiences,
		AnnouncementAppTargets:  adminsvc.AnnouncementAppTargets,
		MediaPurposes: []string{
			string(entities.MediaPurposeProfilePhoto), string(entities.MediaPurposeChatAttachment),
			string(entities.MediaPurposeVerificationSelfie), string(entities.MediaPurposeAnnouncementImage),
			string(entities.MediaPurposeEventCover), string(entities.MediaPurposePaymentMethodIcon),
		},
	})
}

// ListAuditLogs godoc
// @Summary  The log of admin actions, newest first
// @Tags     admin-audit
// @Security AdminBearer
// @Param    action query string false "Action, e.g. user.ban"
// @Param    target_type query string false "Target type, e.g. user"
// @Param    target_id query string false "Target ID"
// @Param    admin_id query string false "Admin ID"
// @Param    page query int false "Page" default(1)
// @Param    page_size query int false "Page size" default(20)
// @Success  200 {object} base.BaseResponse{data=admindto.Paginated[admindto.AuditLogResponse]}
// @Router   /audit-logs [get]
func (h *Handler) ListAuditLogs(c *gin.Context) {
	p := page(c)
	f := auditFilter(c, p)
	entries, total, err := h.svc.Auditor.List(c.Request.Context(), f)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, paginated(mapEach(entries, func(e *entities.AdminAuditLog) admindto.AuditLogResponse {
		resp := admindto.AuditLogResponse{
			ID: e.ID, CreatedAt: e.CreatedAt, Action: e.Action, TargetType: e.TargetType,
			TargetID: e.TargetID, Details: e.Details, IP: e.IP,
		}
		if e.Admin != nil {
			a := toAdmin(e.Admin)
			resp.Admin = &a
		}
		return resp
	}), p, total))
}
