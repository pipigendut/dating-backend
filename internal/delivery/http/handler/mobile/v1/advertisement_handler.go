package v1

import (
	"net/http"

	"github.com/gin-gonic/gin"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"
)

// GetAdvertisements godoc
// @Summary      Get active advertisements
// @Description  Returns a list of active ads filtered by placement.
// @Tags         advertisements
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        placement  query     string  false  "Placement filter (carousel, popup_modal, etc)"
// @Success      200      {object}  base.BaseResponse{data=[]dtov1.AdResponse}
// @Failure      500      {object}  base.BaseResponse
// @Router       /advertisements [get]
func (h *MasterHandler) GetAdvertisements(c *gin.Context) {
	placement := c.Query("placement")
	ads, err := h.adService.GetActiveAds(placement)
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to retrieve ads", err.Error())
		return
	}

	results := make([]dtov1.AdResponse, 0, len(ads))
	for _, a := range ads {
		// An image uploaded from the admin dashboard wins over an external URL.
		imageURL := a.ImageURL
		if a.Media != nil {
			imageURL = h.media.MediaURL(a.Media)
		}
		results = append(results, dtov1.AdResponse{
			ID:        a.ID.String(),
			Source:    a.Source,
			Placement: a.Placement,
			ImageURL:  imageURL,
			Link:      a.Link,
			Sponsor:   a.Sponsor,
			Active:    a.IsActive,
			Order:     a.SortOrder,
		})
	}

	base.OK(c, results)
}
