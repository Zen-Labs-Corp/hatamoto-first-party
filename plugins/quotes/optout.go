package main

import (
	"html"
	"net/http"

	"hatamoto.dev/sdk"
)

// optOutSQL marks the customer of the review mail whose token hash is $1 as
// opted out; a second use keeps the first time.
const optOutSQL = `UPDATE customers SET opted_out_at = COALESCE(opted_out_at, $2::timestamptz)
WHERE id = (SELECT r.customer_id FROM review_requests rr JOIN requests r ON r.id = rr.request_id WHERE rr.optout_hash = $1::text)`

// optOutHeaderMark is the h= value that marks the List-Unsubscribe URL.
const optOutHeaderMark = "1"

const (
	optOutDone    = "You will not get emails like this from us again."
	optOutBad     = "This link is not valid."
	optOutLater   = "Please try again later."
	optOutUseMail = "Use the link in the email to stop these emails."
)

// serveOptOut is GET and POST /optout?t=. GET is the link in the mail (one
// click); POST is the one-click unsubscribe of mail clients (RFC 8058), whose
// body is ignored. The List-Unsubscribe URL carries h=1 and acts on POST only:
// link scanners fetch header URLs with GET and must not opt anyone out. The
// token is the only access control and is never logged.
func serveOptOut(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.Method != http.MethodPost && queryValue(r, "h") == optOutHeaderMark {
		return optOutPage(http.StatusOK, optOutUseMail)
	}
	t := queryValue(r, "t")
	if !validTokenShape(t) {
		return optOutPage(http.StatusNotFound, optOutBad)
	}
	n, err := dbExecN(optOutSQL, hashToken(t), now())
	switch {
	case err != nil:
		logf("warn", "quotes: opt-out not saved")
		return optOutPage(http.StatusServiceUnavailable, optOutLater)
	case n == 0:
		return optOutPage(http.StatusNotFound, optOutBad)
	}
	return optOutPage(http.StatusOK, optOutDone)
}

// optOutPage is the small page every opt-out answer shows.
func optOutPage(status int, msg string) sdk.HTTPResponse {
	return sdk.HTTPResponse{
		Status:  status,
		Headers: map[string]string{"Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store"},
		Body:    `<!doctype html><meta charset="utf-8"><title>Emails</title><p>` + html.EscapeString(msg) + `</p>`,
	}
}
