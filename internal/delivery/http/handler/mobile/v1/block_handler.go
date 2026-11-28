package v1

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"
	"github.com/pipigendut/dating-backend/internal/delivery/http/mapper"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/services"
)

// blockChecker tells whether something must be hidden from a user because of
// a block. Profile endpoints answer 404 then, as if it did not exist.
type blockChecker interface {
	HiddenFrom(ctx context.Context, userID, entityID uuid.UUID) (bool, error)
}

type BlockHandler struct {
	blocks         *services.BlockService
	storageService storageUsecase
	users          userGetter
}

func NewBlockHandler(blocks *services.BlockService, storage storageUsecase, users userGetter) *BlockHandler {
	return &BlockHandler{blocks: blocks, storageService: storage, users: users}
}

func blockErrorStatus(err error) int {
	switch {
	case errors.Is(err, services.ErrEntityNotFound), errors.Is(err, services.ErrBlockNotFound):
		return http.StatusNotFound
	case errors.Is(err, services.ErrCannotBlockSelf):
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

// ListBlocked godoc
// @Summary      Users and groups you blocked
// @Tags         blocks
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  base.BaseResponse{data=[]dtov1.BlockedResponse}
// @Router       /blocks [get]
func (h *BlockHandler) ListBlocked(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	blocks, err := h.blocks.List(c.Request.Context(), userID)
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Internal server error", nil)
		return
	}
	viewer, ok := viewerOf(c, h.users)
	if !ok {
		return
	}
	out := make([]dtov1.BlockedResponse, 0, len(blocks))
	for i := range blocks {
		b := &blocks[i]
		ent := dtov1.EntityResponse{ID: b.BlockedEntityID}
		if e := b.BlockedEntity; e != nil {
			ent.Type = string(e.Type)
			if e.Type == entities.EntityTypeUser && e.User != nil {
				ur := mapper.ToPublicProfileLiteResponse(e.User, viewer, h.storageService)
				ent.User = &ur
			} else if e.Type == entities.EntityTypeGroup && e.Group != nil {
				gr := mapper.ToGroupResponse(e.Group, viewer, h.storageService)
				ent.Group = &gr
			}
		}
		out = append(out, dtov1.BlockedResponse{Entity: ent, BlockedAt: b.CreatedAt})
	}
	base.OK(c, out)
}

// Block godoc
// @Summary      Block a user or a group
// @Description  Neither side sees the other any more in discovery, likes and profiles, and a chat between them is locked (history stays readable).
// @Tags         blocks
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request body dtov1.BlockRequest true "Who to block"
// @Success      200  {object}  base.BaseResponse
// @Failure      400  {object}  base.BaseResponse "Yourself or your own group"
// @Failure      404  {object}  base.BaseResponse "No such user or group"
// @Router       /blocks [post]
func (h *BlockHandler) Block(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	var req dtov1.BlockRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}
	if err := h.blocks.Block(c.Request.Context(), userID, req.EntityID); err != nil {
		base.Error(c, blockErrorStatus(err), err.Error(), nil)
		return
	}
	base.OK(c, nil)
}

// Unblock godoc
// @Summary      Unblock a user or a group
// @Tags         blocks
// @Produce      json
// @Security     BearerAuth
// @Param        entity_id path string true "Entity ID"
// @Success      200  {object}  base.BaseResponse
// @Failure      404  {object}  base.BaseResponse "Not blocked"
// @Router       /blocks/{entity_id} [delete]
func (h *BlockHandler) Unblock(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	entityID, err := uuid.Parse(c.Param("entity_id"))
	if err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid entity ID", nil)
		return
	}
	if err := h.blocks.Unblock(c.Request.Context(), userID, entityID); err != nil {
		base.Error(c, blockErrorStatus(err), err.Error(), nil)
		return
	}
	base.OK(c, nil)
}
