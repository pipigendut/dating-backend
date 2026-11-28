package origins

import "testing"

func TestAllowed(t *testing.T) {
	cases := []struct {
		name    string
		appEnv  string
		allowed string
		origin  string
		want    bool
	}{
		{"the API's own host", "production", "", "https://api.example.com", true},
		{"a foreign origin in production", "production", "", "https://evil.example", false},
		{"a listed origin in production", "production", "https://app.example.com, https://admin.example.com", "https://admin.example.com", true},
		{"an unlisted origin in production", "production", "https://app.example.com", "https://evil.example", false},
		{"listed case-insensitively", "production", "https://App.Example.com", "https://app.example.com", true},
		{"wildcard", "production", "*", "https://anything.example", true},
		{"any origin in development", "development", "", "http://localhost:8081", true},
		{"an explicit list also applies in development", "development", "https://app.example.com", "http://localhost:8081", false},
		{"a malformed origin", "development", "", "://bad", false},
		{"an origin without a host", "development", "", "null", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("APP_ENV", tc.appEnv)
			t.Setenv(Env, tc.allowed)
			if got := Allowed(tc.origin, "api.example.com"); got != tc.want {
				t.Fatalf("Allowed(%q) = %v, want %v", tc.origin, got, tc.want)
			}
		})
	}
}

func TestList(t *testing.T) {
	t.Setenv(Env, " https://app.example.com, ,http://localhost:8081 ,")
	got := List()
	want := []string{"https://app.example.com", "http://localhost:8081"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("List() = %q, want %q", got, want)
	}
	t.Setenv(Env, "")
	if got := List(); len(got) != 0 {
		t.Fatalf("List() of an empty variable = %q, want none", got)
	}
}
