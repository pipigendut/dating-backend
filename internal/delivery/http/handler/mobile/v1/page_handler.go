package v1

import (
	"encoding/json"
	"net/http"

	"github.com/gin-gonic/gin"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	"github.com/pipigendut/dating-backend/internal/pages"
)

// pageConfigs is what PageHandler reads: the current value of a config.
type pageConfigs interface {
	Raw(key string) string
}

// PageHandler serves the website pages admins write in app configs.
type PageHandler struct {
	configs pageConfigs
}

func NewPageHandler(configs pageConfigs) *PageHandler {
	return &PageHandler{configs: configs}
}

// PageResponse is a page's HTML, already sanitized when it was saved.
type PageResponse struct {
	Key  string `json:"key" example:"help_page"`
	HTML string `json:"html"`
}

// GetPage godoc
// @Summary      A website page written in the dashboard
// @Description  The HTML of a page config (help_page, terms_page, privacy_page). The web app's build turns it into a static page.
// @Tags         pages
// @Security     BasicAuth
// @Produce      json
// @Param        key  path  string  true  "Page" Enums(help_page, terms_page, privacy_page)
// @Success      200  {object}  base.BaseResponse{data=PageResponse}
// @Failure      404  {object}  base.BaseResponse
// @Router       /pages/{key} [get]
func (h *PageHandler) GetPage(c *gin.Context) {
	key := c.Param("key")
	if !pages.IsPage(key) {
		base.Error(c, http.StatusNotFound, "Page not found", nil)
		return
	}
	var html string
	if err := json.Unmarshal([]byte(h.configs.Raw(key)), &html); err != nil {
		base.Error(c, http.StatusNotFound, "Page not found", nil)
		return
	}
	base.OK(c, PageResponse{Key: key, HTML: html})
}
