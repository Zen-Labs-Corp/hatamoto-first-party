package main

import (
	"net/http"
	"net/url"

	"hatamoto.dev/sdk"
)

func init() { publicRoute("POST /holds/release", serveHoldRelease) }

// holdReleaseSQL lets go of a hold: the pending purchase $1 of customer $2
// expires, its link is forgotten and its held bookings are cancelled, keeping
// the hold time like the tick does: the Checkout may still be paid (the expire
// call is best effort), and the late payment then books the place again if it
// is free, else refunds it. A purchase that is paid, or
// already released, is not touched, so a replay is a no-op. owned says the
// purchase is the customer's at all; stripe_checkout is the session to end;
// ids are the cancelled bookings that spent plan units.
const holdReleaseSQL = `WITH own AS (SELECT id, stripe_checkout_id FROM cb_purchases WHERE id = $1::bigint AND customer_id = $2::bigint),
 p AS (UPDATE cb_purchases SET status = 'expired', checkout_url = NULL WHERE id = (SELECT id FROM own) AND status = 'pending' RETURNING id),
 b AS (UPDATE cb_bookings SET status = 'cancelled', cancelled_at = now(), updated_at = now()
        WHERE purchase_id = (SELECT id FROM p) AND status = 'held' RETURNING id, allowance_used)
SELECT jsonb_build_object('owned', EXISTS (SELECT 1 FROM own), 'released', EXISTS (SELECT 1 FROM p), 'bookings', (SELECT count(*) FROM b),
  'ids', COALESCE((SELECT jsonb_agg(id) FROM b WHERE allowance_used > 0), '[]'::jsonb),
  'stripe_checkout', CASE WHEN EXISTS (SELECT 1 FROM p) THEN (SELECT stripe_checkout_id FROM own) END)`

// serveHoldRelease is POST /holds/release: "Let go of this room" (or of the
// desk days) on the details step. The customer must be signed in, send the csrf
// value and own the hold named by the signed token (a room hold, else a desk-day
// hold). 303 to the rooms (a room hold) or the day strip (a day hold). The token
// is never echoed or logged.
func serveHoldRelease(r sdk.HTTPRequest) sdk.HTTPResponse {
	return privateNoStore(holdRelease(r))
}

func holdRelease(r sdk.HTTPRequest) sdk.HTTPResponse {
	v, status := parseForm(r, siteOrigin())
	if status != 0 {
		return plain(status, http.StatusText(status))
	}
	s, refuse := publicSettings("release")
	if refuse != nil {
		return *refuse
	}
	key, err := signingKey()
	if err != nil {
		logStep("release key", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	tok := v.Get("hold")
	back := pathRooms
	pid, ok := verifyID(key, "rhold", tok)
	if !ok {
		back = pathDayPass
		if pid, ok = verifyID(key, "hold", tok); !ok {
			return see303(pathRooms, nil)
		}
	}
	sess, cookies, err := currentCustomer(r.Cookies[sessionCookieName], lazyVisitor(), s)
	if err != nil {
		logStep("release session", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if sess == nil {
		return signinRedirect(s, "/account")
	}
	if !ctEq(v.Get("csrf"), sess.CSRF) {
		return plain(http.StatusForbidden, "Forbidden")
	}
	var out struct {
		Owned    bool    `json:"owned"`
		Released bool    `json:"released"`
		Checkout *string `json:"stripe_checkout"`
		IDs      []int64 `json:"ids"`
	}
	if err := dbJSON(holdReleaseSQL, &out, pid, sess.CustomerID); err != nil {
		logStep("release", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if !out.Owned {
		return plain(http.StatusForbidden, "Forbidden")
	}
	returnAllowances(out.IDs)
	if out.Released && out.Checkout != nil {
		expireHoldCheckout(*out.Checkout) // best effort: an open session would only lapse by itself
	}
	return see303(back, url.Values{}, cookies...)
}
