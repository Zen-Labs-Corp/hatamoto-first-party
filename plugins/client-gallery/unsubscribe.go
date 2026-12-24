package main

import (
	"net/http"
	"net/url"

	"hatamoto.dev/sdk"
)

const (
	// unsubAction is the public path of the unsubscribe routes; the token follows.
	unsubAction = "/p/client-gallery/unsubscribe/"

	viewUnsubPrefix  = "unsubscribe-"
	viewUnsubscribed = "unsubscribed"

	textUnsubAsk  = "Stop the closing reminders of this gallery for your address? Other visitors still get theirs."
	textUnsubDone = "Done. You will get no more reminders for this gallery."
	textUnsubGone = "This link is no longer valid. Use the link in the latest reminder."
)

// sqlUnsubCode reads the gallery code behind an unsubscribe token hash ($1) and changes nothing; null for an unknown token.
const sqlUnsubCode = `SELECT to_jsonb((SELECT g.code FROM cg_visitors v JOIN cg_galleries g ON g.id = v.gallery_id WHERE v.unsub_token_hash = $1::text))`

// sqlUnsub stops the reminders of the visitor behind a token hash ($1), once, and answers the gallery code; null for an unknown token.
const sqlUnsub = `WITH u AS (UPDATE cg_visitors SET unsubscribed_at = COALESCE(unsubscribed_at, now())
  WHERE unsub_token_hash = $1::text RETURNING gallery_id)
SELECT to_jsonb((SELECT g.code FROM cg_galleries g JOIN u ON u.gallery_id = g.id))`

// serveUnsubConfirm answers GET /unsubscribe/{token}: it changes nothing (mail scanners fetch links)
// and sends a valid token to the gallery page, which asks for the confirmation.
func serveUnsubConfirm(r sdk.HTTPRequest) sdk.HTTPResponse {
	token := r.PathValues["token"]
	if !tokenShape.MatchString(token) {
		return plain(http.StatusNotFound, "not found")
	}
	var code *string
	if err := dbJSON(sqlUnsubCode, &code, tokenHash(token)); err != nil {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	if code == nil {
		return plain(http.StatusNotFound, textUnsubGone)
	}
	return see303("/g/"+*code, url.Values{"view": {viewUnsubPrefix + token}})
}

// serveUnsub answers POST /unsubscribe/{token}: it stops the reminders of that visitor only. A mail
// client's one-click post gets a short 200; the confirm form gets a redirect to the done view.
func serveUnsub(r sdk.HTTPRequest) sdk.HTTPResponse {
	token := r.PathValues["token"]
	if !tokenShape.MatchString(token) {
		return plain(http.StatusNotFound, "not found")
	}
	if len(r.Body) > maxFormBody || len(r.BodyB64) > maxFormBody {
		return plain(http.StatusRequestEntityTooLarge, "bad request")
	}
	var code *string
	if err := dbJSON(sqlUnsub, &code, tokenHash(token)); err != nil {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	switch {
	case code == nil:
		return plain(http.StatusNotFound, textUnsubGone)
	case !isConfirmForm(r):
		return plain(http.StatusOK, "Reminders stopped.")
	}
	return see303("/g/"+*code, url.Values{"view": {viewUnsubscribed}})
}

// isConfirmForm is true for the confirm form's own post: a urlencoded body without the one-click key.
// An RFC 8058 sender may post multipart/form-data, urlencoded or nothing, so the token alone authorises the stop.
func isConfirmForm(r sdk.HTTPRequest) bool {
	form, status := parseForm(r)
	return status == 0 && form.Get("List-Unsubscribe") != "One-Click"
}
