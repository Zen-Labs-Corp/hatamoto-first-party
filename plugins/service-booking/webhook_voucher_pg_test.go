package main

import (
	"net/http"
	"strings"
	"testing"
)

// boughtVoucher buys a voucher of 50 EUR for Cy, to be sent on 2027-01-05, and
// returns its id. The plugin clock is 2027-01-01 12:00 UTC (London time).
func boughtVoucher(t *testing.T) (*pgEnvT, *fakeStripe, int64) {
	t.Helper()
	e, fs := giftPages(t)
	postBuy(t, buyForm(t))
	return e, fs, count(t, e, `SELECT id FROM sbk_vouchers`)
}

func voucherPaid(evt string, id int64, amount int64, cur, intent string) string {
	return sessionEvent(evt, "checkout.session.completed", "cs_test_fake1", itoa(id), "voucher", "payment", amount, cur, intent)
}

func TestPGWebhookVoucherPaidActivatesInOneStatement(t *testing.T) {
	e, _, id := boughtVoucher(t)
	code, word := deliver(t, voucherPaid("evt_v1", id, 5000, "eur", "pi_v1"))
	if code != http.StatusOK || word != "voucher_active" {
		t.Fatalf("event = %d %q", code, word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE id = $1 AND status = 'active' AND balance_cents = 5000 AND activated_at IS NOT NULL`, id); n != 1 {
		t.Error("the voucher is not active with its whole balance")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_voucher_ledger WHERE voucher_id = $1 AND reason = 'sale' AND delta_cents = 5000 AND by_role = 'system'`, id); n != 1 {
		t.Error("no sale ledger row")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE voucher_id = $1 AND kind = 'voucher' AND status = 'paid' AND stripe_intent_id = 'pi_v1'`, id); n != 1 {
		t.Error("the purchase row is not paid")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'voucher_receipt' AND ref = ($1::bigint)::text AND to_email = 'bea@example.test'`, id); n != 1 {
		t.Error("no receipt mail")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'voucher_gift' AND ref = ($1::bigint)::text AND to_email = 'cy@example.test'
      AND send_after = '2027-01-05T08:00:00Z'`, id); n != 1 {
		t.Error("no gift mail at 08:00 site-local on the send date")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_webhook_events WHERE event_id = 'evt_v1' AND outcome = 'voucher_active' AND booking_id IS NULL`); n != 1 {
		t.Error("the event is not recorded without a booking")
	}

	// A replay, and the same session under a new event id, change nothing.
	if _, word := deliver(t, voucherPaid("evt_v1", id, 5000, "eur", "pi_v1")); word != "duplicate" {
		t.Errorf("replay = %q", word)
	}
	if _, word := deliver(t, voucherPaid("evt_v2", id, 5000, "eur", "pi_v1")); word != "ignored" {
		t.Errorf("same session, new event = %q", word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_voucher_ledger`) + count(t, e, `SELECT count(*) FROM sbk_mail_queue`); n != 3 {
		t.Errorf("%d ledger and mail rows after replays, want 3", n)
	}
}

func TestPGWebhookVoucherGiftOnTheSendDateIsNotInThePast(t *testing.T) {
	e, _, id := boughtVoucher(t)
	// Sent on a date already reached when the event comes: the gift goes now.
	seed(t, e, `UPDATE sbk_vouchers SET send_on = '2027-01-01'`)
	deliver(t, voucherPaid("evt_v1", id, 5000, "eur", "pi_v1"))
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'voucher_gift' AND send_after = '2027-01-01T12:00:00Z'`); n != 1 {
		t.Error("a gift for a date already past is not sent at once")
	}
}

func TestPGWebhookVoucherMismatchRefundsAndVoids(t *testing.T) {
	for name, c := range map[string]struct {
		amount int64
		cur    string
	}{"amount": {4000, "eur"}, "currency": {5000, "usd"}} {
		t.Run(name, func(t *testing.T) {
			e, fs, id := boughtVoucher(t)
			code, word := deliver(t, voucherPaid("evt_m", id, c.amount, c.cur, "pi_m1"))
			if code != http.StatusOK || word != "refund_due" {
				t.Fatalf("mismatch = %d %q", code, word)
			}
			if n := count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE id = $1 AND status = 'void' AND balance_cents = 0`, id); n != 1 {
				t.Error("the voucher is not void")
			}
			if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE voucher_id = $1 AND status = 'refunded' AND stripe_intent_id = 'pi_m1'
          AND amount_cents = $2 AND currency = upper($3)`, id, c.amount, c.cur); n != 1 {
				t.Error("the row does not carry what was charged, refunded")
			}
			row := count(t, e, `SELECT id FROM sbk_payments WHERE voucher_id = $1`, id)
			if calls := fs.calls(refunds); len(calls) != 1 || calls[0].Form.Get("amount") != itoa(c.amount) ||
				calls[0].Form.Get("payment_intent") != "pi_m1" || calls[0].Idem != "sbk-refund-"+itoa(row)+"-0" {
				t.Errorf("refund calls = %+v", calls)
			}
			if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue`) + count(t, e, `SELECT count(*) FROM sbk_voucher_ledger`); n != 0 {
				t.Error("a refused purchase queued a mail or a ledger row")
			}
		})
	}
}

func TestPGWebhookVoucherPaidAfterItWasVoidedIsRefunded(t *testing.T) {
	e, fs, id := boughtVoucher(t)
	seed(t, e, `UPDATE sbk_vouchers SET status = 'void'`)
	if _, word := deliver(t, voucherPaid("evt_late", id, 5000, "eur", "pi_late")); word != "refund_due" {
		t.Fatalf("late payment = %q", word)
	}
	if len(fs.calls(refunds)) != 1 || count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE status = 'active'`) != 0 {
		t.Error("money kept for a voucher that cannot be given")
	}
}

func TestPGWebhookVoucherExpiredSessionVoids(t *testing.T) {
	e, _, id := boughtVoucher(t)
	body := sessionEvent("evt_x", "checkout.session.expired", "cs_test_fake1", itoa(id), "voucher", "payment", 5000, "eur", "")
	if _, word := deliver(t, body); word != "voucher_void" {
		t.Fatalf("expired = %q", word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE status = 'void'`) + count(t, e, `SELECT count(*) FROM sbk_payments WHERE status = 'expired'`); n != 2 {
		t.Error("the voucher and its row are not closed")
	}
}

func TestPGWebhookVoucherUnknownSessionIsIgnored(t *testing.T) {
	e, _, id := boughtVoucher(t)
	for name, body := range map[string]string{
		"other session": sessionEvent("evt_1", "checkout.session.completed", "cs_test_other", itoa(id), "voucher", "payment", 5000, "eur", "pi_1"),
		"other voucher": sessionEvent("evt_2", "checkout.session.completed", "cs_test_fake1", itoa(id+99), "voucher", "payment", 5000, "eur", "pi_1"),
		"bad ref":       sessionEvent("evt_3", "checkout.session.completed", "cs_test_fake1", "abc", "voucher", "payment", 5000, "eur", "pi_1"),
	} {
		if code, word := deliver(t, body); code != http.StatusOK || word != "ignored" {
			t.Errorf("%s = %d %q", name, code, word)
		}
	}
	// Kind deposit with a voucher ref goes down pay's path and finds no booking.
	if _, word := deliver(t, sessionEvent("evt_4", "checkout.session.completed", "cs_test_fake1", itoa(id), "deposit", "payment", 5000, "eur", "pi_1")); word != "ignored" {
		t.Errorf("deposit kind = %q", word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE status = 'pending'`); n != 1 {
		t.Error("an unmatched event changed the voucher")
	}
}

func TestPGWebhookVoucherUnpaidSessionIsIgnored(t *testing.T) {
	e, _, id := boughtVoucher(t)
	body := strings.Replace(voucherPaid("evt_u", id, 5000, "eur", "pi_u"), `"payment_status":"paid"`, `"payment_status":"unpaid"`, 1)
	if _, word := deliver(t, body); word != "ignored" || count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE status = 'active'`) != 0 {
		t.Errorf("an unpaid session = %q", word)
	}
}

func TestPGWebhookChargeRefundedVoidsAnUnspentVoucher(t *testing.T) {
	e, _, id := boughtVoucher(t)
	deliver(t, voucherPaid("evt_v1", id, 5000, "eur", "pi_v1"))
	_, word := deliver(t, hookBody("evt_r1", "charge.refunded", map[string]any{"id": "ch_1", "payment_intent": "pi_v1", "amount_refunded": 5000}))
	if word != "voucher_void" {
		t.Fatalf("refund = %q", word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE voucher_id = $1 AND status = 'refunded' AND refunded_cents = 5000`, id) +
		count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE id = $1 AND status = 'void'`, id); n != 2 {
		t.Error("the row is not refunded and the voucher void")
	}
}

func TestPGWebhookChargeRefundedLeavesASpentVoucher(t *testing.T) {
	e, _, id := boughtVoucher(t)
	deliver(t, voucherPaid("evt_v1", id, 5000, "eur", "pi_v1"))
	seed(t, e, `UPDATE sbk_vouchers SET balance_cents = 3000`)
	_, word := deliver(t, hookBody("evt_r1", "charge.refunded", map[string]any{"id": "ch_1", "payment_intent": "pi_v1", "amount_refunded": 5000}))
	if word != "reconciled" {
		t.Fatalf("refund = %q", word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE voucher_id = $1 AND status = 'refunded'`, id) +
		count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE id = $1 AND status = 'active'`, id); n != 2 {
		t.Error("the row is not reconciled, or the part-spent voucher was voided")
	}
	// A partial refund of an unspent voucher keeps it too.
	e2, _, id2 := boughtVoucher(t)
	deliver(t, voucherPaid("evt_w1", id2, 5000, "eur", "pi_v1"))
	if _, word := deliver(t, hookBody("evt_w2", "charge.refunded", map[string]any{"id": "ch_1", "payment_intent": "pi_v1", "amount_refunded": 1000})); word != "reconciled" {
		t.Errorf("partial refund = %q", word)
	}
	if n := count(t, e2, `SELECT count(*) FROM sbk_vouchers WHERE id = $1 AND status = 'active'`, id2); n != 1 {
		t.Error("a partial refund voided the voucher")
	}
}

func TestVoucherWebhookSQLGuardWords(t *testing.T) {
	for _, sql := range []string{activateVoucherSQL, voucherRefundDueSQL, voidExpiredVoucherSQL, voidRefundedVoucherSQL} {
		assertGuardWords(t, sql)
		if strings.Contains(sql, ";") || strings.Contains(sql, "--") {
			t.Errorf("SQL holds ; or --: %.60q", sql)
		}
	}
	if strings.Contains(voucherRefundDueSQL, "booking") || strings.Contains(voucherRefundDueSQL, mailOwner) {
		t.Error("a voucher refund names a booking or queues an owner notice")
	}
}
