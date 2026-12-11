package main

import (
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

// refundAdminSQL moves the paid Stripe rows (deposit or no-show fee) of a
// booking to refund_due (a refund_failed row gets a fresh start) and writes the audit row, in one statement. The audit
// row is written only when something moved. $1 the booking id, $2 the actor's
// role.
const refundAdminSQL = `WITH b AS (SELECT id FROM sbk_bookings WHERE id = $1::bigint),
 r AS (UPDATE sbk_payments SET status = 'refund_due', refund_attempts = 0, refund_next_at = NULL, refund_error = NULL, updated_at = now()
   WHERE booking_id IN (SELECT id FROM b) AND kind IN ('deposit', 'fee') AND status IN ('paid', 'refund_failed') AND stripe_intent_id IS NOT NULL RETURNING id),
 a AS (INSERT INTO sbk_audit (actor_role, action, booking_id) SELECT $2::text, 'refund', $1::bigint WHERE EXISTS (SELECT 1 FROM r) RETURNING 1)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM b), 'refund_due', (SELECT count(*) FROM r),
  'waiting', (SELECT count(*) FROM sbk_payments WHERE booking_id IN (SELECT id FROM b) AND status = 'refund_due' AND stripe_intent_id IS NOT NULL
    AND id NOT IN (SELECT id FROM r)))`

// serveRefund is POST /admin/bookings/{id}/refund: the owner gives back, in
// full, what the booking's paid Stripe rows still hold. The body is {}.
func serveRefund(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var body struct{}
	if msg := decodeBody(r, &body); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	var out struct {
		Found     bool  `json:"found"`
		RefundDue int64 `json:"refund_due"`
		Waiting   int64 `json:"waiting"`
	}
	if err := dbJSON(refundAdminSQL, &out, id, r.User.Role); err != nil {
		return unavailable()
	}
	switch {
	case !out.Found:
		return failReply(http.StatusNotFound, "not found")
	case out.RefundDue+out.Waiting == 0:
		return failReply(http.StatusConflict, "nothing to refund")
	}
	// The rows are committed as refund_due: a failed or slow Stripe call leaves
	// them for the hourly job, and the answer says how many went through.
	logRefund(runRefunds(newDeadline(6*time.Second), id))
	var left struct {
		N int64 `json:"n"`
	}
	if err := dbJSON(`SELECT jsonb_build_object('n', count(*)) FROM sbk_payments WHERE booking_id = $1::bigint AND status = 'refund_due'`, &left, id); err != nil {
		return unavailable()
	}
	due := out.RefundDue + out.Waiting
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "refund_due": due, "refunded": max(due-left.N, 0)})
}
