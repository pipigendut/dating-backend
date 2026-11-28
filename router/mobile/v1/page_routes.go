package v1

import "github.com/gin-gonic/gin"

func registerPageRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	// Read by the web app's build (scripts/write-pages.js), before any sign-in.
	v1.GET("/pages/:key", cfg.BasicAuthMiddleware, h.Page.GetPage)
}
