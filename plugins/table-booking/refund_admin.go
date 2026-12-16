package main

import (
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

func init() { adminRoute("POST /admin/bookings/{id}/refund", serveRefund) }

// refundAdminSQL moves the paid Stripe rows (deposit, prepaid or no-show fee)
// of a booking to refund_due (a refund_failed row gets a fresh start) and
// queues the guest's refund mail, in one statement. The mail is queued only
// when something moved. $1 the booking id.
const refundAdminSQL = `WITH b AS (SELECT id FROM tb_bookings WHERE id = $1::bigint),
 r AS (UPDATE tb_payments SET status = 'refund_due', refund_attempts = 0, refund_next_at = NULL, refund_error = NULL, updated_at = now()
   WHERE booking_id IN (SELECT id FROM b) AND kind IN ('deposit', 'prepaid', 'fee') AND status IN ('paid', 'refund_failed') AND stripe_intent_id IS NOT NULL RETURNING id),
 m AS (INSERT INTO tb_mail_queue (kind, booking_id) SELECT '` + mailRefund + `', $1::bigint WHERE EXISTS (SELECT 1 FROM r) RETURNING 1)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM b), 'refund_due', (SELECT count(*) FROM r),
  'waiting', (SELECT count(*) FROM tb_payments WHERE booking_id IN (SELECT id FROM b) AND status = 'refund_due' AND stripe_intent_id IS NOT NULL
    AND id NOT IN (SELECT id FROM r)), 'mail', (SELECT count(*) FROM m))`

// refundLeftSQL counts the rows of a booking still waiting for their refund. $1 the booking id.
const refundLeftSQL = `SELECT to_jsonb(count(*)) FROM tb_payments WHERE booking_id = $1::bigint AND status = 'refund_due'`

// serveRefund is POST /admin/bookings/{id}/refund: the owner gives back, in
// full, what the booking's paid Stripe rows still hold. The body is {}. The
// manifest lists no role for the route (owner only), but the engine's
// serveAdmin lets an editor reach every registered handler, so the role is
// checked here too. Answer: refunded (Stripe has paid it back), queued (it
// waits for the next try) or nothing.
func serveRefund(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var body struct{}
	if !decodeBody(r, &body) {
		return badRequest()
	}
	var out struct {
		Found     bool  `json:"found"`
		RefundDue int64 `json:"refund_due"`
		Waiting   int64 `json:"waiting"`
	}
	if err := dbJSON(refundAdminSQL, &out, id); err != nil {
		logStep("refund_admin", err)
		return unavailable()
	}
	switch {
	case !out.Found:
		return failReply(http.StatusNotFound, "not found")
	case out.RefundDue+out.Waiting == 0:
		return jsonReply(http.StatusOK, map[string]string{"status": "nothing"})
	}
	// The rows are committed as refund_due: a failed or slow Stripe call leaves
	// them for the cron, and the answer says whether any is left.
	logRefund(runRefunds(newDeadline(6*time.Second), id))
	var left int64
	if err := dbJSON(refundLeftSQL, &left, id); err != nil {
		return unavailable()
	}
	if left > 0 {
		return jsonReply(http.StatusOK, map[string]string{"status": "queued"})
	}
	return jsonReply(http.StatusOK, map[string]string{"status": "refunded"})
}
