package main

import (
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// maxFormBytes caps a customer form post.
const maxFormBytes = 16 << 10

// formBody parses an urlencoded form post of at most 16 KiB. False means a bad
// request: another content type, a base64 body, too long or not parseable.
func formBody(r sdk.HTTPRequest) (url.Values, bool) {
	mt, _, err := mime.ParseMediaType(headerValue(r.Headers, "content-type"))
	if err != nil || mt != "application/x-www-form-urlencoded" {
		return nil, false
	}
	if r.BodyB64 != "" || len(r.Body) > maxFormBytes {
		return nil, false
	}
	v, err := url.ParseQuery(r.Body)
	if err != nil {
		return nil, false
	}
	return v, true
}

// headerValue looks a request header up whatever the case of its name.
func headerValue(h map[string]string, name string) string {
	for k, v := range h {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// pageStates are the s values the quote page knows; any other is treated as empty.
var pageStates = map[string]bool{
	"accept": true, "ask": true, "decline": true, "pay": true, "nopay": true, "paid": true,
	"cancel": true, "asked": true, "declined": true, "expired": true, "superseded": true, "closed": true, "holdshort": true, "datetaken": true,
}

// quoteHref is the same-site address of the quote page for a token.
func quoteHref(token, state string, version int) string {
	q := url.Values{"t": {token}}
	if state != "" {
		q.Set("s", state)
	}
	if version > 0 {
		q.Set("v", strconv.Itoa(version))
	}
	return "/quote?" + q.Encode()
}

// backToQuote answers a form post with a redirect to the quote page.
func backToQuote(token, state string) sdk.HTTPResponse {
	return sdk.HTTPResponse{Status: http.StatusSeeOther, Headers: map[string]string{
		"Location": quoteHref(token, state, 0), "Cache-Control": "no-store"}}
}

// siteDateAt is the calendar date of a moment in the site time zone, UTC when
// the zone is unknown.
func siteDateAt(at time.Time, zone string) string {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.UTC
	}
	return at.In(loc).Format(dateLayout)
}

// pastValidUntil reports whether the valid-until day (YYYY-MM-DD) has ended in
// the site time zone. An empty date never ends.
func pastValidUntil(validUntil string, at time.Time, zone string) bool {
	return validUntil != "" && siteDateAt(at, zone) > validUntil
}
