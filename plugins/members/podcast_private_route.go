package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

// privateHeaders are the headers of every answer of the private feed: a link
// that is one member's secret is never kept by a shared cache.
func privateHeaders() map[string]string {
	return map[string]string{"Cache-Control": "private, no-store"}
}

// servePrivateFeed answers GET /podcast/{file}: the private feed of the member
// whose token is in the file name. A malformed name is refused before any
// database work; an unknown or revoked token is a plain 404. A plan that no
// longer holds gets the one-item lapsed feed. The query string is never read,
// no cookie is set and the token is never logged.
func servePrivateFeed(r sdk.HTTPRequest) sdk.HTTPResponse {
	notFound := sdk.HTTPResponse{Status: http.StatusNotFound, Headers: privateHeaders(), Body: "not found"}
	tok := feedTokenOf(r.PathValues["file"])
	if tok == "" {
		return notFound
	}
	hash := hashToken(tok)
	var row *struct {
		ID        int64  `json:"id"`
		MemberID  int64  `json:"member_id"`
		TokenHash string `json:"token_hash"`
	}
	if err := dbJSON(sqlFeedTokenLookup, &row, hash); err != nil {
		logWarn("podcast: private lookup " + hostCode(err))
		return privateUnavailable()
	}
	if row == nil || !ctEq(row.TokenHash, hash) {
		return notFound
	}
	p, err := planOf(row.MemberID)
	if err != nil {
		logWarn("podcast: private plan " + hostCode(err))
		return privateUnavailable()
	}
	grace := defaultGraceDays
	if s, err := loadSettings(); err == nil {
		grace = s.graceDays()
	}
	show, err := loadShow()
	if err != nil {
		logWarn("podcast: private show " + hostCode(err))
		return privateUnavailable()
	}
	origin, _ := siteBase()
	feedURL := privateFeedURL(origin, tok)
	at := now()
	var body, etag string
	if paid, _ := holdsPaid(p, at, grace); paid {
		body, etag, err = assemblePrivate(show, origin, feedURL, grantedTiers(p, at, grace))
		if err != nil {
			logWarn("podcast: private feed " + hostCode(err))
			return privateUnavailable()
		}
	} else {
		body, etag = lapsedFeed(show, origin, feedURL)
	}
	countFetch(row.ID, r.Headers["user-agent"])
	headers := privateHeaders()
	headers["ETag"] = etag
	if etagMatch(r.Headers["if-none-match"], etag) {
		return sdk.HTTPResponse{Status: http.StatusNotModified, Headers: headers}
	}
	headers["Content-Type"] = "application/rss+xml; charset=utf-8"
	return sdk.HTTPResponse{Status: http.StatusOK, Headers: headers, Body: body}
}

// privateUnavailable is the 503 of the private feed, kept out of shared caches.
func privateUnavailable() sdk.HTTPResponse {
	res := unavailable()
	if res.Headers == nil {
		res.Headers = map[string]string{}
	}
	res.Headers["Cache-Control"] = "private, no-store"
	return res
}

// countFetch records one answered fetch of a token: its UTC day and the hashed
// name of the app. It fails open: a counting error never costs the feed.
func countFetch(tokenID int64, userAgent string) {
	at := now()
	if _, err := dbExecN(sqlFeedFetch, tokenID, at.UTC().Format("2006-01-02"), appOf(userAgent), timeArg(at)); err != nil {
		logWarn("podcast: fetch count " + hostCode(err))
	}
}
