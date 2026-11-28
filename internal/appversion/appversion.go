// Package appversion compares the app's versions and holds the configs that
// set the oldest iOS and Android builds the server still serves.
package appversion

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/pipigendut/dating-backend/internal/entities"
)

// The app configs: the oldest version each store app may be, and where to
// update it.
const (
	ConfigMinIOS       = "min_app_version_ios"
	ConfigMinAndroid   = "min_app_version_android"
	ConfigAppStoreURL  = "app_store_url"
	ConfigPlayStoreURL = "play_store_url"
)

// Keys are the configs of a platform that has a minimum version.
type Keys struct {
	Min       string
	UpdateURL string
}

// ForPlatform returns the configs of the iOS and Android apps; the web app
// is always current, so it has none.
func ForPlatform(p entities.Platform) (Keys, bool) {
	switch p {
	case entities.PlatformIOS:
		return Keys{Min: ConfigMinIOS, UpdateURL: ConfigAppStoreURL}, true
	case entities.PlatformAndroid:
		return Keys{Min: ConfigMinAndroid, UpdateURL: ConfigPlayStoreURL}, true
	}
	return Keys{}, false
}

// Version is MAJOR.MINOR.PATCH.
type Version [3]int

// Parse reads a version written as MAJOR.MINOR.PATCH, each a whole number.
func Parse(s string) (Version, error) {
	var v Version
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return v, fmt.Errorf("%q is not a version like 1.2.3", s)
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || p != strconv.Itoa(n) {
			return v, fmt.Errorf("%q is not a version like 1.2.3", s)
		}
		v[i] = n
	}
	return v, nil
}

// Less reports whether v is older than o.
func (v Version) Less(o Version) bool {
	for i := range v {
		if v[i] != o[i] {
			return v[i] < o[i]
		}
	}
	return false
}
