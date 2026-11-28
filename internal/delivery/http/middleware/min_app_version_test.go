package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/pipigendut/dating-backend/internal/appversion"
	"github.com/pipigendut/dating-backend/internal/delivery/http/clientinfo"
)

type fakeConfigs map[string]string

func (f fakeConfigs) String(key string) string { return f[key] }

func TestMinAppVersion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	configs := fakeConfigs{
		appversion.ConfigMinIOS:       "1.10.0",
		appversion.ConfigMinAndroid:   "2.0.0",
		appversion.ConfigAppStoreURL:  "https://apps.apple.com/app/id1",
		appversion.ConfigPlayStoreURL: "https://play.google.com/store/apps/details?id=x",
	}
	r := gin.New()
	r.GET("/x", MinAppVersion(configs), func(c *gin.Context) { c.Status(http.StatusNoContent) })

	call := func(platform, version string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		if platform != "" {
			req.Header.Set(clientinfo.HeaderPlatform, platform)
		}
		if version != "" {
			req.Header.Set(clientinfo.HeaderAppVersion, version)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	cases := []struct {
		name, platform, version string
		updateURL               string // empty: passes
	}{
		{"ios below", "ios", "1.9.9", configs[appversion.ConfigAppStoreURL]},
		{"ios below, compared numerically", "ios", "1.9.0", configs[appversion.ConfigAppStoreURL]},
		{"ios equal", "ios", "1.10.0", ""},
		{"ios above", "ios", "1.10.1", ""},
		{"ios without a version", "ios", "", configs[appversion.ConfigAppStoreURL]},
		{"ios with an unreadable version", "ios", "unknown", configs[appversion.ConfigAppStoreURL]},
		{"android below", "android", "1.99.0", configs[appversion.ConfigPlayStoreURL]},
		{"android equal", "android", "2.0.0", ""},
		{"android above, platform in capitals", "Android", "3.0.0", ""},
		{"web, whatever its version", "web", "0.0.1", ""},
		{"web without a version", "web", "", ""},
		{"no platform", "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := call(tc.platform, tc.version)
			if tc.updateURL == "" {
				if w.Code != http.StatusNoContent {
					t.Fatalf("status %d; want it to pass", w.Code)
				}
				return
			}
			if w.Code != http.StatusUpgradeRequired {
				t.Fatalf("status %d; want 426", w.Code)
			}
			var body struct {
				Status int `json:"status"`
				Errors struct {
					Code      string `json:"code"`
					UpdateURL string `json:"update_url"`
				} `json:"errors"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Status != http.StatusUpgradeRequired || body.Errors.Code != "update_required" || body.Errors.UpdateURL != tc.updateURL {
				t.Errorf("body %s", w.Body.String())
			}
		})
	}
}
