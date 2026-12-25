package main

import "net/url"

// stayPath is the stay page link relative to the site, for the guest's pages.
func stayPath(tok string) string {
	return pathStay + "?" + qToken + "=" + url.QueryEscape(tok)
}

// stayURL is the absolute stay page link for emails.
func stayURL(origin, tok string) string { return origin + stayPath(tok) }

// guideReady reports a home whose stay page has something to show: a house
// guide or stay info. A hotel room is never ready and costs no query. A host
// error answers false (no link).
func guideReady(f roomFact) bool {
	if !f.home() {
		return false
	}
	if len(f.Guide) > 0 {
		return true
	}
	ok, err := hasStayInfo(f.ID)
	return err == nil && ok
}
