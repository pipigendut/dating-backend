// Package origins decides which browser origins may use the API: its HTTP
// endpoints (CORS) and its WebSocket.
package origins

import (
	"net/url"
	"os"
	"strings"
)

// Env lists the allowed browser origins, comma-separated ("*": any).
const Env = "ALLOWED_ORIGINS"

// Allowed reports whether a browser page at origin may use the API served at
// host. The API's own host is always allowed (it is what native clients
// send). Others must be listed in ALLOWED_ORIGINS; outside production an unset
// list allows any, so local web builds work without setup.
func Allowed(origin, host string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, host) {
		return true
	}
	list := strings.TrimSpace(os.Getenv(Env))
	if list == "" {
		return os.Getenv("APP_ENV") != "production"
	}
	for _, a := range strings.Split(list, ",") {
		a = strings.TrimSpace(a)
		if a == "*" || strings.EqualFold(a, origin) {
			return true
		}
	}
	return false
}
