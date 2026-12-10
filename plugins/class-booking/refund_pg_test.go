package main

import (
	"strconv"
	"testing"
)

// paidPack makes a paid pack of 5 for a customer, 2 used, and returns the
// purchase id.
func paidPack(t *testing.T, e *pgEnvT, c int64, pi string) int64 {
	t.Helper()
	s := bookFixture(t, e, 5)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	seed(t, e, `UPDATE cb_products SET credits = 5, validity_days = 90 WHERE id = $1`, pack)
	res, cs := startPaid(t, e, pack, c, s)
	mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: cs, PaymentIntent: pi})
	seed(t, e, `INSERT INTO cb_credits (customer_id, delta, reason, purchase_id) VALUES ($1, -1, 'booking', $2)`, c, res.PurchaseID)
	return res.PurchaseID
}

func fullRefund(pi string, purchase string) chargeInfo {
	return chargeInfo{ID: "ch_1", PaymentIntent: pi, Amount: 10000, AmountRefunded: 10000, Refunded: true, Meta: cbMeta{Purchase: purchase}}
}

func TestPGRefundFullVoids(t *testing.T) {
	e := openPG(t)
	c := addCustomer(t, e, true)
	p := paidPack(t, e, c, "pi_r1")
	if got := balance(t, e, c); got != 3 {
		t.Fatalf("balance %d before, want 3", got)
	}
	if out, err := applyRefund(fullRefund("pi_r1", "")); err != nil || out != "voided" {
		t.Fatalf("%q %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE purchase_id = $1 AND reason = 'refund' AND delta = -3`, p); n != 1 {
		t.Error("no refund row of -3")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND status = 'refunded'`, p); n != 1 {
		t.Error("purchase not refunded")
	}
	if got := balance(t, e, c); got != 0 {
		t.Errorf("balance %d, want 0", got)
	}
}

func TestPGRefundReplay(t *testing.T) {
	e := openPG(t)
	c := addCustomer(t, e, true)
	paidPack(t, e, c, "pi_r1")
	applyRefund(fullRefund("pi_r1", ""))
	if out, err := applyRefund(fullRefund("pi_r1", "")); err != nil || out != "unmatched" {
		t.Errorf("replay: %q %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE reason = 'refund'`); n != 1 {
		t.Errorf("%d refund rows, want 1", n)
	}
}

func TestPGRefundPartialNoted(t *testing.T) {
	e := openPG(t)
	c := addCustomer(t, e, true)
	p := paidPack(t, e, c, "pi_r1")
	rows := count(t, e, `SELECT count(*) FROM cb_credits`)
	part := chargeInfo{ID: "ch_1", PaymentIntent: "pi_r1", Amount: 10000, AmountRefunded: 2500}
	if out, err := applyRefund(part); err != nil || out != "noted" {
		t.Errorf("%q %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits`); n != rows {
		t.Error("a partial refund wrote the ledger")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND status = 'paid'`, p); n != 1 {
		t.Error("a partial refund changed the purchase")
	}
}

func TestPGRefundAllUsed(t *testing.T) {
	e := openPG(t)
	c := addCustomer(t, e, true)
	p := paidPack(t, e, c, "pi_r1")
	seed(t, e, `INSERT INTO cb_credits (customer_id, delta, reason, purchase_id) VALUES ($1, -3, 'booking', $2)`, c, p)
	if out, err := applyRefund(fullRefund("pi_r1", "")); err != nil || out != "refunded" {
		t.Fatalf("%q %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE reason = 'refund'`); n != 0 {
		t.Errorf("%d refund rows with nothing left", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND status = 'refunded'`, p); n != 1 {
		t.Error("purchase not refunded")
	}
}

func TestPGRefundByMetadataFallback(t *testing.T) {
	e := openPG(t)
	c := addCustomer(t, e, true)
	p := paidPack(t, e, c, "pi_r1")
	seed(t, e, `UPDATE cb_purchases SET stripe_payment_intent_id = NULL WHERE id = $1`, p)
	if out, err := applyRefund(fullRefund("pi_unknown", strconv.FormatInt(p, 10))); err != nil || out != "voided" {
		t.Fatalf("%q %v", out, err)
	}
	if got := balance(t, e, c); got != 0 {
		t.Errorf("balance %d", got)
	}
}

func TestPGRefundUnmatched(t *testing.T) {
	e := openPG(t)
	c := addCustomer(t, e, true)
	paidPack(t, e, c, "pi_r1")
	if out, err := applyRefund(fullRefund("pi_other", "999999")); err != nil || out != "unmatched" {
		t.Errorf("%q %v", out, err)
	}
	if got := balance(t, e, c); got != 3 {
		t.Errorf("balance %d, want 3", got)
	}
}

func TestPGRefundMembershipNoLedger(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	p, _ := payMembership(t, e, s, c)
	seed(t, e, `UPDATE cb_purchases SET stripe_payment_intent_id = 'pi_m1' WHERE id = $1`, p)
	if out, err := applyRefund(fullRefund("pi_m1", "")); err != nil || out != "refunded" {
		t.Fatalf("%q %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits`); n != 0 {
		t.Errorf("%d ledger rows for a membership refund", n)
	}
}
