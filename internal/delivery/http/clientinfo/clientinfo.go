// Package clientinfo reads what the app says about itself on every request.
//
// The app sends its platform, version and install id as headers on every
// request; browsers cannot set User-Agent, so that one is the browser's own.
// All of it comes from the client and can be made up: it describes the
// device for display, statistics and choosing content (which payment methods
// to offer, too), and never decides anything about security or what a user
// is given.
package clientinfo

import (
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/pipigendut/dating-backend/internal/entities"
)

const (
	HeaderPlatform   = "X-Client-Platform"
	HeaderAppVersion = "X-App-Version"
	HeaderDeviceID   = "X-Device-ID"
)

// Info is what a request says about the app that sent it.
type Info struct {
	// Platform is empty when the header is missing or not a known platform.
	Platform   entities.Platform
	AppVersion string
	DeviceID   string
	UserAgent  string
	IP         string
}

// From reads the request's client headers, trimmed to sane lengths.
func From(c *gin.Context) Info {
	platform, _ := entities.ParsePlatform(strings.ToLower(strings.TrimSpace(c.GetHeader(HeaderPlatform))))
	return Info{
		Platform:   platform,
		AppVersion: clip(c.GetHeader(HeaderAppVersion), 32),
		DeviceID:   clip(c.GetHeader(HeaderDeviceID), 255),
		UserAgent:  clip(c.GetHeader("User-Agent"), 512),
		IP:         c.ClientIP(),
	}
}

func clip(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) > max {
		return s[:max]
	}
	return s
}
