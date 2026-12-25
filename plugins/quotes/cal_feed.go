package main

import (
	"net/http"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// The private calendar feed: one iCalendar link for every resource and one per
// resource, for the owner's own calendar app. The link carries a random token
// (only its SHA-256 is stored); any wrong, missing or replaced token is a 404.
// The feed carries customer names. It is for the owner, never for a page.

const (
	feedDaysBack = 31
	feedMaxRows  = 3000
	// dummyHash is compared against when no token matches, so a wrong token
	// takes the same path as a right one.
	dummyHash = "0000000000000000000000000000000000000000000000000000000000000000"
)

// feedTokenSQL finds the scope of a token hash: {"resource": ""} for every
// resource, null for an unknown hash.
const feedTokenSQL = `SELECT COALESCE((SELECT jsonb_build_object('hash', token_hash, 'resource', COALESCE(resource, ''))
  FROM cal_tokens WHERE token_hash = $1::text), 'null'::jsonb)`

// feedEventsSQL reads the events of one scope between $1 and $2 (days). $3 is
// the resource, empty for all of them; covered rows only show in a feed of
// one resource.
const feedEventsSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', x.id, 'resource', x.resource, 'name', x.name,
    'date', x.date, 'state', x.state, 'customer', x.customer, 'expires_at', x.expires_at) ORDER BY x.date, x.resource, x.id), '[]'::jsonb)
FROM (SELECT d.id, d.resource, COALESCE(rc.name, d.resource) AS name, d.date, d.state, d.expires_at, COALESCE(c.name, '') AS customer
  FROM dates d LEFT JOIN resources_cache rc ON rc.slug = d.resource
    LEFT JOIN requests r ON r.id = d.request_id LEFT JOIN customers c ON c.id = r.customer_id
  WHERE d.date BETWEEN $1::date AND $2::date
    AND CASE WHEN $3::text = '' THEN d.state <> 'covered' ELSE d.resource = $3::text END
  ORDER BY d.date, d.resource, d.id LIMIT 3000) x`

// serveCalFeed is GET /cal/{file}: the file is the token and ".ics".
func serveCalFeed(r sdk.HTTPRequest) sdk.HTTPResponse {
	tok, ok := strings.CutSuffix(r.PathValues["file"], ".ics")
	if !ok || !validTokenShape(tok) {
		return notFound()
	}
	s, err := loadSettings()
	if err != nil {
		return unavailable()
	}
	if !datesOn(s) {
		return notFound()
	}
	sum := hashToken(tok)
	var scope *struct {
		Hash     string `json:"hash"`
		Resource string `json:"resource"`
	}
	if err := dbJSON(feedTokenSQL, &scope, sum); err != nil {
		return unavailable()
	}
	stored := dummyHash
	if scope != nil {
		stored = scope.Hash
	}
	if !ctEq(sum, stored) || scope == nil {
		return notFound()
	}
	zone := siteZone()
	loc, lerr := time.LoadLocation(zone)
	if lerr != nil {
		loc = time.UTC
	}
	today := siteDay(zone)
	from := today.AddDate(0, 0, -feedDaysBack).Format(dateLayout)
	to := today.AddDate(0, s.Dates.WindowMonths, 0).Format(dateLayout)
	var events []feedEvent
	if err := dbJSON(feedEventsSQL, &events, from, to, scope.Resource); err != nil {
		return unavailable()
	}
	name := "Bookings"
	if scope.Resource != "" {
		name = "Bookings: " + scope.Resource
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Headers: map[string]string{
		"Content-Type":  "text/calendar; charset=utf-8",
		"Cache-Control": "no-store",
	}, Body: writeFeedICS(name, events, now(), loc)}
}

// feedRotateSQL gives a scope a new token; the old one stops working.
const feedRotateSQL = `INSERT INTO cal_tokens (resource, token_hash) VALUES (NULLIF($1::text, ''), $2::text)
ON CONFLICT ((coalesce(resource, ''))) DO UPDATE SET token_hash = EXCLUDED.token_hash, created_at = now()`

// serveCalRotate is POST /admin/cal/rotate (owner only), body {resource}: ""
// for the feed of every resource. The link is in the answer once.
func serveCalRotate(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	return datesRoute(r, func(r sdk.HTTPRequest, s settings) sdk.HTTPResponse {
		var in struct {
			Resource string `json:"resource"`
		}
		if msg := decodeBody(r, &in); msg != "" {
			return failReply(http.StatusBadRequest, msg)
		}
		if in.Resource != "" {
			rs, err := ensureResources(s)
			if err != nil {
				return unavailable()
			}
			if !knownResource(rs, in.Resource) {
				return failReply(http.StatusBadRequest, "Pick a resource.")
			}
		}
		tok := newToken()
		if _, err := dbExecN(feedRotateSQL, in.Resource, hashToken(tok)); err != nil {
			return unavailable()
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "resource": in.Resource,
			"url": siteOrigin() + "/p/quotes/cal/" + tok + ".ics"})
	})
}
