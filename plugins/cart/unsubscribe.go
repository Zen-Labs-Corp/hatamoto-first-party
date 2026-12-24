package main

import (
	"hatamoto.dev/sdk"
)

// Unsubscribe (CONTRACT.md sections 25 and 26). The mail provider's one-click
// request and the button of the /unsubscribe page both POST here. A GET never
// unsubscribes: mail link scanners open every link.

// sqlUnsubscribe stamps the row that holds the token, whether it is a reminder,
// a review request or a stock alert; the stamp is kept when it is already set. For a stock alert
// it stamps every alert of the same address, so none is mailed afterwards.
// $1 token hash, $2 now.
const sqlUnsubscribe = `WITH r AS (UPDATE reminders SET unsubscribed_at = COALESCE(unsubscribed_at, $2::timestamptz) WHERE token_hash = $1 RETURNING 1),
rr AS (UPDATE review_requests SET unsubscribed_at = COALESCE(unsubscribed_at, $2::timestamptz) WHERE token_hash = $1 RETURNING 1)
UPDATE stock_alerts SET unsubscribed_at = COALESCE(unsubscribed_at, $2::timestamptz)
  WHERE email_hash IN (SELECT email_hash FROM stock_alerts WHERE token_hash = $1)`

const unsubscribedText = "You are unsubscribed from these emails."

// unsubscribeRoute answers POST /remind/unsubscribe. The token is in the query,
// else in the body (a one-click request carries it in the query and the body
// "List-Unsubscribe=One-Click"). Every token, known or not, gets the same 200
// with no cookie, so the answer says nothing about which tokens exist.
func unsubscribeRoute(r sdk.HTTPRequest) sdk.HTTPResponse {
	if headerValue(r.Headers, hdrFetchSite) == "cross-site" {
		return plain(403, "Forbidden")
	}
	token := ""
	if q := r.Query[qT]; len(q) > 0 {
		token = q[0]
	} else if form, ok := parseForm(r); ok {
		token = form.Get(qT)
	}
	if validToken(token) {
		if err := dbExec(sqlUnsubscribe, tokenHash(token), stamp(now())); err != nil {
			logLine("cart unsubscribe failed: " + hostCode(err))
			return plain(503, "Try again later.")
		}
	}
	return plain(200, unsubscribedText)
}

// unsubscribePage is the page of the mail's body link: one button that posts
// the token to the route. It never writes, and it looks the same for every
// well-formed token.
func unsubscribePage(p sdk.PageContext) sdk.PageContext {
	return noticePage(p, "Stop these emails?", routeUnsubscribe, "Unsubscribe")
}

// noticePage puts the cart_notice section with a one-button form that posts the
// token of the page's query to a route of this plugin; without a well-formed
// token it shows a plain notice and no form.
func noticePage(p sdk.PageContext, text, route, button string) sdk.PageContext {
	token := p.Query[qT]
	if !validToken(token) {
		return placeBlock(p, secNotice, map[string]any{"text": "This link is not valid.", "link": pathShop, "link_text": "Browse the shop."})
	}
	return placeBlock(p, secNotice, map[string]any{"text": text,
		"form": map[string]any{"action": actionPrefix + route, "t": token, "button": button}})
}
