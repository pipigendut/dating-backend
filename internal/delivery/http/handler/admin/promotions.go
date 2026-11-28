package adminhandler

import (
	"github.com/gin-gonic/gin"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	admindto "github.com/pipigendut/dating-backend/internal/delivery/http/dto/admin"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	adminsvc "github.com/pipigendut/dating-backend/internal/services/admin"
)

func toPromotion(p *entities.Promotion, status adminsvc.PromotionStatus, redemptions, codes int64) admindto.PromotionResponse {
	return admindto.PromotionResponse{
		ID: p.ID, Name: p.Name, Description: p.Description, Trigger: string(p.Trigger),
		StartsAt: p.StartsAt, EndsAt: p.EndsAt, IsActive: p.IsActive, MaxTotal: p.MaxTotal, MaxPerUser: p.MaxPerUser,
		Status: string(status), RedemptionCount: redemptions, CodeCount: codes, CreatedAt: p.CreatedAt,
	}
}

func toPromoCode(c *entities.PromoCode, redemptions int64) admindto.PromoCodeResponse {
	return admindto.PromoCodeResponse{
		ID: c.ID, Code: c.Code, MaxRedemptions: c.MaxRedemptions, IsActive: c.IsActive,
		RedemptionCount: redemptions, CreatedAt: c.CreatedAt,
	}
}

func promotionDetail(c *gin.Context, d *adminsvc.PromotionDetail, err error, created bool) {
	if err != nil {
		fail(c, err)
		return
	}
	out := admindto.PromotionDetailResponse{
		PromotionResponse: toPromotion(d.Promotion, d.Status, d.RedemptionCount, int64(len(d.Codes))),
		Rewards:           make([]admindto.PromotionRewardResponse, 0, len(d.Rewards)),
		Codes:             make([]admindto.PromoCodeResponse, 0, len(d.Codes)),
	}
	for _, r := range d.Rewards {
		item := admindto.PromotionRewardResponse{Kind: string(r.Kind), PlanID: r.PlanID, Days: r.Days, ItemType: r.ItemType, Amount: r.Amount}
		if r.Plan != nil {
			item.PlanName = r.Plan.Name
		}
		out.Rewards = append(out.Rewards, item)
	}
	for i := range d.Codes {
		out.Codes = append(out.Codes, toPromoCode(&d.Codes[i], d.CodeRedemptions[d.Codes[i].ID]))
	}
	if created {
		base.Created(c, out)
		return
	}
	base.OK(c, out)
}

func promotionInput(r admindto.SavePromotionRequest) adminsvc.SavePromotionInput {
	in := adminsvc.SavePromotionInput{
		Name: r.Name, Description: r.Description, Trigger: entities.PromotionTrigger(r.Trigger),
		StartsAt: r.StartsAt, EndsAt: r.EndsAt, IsActive: r.IsActive, MaxTotal: r.MaxTotal, MaxPerUser: r.MaxPerUser,
	}
	for _, rw := range r.Rewards {
		in.Rewards = append(in.Rewards, adminsvc.RewardInput{
			Kind: entities.RewardKind(rw.Kind), PlanID: rw.PlanID, Days: rw.Days, ItemType: rw.ItemType, Amount: rw.Amount,
		})
	}
	return in
}

// ListPromotions godoc
// @Summary  Promotions, newest first
// @Tags     admin-promotions
// @Security AdminBearer
// @Param    page query int false "Page" default(1)
// @Param    page_size query int false "Page size" default(20)
// @Success  200 {object} base.BaseResponse{data=admindto.Paginated[admindto.PromotionResponse]}
// @Router   /promotions [get]
func (h *Handler) ListPromotions(c *gin.Context) {
	p := page(c)
	rows, total, err := h.svc.Promotions.List(c.Request.Context(), p)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, paginated(mapEach(rows, func(r *adminsvc.PromotionSummary) admindto.PromotionResponse {
		return toPromotion(&r.Promotion, r.Status, r.RedemptionCount, r.CodeCount)
	}), p, total))
}

// GetPromotion godoc
// @Summary  One promotion with its rewards, codes and redemption count
// @Tags     admin-promotions
// @Security AdminBearer
// @Param    id path string true "Promotion ID"
// @Success  200 {object} base.BaseResponse{data=admindto.PromotionDetailResponse}
// @Router   /promotions/{id} [get]
func (h *Handler) GetPromotion(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	d, err := h.svc.Promotions.Get(c.Request.Context(), id)
	promotionDetail(c, d, err, false)
}

// CreatePromotion godoc
// @Summary  Create a promotion
// @Tags     admin-promotions
// @Security AdminBearer
// @Param    request body admindto.SavePromotionRequest true "Promotion"
// @Success  201 {object} base.BaseResponse{data=admindto.PromotionDetailResponse}
// @Router   /promotions [post]
func (h *Handler) CreatePromotion(c *gin.Context) {
	var req admindto.SavePromotionRequest
	if !bind(c, &req) {
		return
	}
	d, err := h.svc.Promotions.Create(c.Request.Context(), actor(c), promotionInput(req))
	promotionDetail(c, d, err, true)
}

// UpdatePromotion godoc
// @Summary  Edit a promotion, replacing its rewards (the trigger cannot change; past redemptions keep what they gave)
// @Tags     admin-promotions
// @Security AdminBearer
// @Param    id path string true "Promotion ID"
// @Param    request body admindto.SavePromotionRequest true "Promotion"
// @Success  200 {object} base.BaseResponse{data=admindto.PromotionDetailResponse}
// @Router   /promotions/{id} [put]
func (h *Handler) UpdatePromotion(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.SavePromotionRequest
	if !bind(c, &req) {
		return
	}
	d, err := h.svc.Promotions.Update(c.Request.Context(), actor(c), id, promotionInput(req))
	promotionDetail(c, d, err, false)
}

// CreatePromoCodes godoc
// @Summary  Add one custom code, or generate a number of random ones, to a code promotion
// @Tags     admin-promotions
// @Security AdminBearer
// @Param    id path string true "Promotion ID"
// @Param    request body admindto.CreatePromoCodesRequest true "A code, or how many to generate"
// @Success  201 {object} base.BaseResponse{data=[]admindto.PromoCodeResponse}
// @Failure  409 {object} base.BaseResponse "The code is already used"
// @Router   /promotions/{id}/codes [post]
func (h *Handler) CreatePromoCodes(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.CreatePromoCodesRequest
	if !bind(c, &req) {
		return
	}
	codes, err := h.svc.Promotions.CreateCodes(c.Request.Context(), actor(c), id, adminsvc.CreateCodesInput{
		Code: req.Code, Count: req.Count, Length: req.Length, Prefix: req.Prefix, MaxRedemptions: req.MaxRedemptions,
	})
	if err != nil {
		fail(c, err)
		return
	}
	base.Created(c, mapEach(codes, func(code *entities.PromoCode) admindto.PromoCodeResponse { return toPromoCode(code, 0) }))
}

// UpdatePromoCode godoc
// @Summary  Turn a code on or off and set its own redemption limit
// @Tags     admin-promotions
// @Security AdminBearer
// @Param    id     path string true "Promotion ID"
// @Param    codeId path string true "Code ID"
// @Param    request body admindto.UpdatePromoCodeRequest true "Code"
// @Success  200 {object} base.BaseResponse{data=admindto.PromoCodeResponse}
// @Router   /promotions/{id}/codes/{codeId} [patch]
func (h *Handler) UpdatePromoCode(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	codeID, ok := pathID(c, "codeId")
	if !ok {
		return
	}
	var req admindto.UpdatePromoCodeRequest
	if !bind(c, &req) {
		return
	}
	code, redemptions, err := h.svc.Promotions.UpdateCode(c.Request.Context(), actor(c), id, codeID, adminsvc.UpdateCodeInput{
		IsActive: *req.IsActive, MaxRedemptions: req.MaxRedemptions,
	})
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, toPromoCode(code, redemptions))
}

// ListPromotionRedemptions godoc
// @Summary  Who redeemed the promotion and what they were given, newest first
// @Tags     admin-promotions
// @Security AdminBearer
// @Param    id        path  string true  "Promotion ID"
// @Param    page query int false "Page" default(1)
// @Param    page_size query int false "Page size" default(20)
// @Success  200 {object} base.BaseResponse{data=admindto.Paginated[admindto.PromotionRedemptionResponse]}
// @Router   /promotions/{id}/redemptions [get]
func (h *Handler) ListPromotionRedemptions(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	p := page(c)
	rows, total, err := h.svc.Promotions.Redemptions(c.Request.Context(), id, p)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, paginated(mapEach(rows, func(r *repository.PromotionRedemptionRow) admindto.PromotionRedemptionResponse {
		return admindto.PromotionRedemptionResponse{
			ID: r.ID, UserID: r.UserID, UserName: r.UserName, Code: r.Code, Rewards: r.Rewards, CreatedAt: r.CreatedAt,
		}
	}), p, total))
}
