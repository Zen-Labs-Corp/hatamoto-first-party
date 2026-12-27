package main

import (
	"net/http"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// allowanceConfirmSQL books a hold the plan covers in full, without Stripe, in
// one statement: every held booking of purchase $1 (a room hold's one booking
// or a day hold's days) must be live and have card_amount 0, and the customer
// $2 must have accepted terms version $3. The bookings become booked (hold_id
// is kept, purchase_id cleared), the purchase expires, so no paid 0.00 receipt
// exists, and ONE booked mail is queued, for the first booking (the same rule
// as grantSQL). The purchase is locked first: a Stripe grant of the same hold
// updates that row, so one of the two waits for the other and then finds the
// purchase no longer pending.
//
// Reasons: ok, closed, terms.
const allowanceConfirmSQL = `WITH pl AS MATERIALIZED (SELECT id FROM cb_purchases WHERE id = $1::bigint AND customer_id = $2::bigint AND status = 'pending' FOR UPDATE),
 bk AS (SELECT b.id FROM cb_bookings b WHERE b.purchase_id = $1::bigint AND b.customer_id = $2::bigint AND b.status = 'held'
         AND b.hold_expires_at > now() AND b.card_amount = 0 AND EXISTS (SELECT 1 FROM pl)),
 why AS (SELECT CASE
    WHEN NOT EXISTS (SELECT 1 FROM pl) OR NOT EXISTS (SELECT 1 FROM bk)
      OR (SELECT count(*) FROM bk) <> (SELECT count(*) FROM cb_bookings WHERE purchase_id = $1::bigint) THEN 'closed'
    WHEN NOT EXISTS (SELECT 1 FROM cb_terms_acceptances t WHERE t.customer_id = $2::bigint AND t.version = $3::int) THEN 'terms'
    ELSE 'ok' END AS reason),
 up AS (UPDATE cb_bookings b SET status = 'booked', purchase_id = NULL, hold_expires_at = NULL, updated_at = now()
         FROM bk WHERE b.id = bk.id AND b.status = 'held' AND (SELECT reason FROM why) = 'ok' RETURNING b.id),
 pe AS (UPDATE cb_purchases SET status = 'expired', checkout_url = NULL WHERE id = $1::bigint AND status = 'pending' AND EXISTS (SELECT 1 FROM up) RETURNING id),
 q AS (INSERT INTO cb_mail_queue (kind, ref_id) SELECT 'booked', min(up.id) FROM up HAVING count(*) > 0
         ON CONFLICT ON CONSTRAINT cb_mail_queue_kind_ref_key DO NOTHING RETURNING id)
SELECT jsonb_build_object('reason', CASE WHEN EXISTS (SELECT 1 FROM up) THEN 'ok' WHEN (SELECT reason FROM why) = 'ok' THEN 'closed' ELSE (SELECT reason FROM why) END)`

// confirmCovered books a hold whose card part is 0 and answers the page: no
// Stripe call is made for it (Checkout refuses an amount of 0). back is the
// hold's page; log names the checkout for the log line.
func confirmCovered(pid, customer int64, s settings, back func(step, e string) sdk.HTTPResponse, log string) sdk.HTTPResponse {
	var res struct {
		Reason string `json:"reason"`
	}
	if err := dbJSON(allowanceConfirmSQL, &res, pid, customer, s.TermsVersion); err != nil {
		logStep(log+" confirm", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	switch res.Reason {
	case "ok":
		return back("booked", "")
	case "terms":
		return back("details", "terms")
	}
	return back("details", "again")
}

// roomLineName is the Checkout line of a room hold. A booking priced by the
// plan says so and how many hours the line is: "1 h at member rate, Room, Mon
// 2 Jan 10:00 to 11:00" (the amount is the card part).
func roomLineName(h *roomHeld, local time.Time, loc *time.Location) string {
	when := h.Room + ", " + local.Format("Mon 2 Jan 15:04") + " to " + h.EndsAt.In(loc).Format("15:04")
	if !h.MemberRate {
		return when
	}
	return strconv.FormatFloat(float64(h.Minutes)/60, 'f', -1, 64) + " h at member rate, " + when
}
