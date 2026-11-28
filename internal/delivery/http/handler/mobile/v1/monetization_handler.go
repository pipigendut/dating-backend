package v1

import (
	"errors"
	"net/http"
	"sort"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/services"
)

type MonetizationHandler struct {
	subService services.SubscriptionService
}

func NewMonetizationHandler(subService services.SubscriptionService) *MonetizationHandler {
	return &MonetizationHandler{subService: subService}
}

// GetProducts godoc
// @Summary      What is for sale
// @Description  Active plans with their features and the products selling them for a number of days, and boost and crush products. On the web a product is paid as an order (POST /payments/orders); in the app stores it is bought with the store SDK by its store product ID.
// @Tags         Monetization
// @Produce      json
// @Security     BasicAuth
// @Success      200 {object} base.BaseResponse{data=dtov1.CatalogResponse}
// @Router       /products [get]
func (h *MonetizationHandler) GetProducts(c *gin.Context) {
	products, err := h.subService.GetProducts(c.Request.Context())
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to get products", nil)
		return
	}
	base.OK(c, toCatalog(products))
}

func toCatalog(products []entities.Product) dtov1.CatalogResponse {
	out := dtov1.CatalogResponse{Plans: []dtov1.PlanOffer{}, Consumables: []dtov1.ProductItem{}}
	planIndex := map[uuid.UUID]int{}
	for i := range products {
		p := &products[i]
		item := dtov1.ProductItem{
			Code: p.Code, Name: p.Name, Kind: string(p.Kind), Days: p.Days, ItemType: p.ItemType, Amount: p.Amount,
			Price: p.Price, Currency: p.Currency, AppleProductID: p.AppleProductID, GoogleProductID: p.GoogleProductID,
		}
		if p.Kind != entities.ProductSubscription || p.Plan == nil {
			out.Consumables = append(out.Consumables, item)
			continue
		}
		idx, ok := planIndex[p.Plan.ID]
		if !ok {
			offer := dtov1.PlanOffer{ID: p.Plan.ID, Name: p.Plan.Name, Rank: p.Plan.Rank, Features: make([]dtov1.PlanFeature, 0, len(p.Plan.Features))}
			for _, f := range p.Plan.Features {
				offer.Features = append(offer.Features, dtov1.PlanFeature{
					FeatureKey: f.FeatureKey, DisplayTitle: f.DisplayTitle, Category: f.Category, Icon: f.Icon,
					IsConsumable: f.IsConsumable, Amount: f.Amount,
				})
			}
			idx = len(out.Plans)
			planIndex[p.Plan.ID] = idx
			out.Plans = append(out.Plans, offer)
		}
		out.Plans[idx].Products = append(out.Plans[idx].Products, item)
	}
	sort.SliceStable(out.Plans, func(i, j int) bool { return out.Plans[i].Rank < out.Plans[j].Rank })
	return out
}

// GetStatus godoc
// @Summary Get current user's subscription status and features
// @Tags Monetization
// @Produce json
// @Security BearerAuth
// @Success 200 {object} base.BaseResponse
// @Router /monetization/status [get]
func (h *MonetizationHandler) GetStatus(c *gin.Context) {
	val, exists := c.Get("userID")
	if !exists {
		// Fallback for some routers that might use different key
		val, exists = c.Get("user_id")
	}

	if !exists {
		base.Error(c, http.StatusUnauthorized, "User not authenticated", "")
		return
	}

	userID := val.(uuid.UUID)
	status, err := h.subService.GetStatus(c.Request.Context(), userID)
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to get subscription status", err.Error())
		return
	}
	base.OK(c, status)
}

// GetBoostAvailability godoc
// @Summary Check if user has boosts available and current boost status
// @Tags Monetization
// @Produce json
// @Security BearerAuth
// @Success 200 {object} base.BaseResponse
// @Router /boosts/availability [get]
func (h *MonetizationHandler) GetBoostAvailability(c *gin.Context) {
	val, exists := c.Get("userID")
	if !exists {
		base.Error(c, http.StatusUnauthorized, "User not authenticated", nil)
		return
	}
	userID := val.(uuid.UUID)

	entityID, err := uuid.Parse(c.Query("entity_id"))
	if err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid entity_id parameter", err.Error())
		return
	}

	status, err := h.subService.GetStatus(c.Request.Context(), userID)
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to get boost availability", err.Error())
		return
	}

	isBoosted, expiresAt, err := h.subService.BoostStatus(c.Request.Context(), userID, entityID)
	if err != nil {
		if errors.Is(err, services.ErrNotEntityOwner) {
			base.Error(c, http.StatusForbidden, "Failed to check boost status", err.Error())
			return
		}
		base.Error(c, http.StatusInternalServerError, "Failed to check boost status", err.Error())
		return
	}

	boostAmount := status.Consumables["boost"]
	base.OK(c, gin.H{
		"has_boost":    boostAmount > 0,
		"boost_amount": boostAmount,
		"is_boosted":   isBoosted,
		"expires_at":   expiresAt,
	})
}

// ActivateBoost godoc
// @Summary Activate a boost for the user
// @Tags Monetization
// @Produce json
// @Security BearerAuth
// @Param request body dtov1.ActivateBoostRequest true "Boost activation details"
// @Success 200 {object} base.BaseResponse
// @Router /boosts/activate [post]
func (h *MonetizationHandler) ActivateBoost(c *gin.Context) {
	val, exists := c.Get("userID")
	if !exists {
		base.Error(c, http.StatusUnauthorized, "User not authenticated", nil)
		return
	}
	userID := val.(uuid.UUID)

	var req dtov1.ActivateBoostRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}

	boost, err := h.subService.ActivateBoost(c.Request.Context(), userID, req.EntityID)
	if err != nil {
		if errors.Is(err, services.ErrNotEntityOwner) {
			base.Error(c, http.StatusForbidden, "Failed to activate boost", err.Error())
			return
		}
		base.Error(c, http.StatusBadRequest, "Failed to activate boost", err.Error())
		return
	}

	base.OK(c, gin.H{
		"message":    "Boost activated successfully",
		"expires_at": boost.ExpiresAt,
	})
}
