package main

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// gif1x1 is a transparent 1x1 GIF, base64.
const gif1x1 = "R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7"

var linkIndexRe = regexp.MustCompile(`^\d{1,3}$`)

const (
	sqlMarkOpened  = `UPDATE sends SET opened_at = coalesce(opened_at, $2::timestamptz) WHERE code = $1 AND state = 'sent'`
	sqlMarkClicked = `UPDATE sends SET clicked_at = coalesce(clicked_at, $2::timestamptz), opened_at = coalesce(opened_at, $2::timestamptz) ` +
		`WHERE code = $1 AND state = 'sent'`
	sqlClickTarget = `SELECT coalesce(jsonb_agg(l.path), '[]'::jsonb) FROM issue_links l JOIN sends s ON s.issue_id = l.issue_id ` +
		`WHERE s.code = $1 AND l.idx = $2::int`
)

// serveOpen answers GET /o/{token}: the same GIF for every request, whatever
// the token. A valid token marks the send opened, once. The token is the one in
// the email, signed for opens; a junk token costs no statement.
func serveOpen(tok string) sdk.HTTPResponse {
	res := sdk.HTTPResponse{Status: http.StatusOK, BodyB64: gif1x1, Headers: map[string]string{
		"Content-Type": "image/gif", "Cache-Control": "no-store",
	}}
	tok = strings.TrimSuffix(tok, ".gif")
	if !nlTokRe.MatchString(tok) {
		return res
	}
	key, err := nlKey()
	if err != nil {
		logWarn("open: key " + hostCode(err))
		return res
	}
	if code, ok := verifyTok(key, kindOpen, tok); ok {
		if err := dbExec(sqlMarkOpened, code, timeArg(now())); err != nil {
			logWarn("open: " + hostCode(err))
		}
	}
	return res
}

// serveClick answers GET /c/{token}?l=n: a 302 to the same-site path stored for
// link n of the send's issue. The target is looked up by id, never taken from
// the query, so the route cannot redirect anywhere else (ISC-A-2). Marking the
// click is best effort: the reader still gets to the page.
func serveClick(tok string, q url.Values) sdk.HTTPResponse {
	notFound := plainNoStore(http.StatusNotFound, "not found")
	l := q.Get("l")
	if !linkIndexRe.MatchString(l) || !nlTokRe.MatchString(tok) {
		return notFound
	}
	n, _ := strconv.Atoi(l)
	key, err := nlKey()
	if err != nil {
		logWarn("click: key " + hostCode(err))
		return plainNoStore(http.StatusServiceUnavailable, "try again later")
	}
	code, ok := verifyTok(key, kindClick(n), tok)
	if !ok {
		return notFound
	}
	var paths []string
	if err := dbJSON(sqlClickTarget, &paths, code, n); err != nil {
		logWarn("click: target " + hostCode(err))
		return plainNoStore(http.StatusServiceUnavailable, "try again later")
	}
	if len(paths) != 1 || !safePath(paths[0]) {
		return notFound
	}
	if err := dbExec(sqlMarkClicked, code, timeArg(now())); err != nil {
		logWarn("click: " + hostCode(err))
	}
	return sdk.HTTPResponse{Status: http.StatusFound, Headers: map[string]string{
		"Location": paths[0], "Cache-Control": "no-store",
	}}
}
