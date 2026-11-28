package weblinks

import "testing"

func TestLinks(t *testing.T) {
	t.Setenv(Env, "https://app.example.com/")
	if got, want := EventInvite("a_b-1"), "https://app.example.com/event-invite/a_b-1"; got != want {
		t.Fatalf("EventInvite = %q, want %q", got, want)
	}
	if got, want := GroupInvite("x/y"), "https://app.example.com/invite/x%2Fy"; got != want {
		t.Fatalf("GroupInvite = %q, want %q", got, want)
	}
}

func TestValidate(t *testing.T) {
	for value, ok := range map[string]bool{
		"https://app.example.com": true,
		"http://localhost:8081":   true,
		"":                        false,
		"app.example.com":         false,
		"ftp://app.example.com":   false,
	} {
		t.Setenv(Env, value)
		if err := Validate(); (err == nil) != ok {
			t.Errorf("Validate(%q) = %v, want ok=%v", value, err, ok)
		}
	}
}
