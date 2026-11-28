// Package pages is the website pages admins write in app configs: which
// configs they are, and the HTML they may contain.
package pages

import (
	"regexp"

	"github.com/microcosm-cc/bluemonday"
)

// Pages are app configs holding a page of the website, written by admins
// and built into a static page with the web app (dating-mobile
// scripts/write-pages.js).
const (
	Help    = "help_page"
	Terms   = "terms_page"
	Privacy = "privacy_page"
)

// Keys are the configs the public pages endpoint serves.
var Keys = []string{Help, Terms, Privacy}

// IsPage reports whether key is a page anyone may read.
func IsPage(key string) bool {
	for _, k := range Keys {
		if k == key {
			return true
		}
	}
	return false
}

// pageHTML is what an admin's HTML may contain: text formatting, headings,
// lists, links, images and tables, and classes of the website's stylesheet
// (e.g. "updated"); no scripts, styles or event handlers.
var pageHTML = func() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.AllowElements("mark")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^[a-z][a-z0-9 -]*$`)).Globally()
	// Links to other sites open in a new tab and pass nothing on; the site's
	// own links (/privacy, /help) stay plain.
	p.RequireNoFollowOnLinks(false)
	p.RequireNoFollowOnFullyQualifiedLinks(true)
	p.RequireNoReferrerOnFullyQualifiedLinks(true)
	p.AddTargetBlankToFullyQualifiedLinks(true)
	return p
}()

// Sanitize keeps only the safe part of an admin's HTML: the page is
// served from the web app's own domain.
func Sanitize(html string) string {
	return pageHTML.Sanitize(html)
}
