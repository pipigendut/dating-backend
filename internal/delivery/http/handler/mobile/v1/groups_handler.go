package v1

import (
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"

	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	mapper "github.com/pipigendut/dating-backend/internal/delivery/http/mapper"
	_ "github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/services"
	"github.com/pipigendut/dating-backend/internal/weblinks"
	"gorm.io/gorm"
)

type GroupHandler struct {
	groupService   services.GroupService
	storageService *services.MediaService
}

func NewGroupHandler(groupSvc services.GroupService, storageService *services.MediaService) *GroupHandler {
	return &GroupHandler{
		groupService:   groupSvc,
		storageService: storageService,
	}
}

// CreateGroup godoc
// @Summary      Create a group
// @Description  Creates a new group entity with the authenticated user as the owner.
// @Tags         groups
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request body dtov1.CreateGroupRequest true "Group details"
// @Success      200  {object}  base.BaseResponse{data=dtov1.GroupResponse} "Created group details"
// @Router       /groups [post]
func (h *GroupHandler) CreateGroup(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	var req dtov1.CreateGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}

	group, err := h.groupService.CreateGroup(c.Request.Context(), userID, req.Name)
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to create group", err.Error())
		return
	}

	base.OK(c, group)
}

// GetMyGroup godoc
// @Summary      Get user's group
// @Description  Fetches the details of the single group the authenticated user belongs to, including its members.
// @Tags         groups
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  base.BaseResponse{data=dtov1.GroupResponse} "Group details"
// @Failure      404  {object}  base.BaseResponse "Group not found"
// @Router       /groups/me [get]
func (h *GroupHandler) GetMyGroup(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)

	group, err := h.groupService.GetMyGroup(c.Request.Context(), userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			base.OK(c, nil)
			return
		}
		base.Error(c, http.StatusInternalServerError, "Failed to fetch group", err.Error())
		return
	}

	// Map members
	members := make([]dtov1.UserResponse, len(group.Members))
	for i, m := range group.Members {
		if m.User != nil {
			members[i] = mapper.ToUserResponse(m.User, h.storageService)
		}
	}

	resp := dtov1.GroupResponse{
		ID:        group.ID,
		EntityID:  group.EntityID,
		Name:      group.Name,
		CreatedBy: group.CreatedBy,
		Members:   members,
	}

	base.OK(c, resp)
}

// InviteToGroup godoc
// @Summary      Invite user to group
// @Description  Invites another user to join a specific group.
// @Tags         groups
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "Group ID"
// @Param        request body dtov1.InviteToGroupRequest true "Invite details"
// @Success      200  {object}  base.BaseResponse "Successfully invited"
// @Router       /groups/{id}/invite [post]
func (h *GroupHandler) InviteToGroup(c *gin.Context) {
	groupID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid group ID", err.Error())
		return
	}

	var req dtov1.InviteToGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}

	if err := h.groupService.InviteToGroup(c.Request.Context(), groupID, req.UserID); err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to invite to group", err.Error())
		return
	}

	base.OK(c, nil)
}

// GenerateInviteLink godoc
// @Summary      Generate group invite link
// @Description  Creates a secure, single-use invite link for a group.
// @Tags         groups
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id   path      string  true  "Group ID"
// @Success      200  {object}  base.BaseResponse{data=string} "Invite Link"
// @Router       /groups/{id}/invite-link [post]
func (h *GroupHandler) GenerateInviteLink(c *gin.Context) {
	groupIDStr := c.Param("id")
	groupID, err := uuid.Parse(groupIDStr)
	if err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid Group ID", nil)
		return
	}

	userID := c.MustGet("userID").(uuid.UUID)

	// Check if user is member
	isMember, err := h.groupService.IsGroupMember(c.Request.Context(), groupID, userID)
	if err != nil || !isMember {
		base.Error(c, http.StatusForbidden, "Only group members can generate invite links", nil)
		return
	}

	invite, err := h.groupService.GenerateInviteLink(c.Request.Context(), groupID, userID)
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to generate invite", err.Error())
		return
	}

	base.OK(c, weblinks.GroupInvite(invite.Token))
}

// ValidateInvite godoc
// @Summary      Validate invite token
// @Description  Checks if an invite token is valid, not expired, and not used.
// @Tags         groups
// @Accept       json
// @Produce      json
// @Param        token  query     string  true  "Invite Token"
// @Success      200  {object}  base.BaseResponse{data=map[string]interface{}}
// @Router       /group-invites/validate [get]
func (h *GroupHandler) ValidateInvite(c *gin.Context) {
	token := c.Query("token")
	if token == "" {
		base.Error(c, http.StatusBadRequest, "Token is required", nil)
		return
	}

	invite, err := h.groupService.ValidateInvite(c.Request.Context(), token)
	if err != nil {
		base.Error(c, http.StatusBadRequest, err.Error(), nil)
		return
	}

	base.OK(c, gin.H{
		"group_id":   invite.GroupID,
		"group_name": invite.Group.Name,
		"is_valid":   true,
	})
}

// AcceptInvite godoc
// @Summary      Accept group invitation
// @Description  Uses a valid token to join a group and update the user's active entity.
// @Tags         groups
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request body dtov1.AcceptInviteRequest true "Token payload"
// @Success      200  {object}  base.BaseResponse
// @Router       /group-invites/accept [post]
func (h *GroupHandler) AcceptInvite(c *gin.Context) {
	var req dtov1.AcceptInviteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}

	userID := c.MustGet("userID").(uuid.UUID)

	err := h.groupService.AcceptInvite(c.Request.Context(), req.Token, userID)
	if err != nil {
		base.Error(c, http.StatusBadRequest, err.Error(), nil)
		return
	}

	base.OK(c, "Successfully joined the group")
}

// KickMember godoc
// @Summary      Kick group member
// @Description  Allows owner to kick a specific member
// @Tags         groups
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        group_id path string true "Group ID"
// @Param        user_id path string true "User ID to Kick"
// @Success      200  {object}  base.BaseResponse
// @Router       /groups/{group_id}/members/{user_id} [delete]
func (h *GroupHandler) KickMember(c *gin.Context) {
	ownerID := c.MustGet("userID").(uuid.UUID)
	groupID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid group ID", err.Error())
		return
	}
	targetUserID, err := uuid.Parse(c.Param("user_id"))
	if err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid user ID", err.Error())
		return
	}

	if err := h.groupService.KickMember(c.Request.Context(), groupID, ownerID, targetUserID); err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to kick member", err.Error())
		return
	}

	base.OK(c, nil)
}

// LeaveGroup godoc
// @Summary      Leave group
// @Description  Member leaves their group
// @Tags         groups
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        group_id path string true "Group ID"
// @Success      200  {object}  base.BaseResponse
// @Router       /groups/{group_id}/leave [post]
func (h *GroupHandler) LeaveGroup(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	groupID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid group ID", err.Error())
		return
	}

	if err := h.groupService.LeaveGroup(c.Request.Context(), groupID, userID); err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to leave group", err.Error())
		return
	}

	base.OK(c, nil)
}

// DisbandGroup godoc
// @Summary      Disband group
// @Description  Owner deletes the entire group
// @Tags         groups
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        group_id path string true "Group ID"
// @Success      200  {object}  base.BaseResponse
// @Router       /groups/{group_id} [delete]
func (h *GroupHandler) DisbandGroup(c *gin.Context) {
	ownerID := c.MustGet("userID").(uuid.UUID)
	groupID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid group ID", err.Error())
		return
	}

	if err := h.groupService.DisbandGroup(c.Request.Context(), groupID, ownerID); err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to disband group", err.Error())
		return
	}

	base.OK(c, nil)
}
