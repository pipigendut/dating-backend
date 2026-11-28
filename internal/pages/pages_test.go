package pages

import (
	"strings"
	"testing"
)

func TestSanitize(t *testing.T) {
	in := `<h1 onclick="steal()">Help</h1><p style="color:red">Write to <a href="mailto:help@example.com">us</a>.</p>` +
		`<script>alert(1)</script><img src=x onerror="alert(2)"><a href="javascript:alert(3)">x</a>` +
		`<ul><li>One</li></ul><a href="https://example.com/faq">FAQ</a>`
	out := Sanitize(in)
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

func TestIsPage(t *testing.T) {
	if !IsPage(Help) || !IsPage(Terms) || !IsPage(Privacy) ||
		IsPage("email_provider") || IsPage("") {
		t.Fatal("only the page configs are pages")
	}
}

// The website's own markup survives an admin's save: placeholders and the
// stylesheet's classes; a class cannot smuggle anything else in.
func TestSanitizeKeepsTheSiteMarkup(t *testing.T) {
	out := Sanitize(`<p class="updated">Effective <mark>[[DATE]]</mark></p><p class="x" onclick="y">z</p>`)
	if !strings.Contains(out, `<p class="updated">Effective <mark>[[DATE]]</mark></p>`) || strings.Contains(out, "onclick") {
		t.Fatalf("got %s", out)
	}
	if out := Sanitize(`<a href="/privacy">Privacy</a>`); out != `<a href="/privacy">Privacy</a>` {
		t.Fatalf("got %s", out)
	}
	if out := Sanitize(`<p class="a&quot; onclick=&quot;b">c</p>`); strings.Contains(out, "onclick") || strings.Contains(out, "class") {
		t.Fatalf("a class with quotes went through: %s", out)
	}
}
