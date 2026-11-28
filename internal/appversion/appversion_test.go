package appversion

import (
	"testing"

	"github.com/pipigendut/dating-backend/internal/entities"
)

func TestParse(t *testing.T) {
	good := map[string]Version{"1.0.0": {1, 0, 0}, "0.9.12": {0, 9, 12}, "10.20.30": {10, 20, 30}}
	for s, want := range good {
		if got, err := Parse(s); err != nil || got != want {
			t.Errorf("Parse(%q) = %v, %v; want %v", s, got, err, want)
		}
	}
	for _, s := range []string{"", "1", "1.2", "1.2.3.4", "1.2.x", "v1.2.3", "1.-2.3", "1.+2.3", "01.2.3", " 1.2.3", "1.2.3-beta", "unknown"} {
		if _, err := Parse(s); err == nil {
			t.Errorf("Parse(%q) accepted", s)
		}
	}
}

func TestLessComparesNumerically(t *testing.T) {
	cases := []struct {
		a, b string
		less bool
	}{
		{"1.9.0", "1.10.0", true},
		{"1.10.0", "1.9.0", false},
		{"1.2.3", "1.2.3", false},
		{"1.2.3", "1.2.4", true},
		{"1.99.99", "2.0.0", true},
		{"2.0.0", "1.99.99", false},
	}
	for _, tc := range cases {
		a, _ := Parse(tc.a)
		b, _ := Parse(tc.b)
		if got := a.Less(b); got != tc.less {
			t.Errorf("%s < %s = %v; want %v", tc.a, tc.b, got, tc.less)
		}
	}
}

func TestForPlatform(t *testing.T) {
	if k, ok := ForPlatform(entities.PlatformIOS); !ok || k.Min != ConfigMinIOS || k.UpdateURL != ConfigAppStoreURL {
		t.Errorf("ios: %+v %v", k, ok)
	}
	if k, ok := ForPlatform(entities.PlatformAndroid); !ok || k.Min != ConfigMinAndroid || k.UpdateURL != ConfigPlayStoreURL {
		t.Errorf("android: %+v %v", k, ok)
	}
	if _, ok := ForPlatform(entities.PlatformWeb); ok {
		t.Error("the web app has no minimum version")
	}
	if _, ok := ForPlatform(""); ok {
		t.Error("an unknown platform has no minimum version")
	}
}
