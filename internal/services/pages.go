package services

import "github.com/microcosm-cc/bluemonday"

// Pages are app configs holding a page of the website, written by admins
// and built into a static page with the web app (dating-mobile
// scripts/write-pages.js).
const ConfigHelpPage = "help_page"

// PageConfigs are the configs the public pages endpoint serves.
var PageConfigs = []string{ConfigHelpPage}

// IsPageConfig reports whether key is a page anyone may read.
func IsPageConfig(key string) bool {
	for _, k := range PageConfigs {
		if k == key {
			return true
		}
	}
	return false
}

// pageHTML is what an admin's HTML may contain: text formatting, headings,
// lists, links, images and tables; no scripts, styles or event handlers.
var pageHTML = func() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.RequireNoReferrerOnLinks(true)
	p.AddTargetBlankToFullyQualifiedLinks(true)
	return p
}()

// SanitizePageHTML keeps only the safe part of an admin's HTML: the page is
// served from the web app's own domain.
func SanitizePageHTML(html string) string {
	return pageHTML.Sanitize(html)
}
