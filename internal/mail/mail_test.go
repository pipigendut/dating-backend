package mail

import (
	"strings"
	"testing"
)

func TestRenderEscapesHTMLButNotText(t *testing.T) {
	r, err := Render("test", map[string]string{"Provider": "<resend>"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Subject != "Swipee test email via <resend>" {
		t.Fatalf("subject = %q", r.Subject)
	}
	if !strings.Contains(r.HTML, "&lt;resend&gt;") || strings.Contains(r.HTML, "<resend>") {
		t.Fatal("the HTML body does not escape data")
	}
	if !strings.Contains(r.HTML, "<title>Swipee test email via &lt;resend&gt;</title>") {
		t.Fatal("the layout has no title")
	}
	if !strings.Contains(r.Text, "sent through <resend>.") {
		t.Fatalf("text = %q", r.Text)
	}
}

func TestRenderUnknownTemplate(t *testing.T) {
	if _, err := Render("nope", nil); err == nil {
		t.Fatal("an unknown template rendered")
	}
}
