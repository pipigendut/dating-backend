package v1

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/pipigendut/dating-backend/internal/delivery/http/clientinfo"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/services"
)

// The web app keeps its refresh token in an httpOnly cookie, out of reach of
// the page's scripts; the phones keep theirs in the system's secure storage
// and get it in the response body.
const (
	refreshCookie = "swipee_refresh"
	// Only the auth endpoints that use it get the cookie.
	refreshCookiePath = "/api/v1/auth"
)

func isWeb(c *gin.Context) bool {
	return clientinfo.From(c).Platform == entities.PlatformWeb
}

// sessionRefresh hands a new refresh token to the client: as the cookie on
// the web (and "" for the body), in the body for the phones.
func sessionRefresh(c *gin.Context, refresh string) string {
	if !isWeb(c) {
		return refresh
	}
	setRefreshCookie(c, refresh, int(services.RefreshTokenExpiry().Seconds()))
	return ""
}

// clearRefreshCookie ends the web session's cookie.
func clearRefreshCookie(c *gin.Context) {
	if isWeb(c) {
		setRefreshCookie(c, "", -1)
	}
}

// The web app and the API are one site (app.example.com and
// api.example.com), so SameSite=Strict still sends the cookie to the API,
// and to no request another site starts. It is Secure on HTTPS; local
// development over plain HTTP gets it without.
func setRefreshCookie(c *gin.Context, value string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     refreshCookie,
		Value:    value,
		Path:     refreshCookiePath,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https",
		SameSite: http.SameSiteStrictMode,
	})
}
