package v1

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/services"
)

type PromotionHandler struct {
	promotions services.PromotionService
}

func NewPromotionHandler(promotions services.PromotionService) *PromotionHandler {
	return &PromotionHandler{promotions: promotions}
}

// RedeemCode godoc
// @Summary      Redeem a promo code
// @Description  Gives the rewards of the promotion behind the code: days of a plan (added to a running subscription, never moving to a lower plan) and boosts or crushes.
// @Tags         promotions
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        request  body      dtov1.RedeemCodeRequest  true  "Code"
// @Success      200  {object}  base.BaseResponse{data=dtov1.RedeemCodeResponse}
// @Failure      404  {object}  base.BaseResponse "Not a valid code, or it has ended"
// @Failure      409  {object}  base.BaseResponse "Already used by this user as often as allowed"
// @Failure      410  {object}  base.BaseResponse "Used up"
// @Router       /promotions/redeem [post]
func (h *PromotionHandler) RedeemCode(c *gin.Context) {
	var req dtov1.RedeemCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Enter a code", err.Error())
		return
	}
	redemption, promotion, err := h.promotions.Redeem(c.Request.Context(), c.MustGet("userID").(uuid.UUID), req.Code)
	switch {
	case errors.Is(err, services.ErrPromoCodeInvalid):
		base.Error(c, http.StatusNotFound, "This code isn't valid or has expired", nil)
		return
	case errors.Is(err, services.ErrPromoAlreadyRedeemed):
		base.Error(c, http.StatusConflict, "You've already used this code", nil)
		return
	case errors.Is(err, services.ErrPromoUsedUp):
		base.Error(c, http.StatusGone, "This code has been used up", nil)
		return
	case err != nil:
		base.Error(c, http.StatusInternalServerError, "Could not redeem the code", err.Error())
		return
	}
	base.OK(c, toRedeemResponse(promotion, redemption))
}

func toRedeemResponse(p *entities.Promotion, r *entities.PromotionRedemption) dtov1.RedeemCodeResponse {
	resp := dtov1.RedeemCodeResponse{Promotion: p.Name, Description: p.Description, Rewards: make([]dtov1.GrantedReward, 0, len(r.Rewards))}
	for _, g := range r.Rewards {
		resp.Rewards = append(resp.Rewards, dtov1.GrantedReward{
			Kind: string(g.Kind), Plan: g.Plan, Days: g.Days, Until: g.Until, ItemType: g.ItemType, Amount: g.Amount,
		})
	}
	return resp
}
