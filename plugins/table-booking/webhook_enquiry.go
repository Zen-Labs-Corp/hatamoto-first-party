package main

import (
	"strconv"
	"strings"
)

// Enquiry deposits ride the payments webhook: the session names an enquiry
// (client_reference_id "enquiry-<id>", metadata tb_enquiry) and is trusted only
// through our own tb_payments row of kind enquiry.

// enquirySessionEvent reports a session event of an enquiry deposit.
func enquirySessionEvent(ev stripeEvent) bool {
	return ev.Data.Object.Metadata.Kind == "enquiry" && (ev.Type == "checkout.session.completed" || ev.Type == "checkout.session.expired")
}

// sessionEnquiry is the enquiry a session names: the client reference and the
// metadata must agree. 0 when they do not.
func sessionEnquiry(ev stripeEvent) int64 {
	obj := ev.Data.Object
	id, err := strconv.ParseInt(obj.Metadata.Enquiry, 10, 64)
	if err != nil || id < 1 || strconv.FormatInt(id, 10) != obj.Metadata.Enquiry || obj.ClientReference != "enquiry-"+obj.Metadata.Enquiry {
		return 0
	}
	return id
}

// enquiryRowBySessionSQL ($1 session, $2 enquiry id) is our row for the
// session; null when there is none. (payRowSelect joins bookings and cannot
// serve an enquiry.)
const enquiryRowBySessionSQL = `SELECT (SELECT jsonb_build_object('id', id, 'enquiry_id', enquiry_id, 'status', status, 'amount', amount_cents, 'currency', currency)
  FROM tb_payments WHERE stripe_session_id = $1::text AND kind = 'enquiry' AND enquiry_id = $2::bigint LIMIT 1)`

// enquiryPaidSQL ($1 row, $2 intent, $3 amount taken, $4 currency) settles a
// paid deposit in one statement: the pending row is paid, the enquiry is
// booked (paid wins over lost, plan D10) and its hold is placed. Replayed, it
// changes nothing.
const enquiryPaidSQL = `WITH p AS (UPDATE tb_payments SET status = 'paid', stripe_intent_id = COALESCE(NULLIF($2::text, ''), stripe_intent_id), updated_at = now()
   WHERE id = $1::bigint AND kind = 'enquiry' AND status = 'pending' AND amount_cents = $3::bigint AND upper(currency) = upper($4::text) RETURNING enquiry_id),
 e AS (UPDATE tb_enquiries SET status = 'booked', updated_at = now() FROM p
   WHERE tb_enquiries.id = p.enquiry_id AND tb_enquiries.status IN ('deposit_requested', 'lost', 'replied', 'new')
   RETURNING tb_enquiries.id, tb_enquiries.day, tb_enquiries.hold_area_id, tb_enquiries.hold_all),
 h AS (INSERT INTO tb_area_holds (enquiry_id, day, area_id, all_areas)
   SELECT id, day, CASE WHEN hold_all THEN NULL ELSE hold_area_id END, hold_all FROM e WHERE hold_all OR hold_area_id IS NOT NULL
   ON CONFLICT ON CONSTRAINT tb_area_holds_enquiry_key DO NOTHING RETURNING 1)
SELECT jsonb_build_object('paid', (SELECT count(*) FROM p), 'booked', (SELECT count(*) FROM e), 'held', (SELECT count(*) FROM h))`

// enquiryRefundDueSQL ($1 row, $2 amount Stripe took, $3 its currency, $4 the
// payment intent) turns money that cannot be used (another amount, or a link
// that a newer one replaced) into a refund to give back.
const enquiryRefundDueSQL = `UPDATE tb_payments SET status = 'refund_due',
   amount_cents = CASE WHEN $2::bigint > 0 THEN $2::bigint ELSE amount_cents END,
   currency = CASE WHEN $3::text <> '' THEN $3::text ELSE currency END,
   stripe_intent_id = COALESCE(NULLIF($4::text, ''), stripe_intent_id), updated_at = now()
 WHERE id = $1::bigint AND status IN ('pending', 'expired', 'paid') AND kind = 'enquiry'`

type enquiryRow struct {
	ID        int64  `json:"id"`
	EnquiryID int64  `json:"enquiry_id"`
	Status    string `json:"status"`
	Amount    int64  `json:"amount"`
	Currency  string `json:"currency"`
}

// enquiryEvent handles a session event of an enquiry deposit and returns the
// outcome. No booking id is recorded with the event.
func enquiryEvent(ev stripeEvent) (string, error) {
	obj := ev.Data.Object
	id := sessionEnquiry(ev)
	if id == 0 {
		return "ignored", nil
	}
	var row *enquiryRow
	if err := dbJSON(enquiryRowBySessionSQL, &row, obj.ID, id); err != nil {
		return "", err
	}
	if row == nil {
		return "ignored", nil
	}
	if ev.Type == "checkout.session.expired" {
		closed, err := markSessionExpired(row.ID)
		if err != nil || !closed {
			return "ignored", err
		}
		return "expired", nil
	}
	if obj.Mode != "payment" || obj.PaymentStatus != "paid" {
		return "ignored", nil
	}
	intent := string(obj.PaymentIntent)
	if !stripeIntentRe.MatchString(intent) {
		intent = ""
	}
	switch {
	case row.Status == "paid":
		return "duplicate", nil
	case row.Status == "pending" && obj.AmountTotal == row.Amount && strings.EqualFold(obj.Currency, row.Currency):
		var res struct {
			Paid int64 `json:"paid"`
		}
		if err := dbJSON(enquiryPaidSQL, &res, row.ID, intent, obj.AmountTotal, obj.Currency); err != nil {
			return "", err
		}
		if res.Paid == 0 {
			return "duplicate", nil
		}
		return "enquiry_booked", nil
	case (row.Status == "pending" || row.Status == "expired") && len(obj.Currency) == 3 && obj.AmountTotal > 0:
		// Money taken that no live link asked for: back it goes, in full.
		if err := dbExec(enquiryRefundDueSQL, row.ID, obj.AmountTotal, strings.ToUpper(obj.Currency), intent); err != nil {
			return "", err
		}
		return "refund", refundNow(0)
	}
	return "ignored", nil
}
