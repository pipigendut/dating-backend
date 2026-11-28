package adminsvc

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/pipigendut/dating-backend/internal/appversion"
	"github.com/pipigendut/dating-backend/internal/infra/seeds"
)

// The minimum versions are MAJOR.MINOR.PATCH and the store links https.
func TestAppVersionConfigValidation(t *testing.T) {
	cases := []struct {
		key, value string
		ok         bool
	}{
		{appversion.ConfigMinIOS, `"1.4.0"`, true},
		{appversion.ConfigMinAndroid, `"10.0.12"`, true},
		{appversion.ConfigMinIOS, `"1.4"`, false},
		{appversion.ConfigMinIOS, `"v1.4.0"`, false},
		{appversion.ConfigMinAndroid, `""`, false},
		{appversion.ConfigMinAndroid, `140`, false},
		{appversion.ConfigAppStoreURL, `"https://apps.apple.com/app/id123"`, true},
		{appversion.ConfigPlayStoreURL, `"https://play.google.com/store/apps/details?id=app.swipee"`, true},
		{appversion.ConfigAppStoreURL, `"http://apps.apple.com/app/id123"`, false},
		{appversion.ConfigPlayStoreURL, `"play.google.com/store"`, false},
		{appversion.ConfigPlayStoreURL, `"https://"`, false},
	}
	for _, tc := range cases {
		err := validateConfigValue(tc.key, json.RawMessage(tc.value))
		if tc.ok && err != nil {
			t.Errorf("%s = %s: %v", tc.key, tc.value, err)
		}
		if !tc.ok && !errors.Is(err, ErrValidation) {
			t.Errorf("%s = %s accepted", tc.key, tc.value)
		}
	}
}

// Every config starts with a value the dashboard would accept.
func TestSeededConfigsAreValid(t *testing.T) {
	for _, cfg := range seeds.AppConfigs(false) {
		if err := validateConfigValue(cfg.Key, json.RawMessage(cfg.Value)); err != nil {
			t.Errorf("%s: %v", cfg.Key, err)
		}
	}
}
