package main

import (
	"strconv"
	"strings"
	"time"
)

// voucherSessionEvent reports whether a Checkout event is about a voucher
// purchase (the metadata kind is ours; the row decides whether to trust it).
func voucherSessionEvent(ev stripeEvent) bool {
	return ev.Data.Object.Metadata.Kind == kindVoucher &&
		(ev.Type == "checkout.session.completed" || ev.Type == "checkout.session.expired")
}

// voucherPurchase is a purchase row of ours with its voucher, found by the
// session and the voucher id the event names. The event is trusted only
// through this row.
type voucherPurchase struct {
	ID            int64  `json:"id"`
	Status        string `json:"status"`
	Amount        int64  `json:"amount"`
	Currency      string `json:"currency"`
	VoucherStatus string `json:"voucher_status"`
	SendOn        string `json:"send_on"`
}

// voucherRowBySession finds the purchase row of a session of voucher id. nil
// when there is none: a voucher row is never found by pay's booking-shaped
// lookups, nor a booking row by this one.
func voucherRowBySession(session string, voucherID int64) (*voucherPurchase, error) {
	var row *voucherPurchase
	err := dbJSON(`SELECT (SELECT jsonb_build_object('id', p.id, 'status', p.status, 'amount', p.amount_cents, 'currency', p.currency,
   'voucher_status', v.status, 'send_on', v.send_on)
 FROM sbk_payments p JOIN sbk_vouchers v ON v.id = p.voucher_id
 WHERE p.stripe_session_id = $1::text AND p.kind = 'voucher' AND p.voucher_id = $2::bigint LIMIT 1)`, &row, session, voucherID)
	return row, err
}

// activateVoucherSQL is the paid event of a voucher purchase, in ONE
// statement: the purchase row is paid, the voucher is active with its whole
// amount as balance, the sale is in the ledger and the mails are queued (the
// receipt now, the gift at $3). Guarded on a pending row and a pending
// voucher, so a replay finds nothing. $1 the row, $2 the payment intent, $3
// the time the gift mail may go.
const activateVoucherSQL = `WITH p AS (UPDATE sbk_payments SET status = 'paid', stripe_intent_id = COALESCE(NULLIF($2::text, ''), stripe_intent_id),
     updated_at = now()
   WHERE id = $1::bigint AND kind = 'voucher' AND status = 'pending'
     AND EXISTS (SELECT 1 FROM sbk_vouchers x WHERE x.id = sbk_payments.voucher_id AND x.status = 'pending')
   RETURNING voucher_id),
 v AS (UPDATE sbk_vouchers SET status = 'active', balance_cents = amount_cents, activated_at = now(), updated_at = now()
   FROM p WHERE sbk_vouchers.id = p.voucher_id AND sbk_vouchers.status = 'pending'
   RETURNING sbk_vouchers.id, sbk_vouchers.amount_cents, sbk_vouchers.buyer_email, sbk_vouchers.to_email),
 l AS (INSERT INTO sbk_voucher_ledger (voucher_id, delta_cents, reason, by_role) SELECT id, amount_cents, 'sale', 'system' FROM v RETURNING 1),
 m AS (INSERT INTO sbk_mail_queue (kind, ref, to_email, send_after)
   SELECT '` + mailVoucherReceipt + `', id::text, buyer_email, now() FROM v WHERE buyer_email <> ''
   UNION ALL SELECT '` + mailVoucherGift + `', id::text, to_email, $3::timestamptz FROM v WHERE to_email <> ''
   ON CONFLICT ON CONSTRAINT sbk_mail_queue_kind_ref_key DO NOTHING RETURNING 1)
SELECT jsonb_build_object('active', (SELECT count(*) FROM v), 'ledger', (SELECT count(*) FROM l), 'mails', (SELECT count(*) FROM m))`

// voucherRefundDueSQL turns a purchase row into money to give back and voids
// the voucher that was never activated, in one statement. Pay's refundDueSQL
// reads a booking and queues an owner notice for one; a voucher has neither.
// $1 the row, $2 the amount Stripe took when it differs (0 = as stored), $3
// its currency ("" = as stored), $4 the payment intent.
const voucherRefundDueSQL = `WITH p AS (UPDATE sbk_payments SET status = 'refund_due',
     amount_cents = CASE WHEN $2::bigint > 0 THEN $2::bigint ELSE amount_cents END,
     currency = CASE WHEN $3::text <> '' THEN $3::text ELSE currency END,
     stripe_intent_id = COALESCE(NULLIF($4::text, ''), stripe_intent_id), updated_at = now()
   WHERE id = $1::bigint AND kind = 'voucher' AND status = 'pending' RETURNING voucher_id),
 v AS (UPDATE sbk_vouchers SET status = 'void', updated_at = now() FROM p WHERE sbk_vouchers.id = p.voucher_id AND sbk_vouchers.status = 'pending' RETURNING 1)
SELECT jsonb_build_object('due', (SELECT count(*) FROM p), 'void', (SELECT count(*) FROM v))`

// voidExpiredVoucherSQL closes the row of an expired session and voids its
// voucher, in one statement. Only a pending row and a pending voucher. $1 the row.
const voidExpiredVoucherSQL = `WITH p AS (UPDATE sbk_payments SET status = 'expired', updated_at = now()
   WHERE id = $1::bigint AND kind = 'voucher' AND status = 'pending' RETURNING voucher_id),
 v AS (UPDATE sbk_vouchers SET status = 'void', updated_at = now() FROM p WHERE sbk_vouchers.id = p.voucher_id AND sbk_vouchers.status = 'pending' RETURNING 1)
SELECT jsonb_build_object('closed', (SELECT count(*) FROM p), 'void', (SELECT count(*) FROM v))`

// voidRefundedVoucherSQL voids the voucher of a purchase the owner refunded in
// Stripe, when none of it is spent. A part-spent voucher is left to the
// owner. $1 the payment intent of the purchase.
const voidRefundedVoucherSQL = `UPDATE sbk_vouchers SET status = 'void', updated_at = now()
 WHERE id = (SELECT voucher_id FROM sbk_payments WHERE stripe_intent_id = $1::text AND kind = 'voucher' AND status = 'refunded' LIMIT 1)
   AND status = 'active' AND balance_cents = amount_cents`

// voidRefundedVoucher reports how many vouchers it voided (0 or 1).
func voidRefundedVoucher(intent string) (int64, error) {
	return dbExecN(voidRefundedVoucherSQL, intent)
}

// voucherEvent handles the Checkout events of a voucher purchase. The word it
// returns is the outcome recorded with the event.
func voucherEvent(ev stripeEvent, set settings) (string, error) {
	obj := ev.Data.Object
	id, err := strconv.ParseInt(obj.ClientReference, 10, 64)
	if err != nil || id <= 0 {
		return "ignored", nil
	}
	row, err := voucherRowBySession(obj.ID, id)
	if err != nil || row == nil || row.Status != "pending" {
		return "ignored", err
	}
	if ev.Type == "checkout.session.expired" {
		var out struct {
			Void int64 `json:"void"`
		}
		if err := dbJSON(voidExpiredVoucherSQL, &out, row.ID); err != nil || out.Void == 0 {
			return "ignored", err
		}
		return "voucher_void", nil
	}
	if obj.Mode != "payment" || obj.PaymentStatus != "paid" {
		return "ignored", nil
	}
	intent := string(obj.PaymentIntent)
	if !stripeIntentRe.MatchString(intent) {
		intent = ""
	}
	if obj.AmountTotal != row.Amount || !strings.EqualFold(obj.Currency, row.Currency) || row.VoucherStatus != "pending" {
		// Paid, but not what was asked or not a voucher we can still give: the money goes back.
		var out struct {
			Due int64 `json:"due"`
		}
		if err := dbJSON(voucherRefundDueSQL, &out, row.ID, obj.AmountTotal, strings.ToUpper(obj.Currency), intent); err != nil || out.Due == 0 {
			return "ignored", err
		}
		logRefund(runRefunds(newDeadline(6*time.Second), 0))
		return "refund_due", nil
	}
	giftAt := now().UTC()
	if sendOn, ok := parseDate(row.SendOn); ok {
		giftAt = giftMailTime(sendOn, set, now())
	}
	var out struct {
		Active int64 `json:"active"`
	}
	if err := dbJSON(activateVoucherSQL, &out, row.ID, intent, giftAt.Format(time.RFC3339)); err != nil || out.Active == 0 {
		return "ignored", err
	}
	return "voucher_active", nil
}
