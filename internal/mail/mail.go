// Package mail holds the app's emails: one template per email, rendered into
// a subject, an HTML body and a plain-text body. Which provider sends them is
// not its concern (see services.MailService).
//
// An email named "x" is three files in templates/: x.subject.txt, x.html
// (wrapped in layout.html) and x.txt.
package mail

import (
	"bytes"
	"embed"
	"fmt"
	htmltemplate "html/template"
	"strings"
	texttemplate "text/template"
)

//go:embed templates/*
var files embed.FS

// Rendered is an email ready to send.
type Rendered struct {
	Subject string
	HTML    string
	Text    string
}

// Render renders template name with data. data is available as .Data, next
// to .AppName.
func Render(name string, data any) (*Rendered, error) {
	view := map[string]any{"AppName": AppName, "Data": data}

	subject, err := renderText("templates/"+name+".subject.txt", view)
	if err != nil {
		return nil, err
	}
	text, err := renderText("templates/"+name+".txt", view)
	if err != nil {
		return nil, err
	}
	page, err := htmltemplate.ParseFS(files, "templates/layout.html", "templates/"+name+".html")
	if err != nil {
		return nil, fmt.Errorf("mail template %s: %w", name, err)
	}
	var html bytes.Buffer
	view["Subject"] = subject
	if err := page.ExecuteTemplate(&html, "layout.html", view); err != nil {
		return nil, fmt.Errorf("mail template %s: %w", name, err)
	}
	return &Rendered{Subject: subject, HTML: html.String(), Text: text}, nil
}

// AppName is how emails name the app.
const AppName = "Swipee"

func renderText(path string, view any) (string, error) {
	t, err := texttemplate.ParseFS(files, path)
	if err != nil {
		return "", fmt.Errorf("mail template %s: %w", path, err)
	}
	var out bytes.Buffer
	if err := t.Execute(&out, view); err != nil {
		return "", fmt.Errorf("mail template %s: %w", path, err)
	}
	return strings.TrimSpace(out.String()), nil
}
