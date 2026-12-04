package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/pipigendut/dating-backend/internal/delivery/http/clientinfo"
	"github.com/pipigendut/dating-backend/internal/origins"
	"github.com/pipigendut/dating-backend/internal/providers/turnstile"
)

// corsHeaders are the request headers a browser page may send: the app's own
// (see clientinfo), the Turnstile token, the request id and the usual ones.
var corsHeaders = strings.Join([]string{
	"Authorization", "Content-Type", "Accept",
	clientinfo.HeaderPlatform, clientinfo.HeaderAppVersion, clientinfo.HeaderDeviceID,
	turnstile.Header, RequestIDHeader,
}, ", ")

var corsExposeHeaders = strings.Join([]string{
	"Retry-After", RequestIDHeader,
}, ", ")

// CORS lets the web app, served from another origin, call the API. Only
// origins allowed by package origins get the CORS headers; for others the
// browser blocks the response, and a preflight is refused outright. Those
// origins may send credentials: the web app's refresh token is a cookie.
func CORS() gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin == "" {
			return
		}
		preflight := c.Request.Method == http.MethodOptions && c.GetHeader("Access-Control-Request-Method") != ""
		h := c.Writer.Header()
		h.Add("Vary", "Origin")
		if !origins.Allowed(origin, c.Request.Host) {
			if preflight {
				c.AbortWithStatus(http.StatusForbidden)
			}
			return
		}
		h.Set("Access-Control-Allow-Origin", origin)
		h.Set("Access-Control-Allow-Credentials", "true")
		// Rate-limited responses say when to try again, and every response
		// echoes its X-Request-ID for client-side error reporting.
		h.Set("Access-Control-Expose-Headers", corsExposeHeaders)
		if preflight {
			h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE")
			h.Set("Access-Control-Allow-Headers", corsHeaders)
			h.Set("Access-Control-Max-Age", "600")
			c.AbortWithStatus(http.StatusNoContent)
		}
	}
}
