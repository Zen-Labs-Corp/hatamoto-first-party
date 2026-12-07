package main

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const (
	maxBody    = 8192
	maxComment = 1000
	pageMax    = 20
	siteMax    = 60
	rateTTL    = 120
)

const sqlInsert = `INSERT INTO feedback (page_path, vote, comment) VALUES ($1, $2, $3)`

// see sends the reader back to the page with the outcome in ?fb=. The Location
// is always a same-site path checked by cleanPath.
func see(loc, fb string) sdk.HTTPResponse {
	sep := "?"
	if strings.Contains(loc, "?") {
		sep = "&"
	}
	return sdk.HTTPResponse{
		Status:  http.StatusSeeOther,
		Headers: map[string]string{"Location": loc + sep + "fb=" + fb, "Cache-Control": "no-store"},
	}
}

// handleFeedback stores one vote from the theme's form. It reads only the
// form, sec-fetch-site and origin: no cookie, address or visitor key.
func handleFeedback(r sdk.HTTPRequest) sdk.HTTPResponse {
	if len(r.Body) > maxBody || r.BodyB64 != "" {
		return plain(http.StatusRequestEntityTooLarge, "request too large")
	}
	form, err := url.ParseQuery(r.Body)
	if err != nil {
		return see("/", "error")
	}
	loc := "/"
	if p, ok := cleanPath(form.Get("path")); ok {
		loc = p
	}
	lookup := loc
	if i := strings.IndexAny(lookup, "?#"); i >= 0 {
		lookup = lookup[:i]
	}
	vote := form.Get("vote")
	if vote != "yes" && vote != "no" {
		return see(loc, "error")
	}
	comment := strings.TrimSpace(form.Get("comment"))
	if len(comment) > maxComment || !utf8.ValidString(comment) || strings.Contains(comment, "\x00") {
		return see(loc, "error")
	}
	fetchSite := r.Headers["sec-fetch-site"]
	if fetchSite == "cross-site" {
		return see(loc, "error")
	}
	minute := strconv.FormatInt(now().Unix()/60, 10)
	if overLimit("rl:site:"+minute, siteMax) {
		return see(loc, "thanks")
	}
	cfg := loadConfig()
	e, found, err := getByPath(lookup)
	if err != nil {
		logf("warn", "feedback lookup failed: %v", err)
		return see(loc, "error")
	}
	if !found || !visible(e, cfg.slug) || !sameSite(fetchSite, r.Headers["origin"], e.URL) {
		return see(loc, "error")
	}
	sum := sha256.Sum256([]byte(e.Path))
	if overLimit("rl:"+hex.EncodeToString(sum[:])[:16]+":"+minute, pageMax) {
		return see(loc, "thanks")
	}
	var stored any
	if vote == "no" && cfg.comment && comment != "" {
		stored = comment
	}
	if err := dbExec(sqlInsert, e.Path, vote, stored); err != nil {
		logf("warn", "feedback not stored: %v", err)
		return see(loc, "error")
	}
	return see(loc, "thanks")
}

// overLimit counts one post under key and reports whether max posts were
// already counted. The count is approximate under concurrent posts, and a kv
// failure lets the post through.
func overLimit(key string, max int) bool {
	var n int
	if _, err := kvGet(key, &n); err != nil {
		return false
	}
	if n >= max {
		return true
	}
	if err := kvSetTTL(key, n+1, rateTTL); err != nil {
		logf("warn", "rate counter not stored: %v", err)
	}
	return false
}

// sameSite decides whether a post comes from the doc's own site. cross-site
// is refused and same-origin accepted. Otherwise an Origin header must name
// the host of the doc's public url (an empty host skips the compare), and a
// post with neither header is accepted.
func sameSite(fetchSite, origin, entityURL string) bool {
	switch fetchSite {
	case "cross-site":
		return false
	case "same-origin":
		return true
	}
	if origin == "" {
		return fetchSite == ""
	}
	u, err := url.Parse(entityURL)
	if err != nil || u.Host == "" {
		return true
	}
	o, err := url.Parse(origin)
	return err == nil && strings.EqualFold(o.Host, u.Host)
}
