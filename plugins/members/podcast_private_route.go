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
	podcastHeadSync(podcastHeadSpan)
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
	origin, ok := feedOrigin()
	if !ok {
		return privateUnavailable()
	}
	feedURL := privateFeedURL(origin, tok)
	at := now()
	var body, etag string
	if paid, _ := holdsPaid(p, at, grace); paid {
		tiers := grantedTiers(p, at, grace)
		// The validator comes first, from a cheap stamp, so a poll that
		// still matches never assembles the feed.
		if etag, err = privateETag(show, origin, feedURL, tiers); err != nil {
			logWarn("podcast: private stamp " + hostCode(err))
			return privateUnavailable()
		}
		base := etag
		bucket := dayETag(base, signBucket(at))
		// A client holding the bucket's validator got this content with links
		// minted in the bucket, so it matches whether or not the cache holds the body.
		if etagMatch(r.Headers["if-none-match"], bucket) {
			return privateNotModified(row.ID, r.Headers["user-agent"], bucket)
		}
		cached, hit := cachedPrivate(base)
		if hit && hasPrivateAudio(cached) {
			etag = bucket
		}
		if etagMatch(r.Headers["if-none-match"], etag) {
			return privateNotModified(row.ID, r.Headers["user-agent"], etag)
		}
		if hit {
			body = cached
		} else {
			if body, err = assemblePrivate(show, origin, feedURL, tiers); err != nil {
				logWarn("podcast: private feed " + hostCode(err))
				return privateUnavailable()
			}
			keepPrivate(base, body)
		}
		// The cache holds the marked body; links are minted per answer, after
		// the gate above, and are never kept.
		if hasPrivateAudio(body) {
			var signed bool
			if body, signed = signPrivateAudio(body, origin); signed {
				etag = bucket
			} else {
				etag = partialETag(base)
			}
		}
	} else {
		body, etag = lapsedFeed(show, origin, feedURL)
		if etagMatch(r.Headers["if-none-match"], etag) {
			return privateNotModified(row.ID, r.Headers["user-agent"], etag)
		}
	}
	countFetch(row.ID, r.Headers["user-agent"])
	headers := privateHeaders()
	headers["ETag"] = etag
	headers["Content-Type"] = "application/rss+xml; charset=utf-8"
	return sdk.HTTPResponse{Status: http.StatusOK, Headers: headers, Body: body}
}

// privateNotModified is the 304 of the private feed; it counts as a fetch.
func privateNotModified(tokenID int64, userAgent, etag string) sdk.HTTPResponse {
	countFetch(tokenID, userAgent)
	headers := privateHeaders()
	headers["ETag"] = etag
	return sdk.HTTPResponse{Status: http.StatusNotModified, Headers: headers}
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
