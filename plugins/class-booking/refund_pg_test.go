package main

import (
	"strconv"
	"strings"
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
	ch := fullRefund("pi_unknown", strconv.FormatInt(p, 10))
	ch.Meta.Site = testSite
	if out, err := applyRefund(ch); err != nil || out != "voided" {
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

// refundFixture is a repro event with its purchase id pointed at a purchase of
// this test database (the recorded ids do not exist here).
func refundFixture(t *testing.T, name string, purchase int64) chargeInfo {
	t.Helper()
	c, err := decodeCharge(fixture(t, name).Data.Object)
	if err != nil {
		t.Fatal(err)
	}
	c.Meta.Purchase = strconv.FormatInt(purchase, 10)
	return c
}

// Two sites share one Stripe account: another site's refund, or one whose
// payment intent matches nothing here, carries our purchase numbers.
func TestPGRefundForeignEventsIgnored(t *testing.T) {
	for _, name := range []string{"charge_refunded_other_site", "charge_refunded_wrong_intent"} {
		t.Run(name, func(t *testing.T) {
			e := openPG(t)
			c := addCustomer(t, e, true)
			p := paidPack(t, e, c, "pi_r1")
			s := bookFixture(t, e, 5)
			m, _ := payMembership(t, e, s, addCustomer(t, e, true))
			for _, id := range []int64{p, m} {
				if out, err := applyRefund(refundFixture(t, name, id)); err != nil || out != "unmatched" {
					t.Fatalf("purchase %d: %q %v", id, out, err)
				}
			}
			if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE id IN ($1, $2) AND status = 'paid'`, p, m); n != 2 {
				t.Errorf("%d of 2 purchases still paid", n)
			}
			if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE reason = 'refund'`); n != 0 {
				t.Errorf("%d refund rows", n)
			}
			if got := balance(t, e, c); got != 3 {
				t.Errorf("balance %d, want 3", got)
			}
			if out, err := applyRefund(fullRefund("pi_r1", "")); err != nil || out != "voided" {
				t.Fatalf("genuine refund: %q %v", out, err)
			}
			if got := balance(t, e, c); got != 0 {
				t.Errorf("balance %d after the genuine refund, want 0", got)
			}
			if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND status = 'refunded'`, p); n != 1 {
				t.Error("purchase not refunded")
			}
		})
	}
}

func TestPGWebhookRefundForeignIgnored(t *testing.T) {
	for i, tc := range []struct{ name, recorded string }{
		{"charge_refunded_other_site", `"cb_purchase":"63"`},
		{"charge_refunded_wrong_intent", `"cb_purchase":"2"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := openPG(t)
			hookEnv(e)
			c := addCustomer(t, e, true)
			p := paidPack(t, e, c, "pi_r1")
			raw := string(fixture(t, tc.name).Data.Object)
			obj := strings.Replace(raw, tc.recorded, `"cb_purchase":"`+strconv.FormatInt(p, 10)+`"`, 1)
			if obj == raw {
				t.Fatalf("fixture has no %s", tc.recorded)
			}
			if out := pgDeliver(t, "evt_f"+strconv.Itoa(i), "charge.refunded", obj); out != `{"status":"unmatched"}` {
				t.Errorf("answer %s", out)
			}
			if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND status = 'paid'`, p); n != 1 {
				t.Error("purchase not paid any more")
			}
			if got := balance(t, e, c); got != 3 {
				t.Errorf("balance %d, want 3", got)
			}
		})
	}
}

func TestPGRefundSameSiteFallback(t *testing.T) {
	e := openPG(t)
	c := addCustomer(t, e, true)
	p := paidPack(t, e, c, "pi_r1")
	ch := fullRefund("pi_other", strconv.FormatInt(p, 10))
	ch.Meta.Site = testSite
	if out, err := applyRefund(ch); err != nil || out != "unmatched" {
		t.Fatalf("other stored intent: %q %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND status = 'paid'`, p); n != 1 {
		t.Fatal("purchase changed although its intent differs")
	}
	seed(t, e, `UPDATE cb_purchases SET stripe_payment_intent_id = NULL WHERE id = $1`, p)
	if out, err := applyRefund(ch); err != nil || out != "voided" {
		t.Fatalf("no stored intent: %q %v", out, err)
	}
	if got := balance(t, e, c); got != 0 {
		t.Errorf("balance %d, want 0", got)
	}
}

func TestPGRefundUnknownMarkerNoFallback(t *testing.T) {
	e := openPG(t)
	c := addCustomer(t, e, true)
	p := paidPack(t, e, c, "pi_r1")
	seed(t, e, `UPDATE cb_purchases SET stripe_payment_intent_id = NULL WHERE id = $1`, p)
	old := siteMarker
	siteMarker = func() string { return "" }
	t.Cleanup(func() { siteMarker = old })
	ch := fullRefund("pi_other", strconv.FormatInt(p, 10))
	ch.Meta.Site = testSite
	if out, err := applyRefund(ch); err != nil || out != "unmatched" {
		t.Fatalf("%q %v", out, err)
	}
	if got := balance(t, e, c); got != 3 {
		t.Errorf("balance %d, want 3", got)
	}
}
