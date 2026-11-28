package services

import (
	"strings"
	"testing"
)

func TestSanitizePageHTML(t *testing.T) {
	in := `<h1 onclick="steal()">Help</h1><p style="color:red">Write to <a href="mailto:help@example.com">us</a>.</p>` +
		`<script>alert(1)</script><img src=x onerror="alert(2)"><a href="javascript:alert(3)">x</a>` +
		`<ul><li>One</li></ul><a href="https://example.com/faq">FAQ</a>`
	out := SanitizePageHTML(in)
	for _, gone := range []string{"<script", "onclick", "onerror", "style=", "javascript:"} {
		if strings.Contains(out, gone) {
			t.Errorf("kept %q: %s", gone, out)
		}
	}
	for _, kept := range []string{"<h1>Help</h1>", `href="mailto:help@example.com"`, "<li>One</li>", `href="https://example.com/faq"`, `rel="nofollow noreferrer noopener"`, `target="_blank"`} {
		if !strings.Contains(out, kept) {
			t.Errorf("lost %q: %s", kept, out)
		}
	}
}

func TestIsPageConfig(t *testing.T) {
	if !IsPageConfig(ConfigHelpPage) || IsPageConfig("email_provider") || IsPageConfig("") {
		t.Fatal("only the page configs are pages")
	}
}
