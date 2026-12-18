package main

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	enquiryPrefix = "listing-" // routing prefix of every enquiry form
	kindFallback  = "enquiry"  // neutral kind when the slug suffix is not a valid id
)

// kindApplication is the kind of a job application. A form picks it with a
// hidden "kind" field, which kindFor reads, so the reply to the candidate uses
// application words.
const kindApplication = "application"

var kindRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// isEnquiryForm reports whether submissions of the form are enquiries: the
// enquiry_form setting, or any slug "listing-<suffix>".
func isEnquiryForm(s settings, slug string) bool {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return false
	}
	return slug == s.EnquiryForm || (strings.HasPrefix(slug, enquiryPrefix) && len(slug) > len(enquiryPrefix))
}

// kindFor is the submission field kind when it is a valid id, else "" for the
// enquiry_form slug (unchanged behaviour), else the slug suffix with "-" changed
// to "_", else "enquiry".
func kindFor(s settings, slug string, fields map[string]any) string {
	if v, ok := fields[fieldKind].(string); ok {
		if v = strings.TrimSpace(v); kindRe.MatchString(v) {
			return v
		}
	}
	slug = strings.TrimSpace(slug)
	if slug == s.EnquiryForm {
		return ""
	}
	if k := strings.ReplaceAll(strings.TrimPrefix(slug, enquiryPrefix), "-", "_"); kindRe.MatchString(k) {
		return k
	}
	return kindFallback
}

// realtyKind reports whether the kind is one the plugin's own forms send. Those
// rows are about a visit, so the calendar file and the Enquiries tab keep the
// visit label for them.
func realtyKind(k string) bool {
	return k == kindViewing || k == kindInfo || k == kindOffer
}

// kindTitle humanises an id: "site_visit" gives "Site visit".
func kindTitle(k string) string {
	k = strings.ReplaceAll(k, "_", " ")
	r, n := utf8.DecodeRuneInString(k)
	if n == 0 {
		return ""
	}
	return string(unicode.ToUpper(r)) + k[n:]
}
