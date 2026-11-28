package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/pipigendut/dating-backend/internal/appversion"
	"github.com/pipigendut/dating-backend/internal/delivery/http/clientinfo"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
)

// ConfigReader reads app configs from the cached config service.
type ConfigReader interface {
	String(key string) string
}

// MinAppVersion refuses requests from iOS and Android builds older than the
// configured minimum (min_app_version_ios, min_app_version_android) with 426
// and errors {"code": "update_required", "update_url": <store link>}, so the
// app shows its update screen. A phone that sends no version, or one that is
// not MAJOR.MINOR.PATCH, is refused too. The web app and requests that say
// no platform pass.
func MinAppVersion(configs ConfigReader) gin.HandlerFunc {
	return func(c *gin.Context) {
		client := clientinfo.From(c)
		keys, ok := appversion.ForPlatform(client.Platform)
		if !ok {
			return
		}
		min, err := appversion.Parse(configs.String(keys.Min))
		if err != nil {
			// Checked when an admin saves it; there is no minimum to apply.
			return
		}
		if v, err := appversion.Parse(client.AppVersion); err == nil && !v.Less(min) {
			return
		}
		base.Error(c, http.StatusUpgradeRequired, "Update Swipee to keep using it", gin.H{
			"code":       "update_required",
			"update_url": configs.String(keys.UpdateURL),
		})
		c.Abort()
	}
}
