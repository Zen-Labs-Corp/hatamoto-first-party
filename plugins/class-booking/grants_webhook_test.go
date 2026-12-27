package main

import (
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

// planFixture is a customer with an active membership on a product that
// grants 6 days and 4 hours each period (the hour grant rolls over up to
// capHours when that is set).
type planFixture struct {
	e    *pgEnvT
	cust int64
	sub  string
}

func newPlan(t *testing.T, sub string, days, hours, capHours int) planFixture {
	t.Helper()
	e := openPG(t)
	hookEnv(e)
	c := addCustomer(t, e, true)
	prod := seedSyncedProduct(t, e, "membership", 11900)
	if days > 0 {
		seed(t, e, `INSERT INTO cb_plan_grants (product_id, kind, quantity) VALUES ($1, 'day', $2)`, prod, days)
	}
	if hours > 0 {
		cap := any(nil)
		if capHours > 0 {
			cap = capHours
		}
		seed(t, e, `INSERT INTO cb_plan_grants (product_id, kind, quantity, rollover_cap) VALUES ($1, 'hour', $2, $3)`, prod, hours, cap)
	}
	seed(t, e, `INSERT INTO cb_memberships (customer_id, product_id, stripe_subscription_id, status) VALUES ($1, $2, $3, 'active')`, c, prod, sub)
	return planFixture{e: e, cust: c, sub: sub}
}

func grantInvoice(id, sub string, start, end int64) string {
	return `{"id":"` + id + `","customer":"cus_pg1","subscription":"` + sub + `","currency":"eur","amount_paid":11900,"subscription_details":{"metadata":{"cb_purchase":"41","cb_site":"` + testSite + `"}},` +
		`"lines":{"data":[{"period":{"start":` + strconv.FormatInt(start, 10) + `,"end":` + strconv.FormatInt(end, 10) + `}}]}}`
}

func (f planFixture) sum(t *testing.T, kind, invoice string) int64 {
	t.Helper()
	return count(t, f.e, `SELECT COALESCE(sum(k.delta), 0) FROM cb_credits k JOIN cb_purchases p ON p.id = k.purchase_id WHERE k.kind = $1 AND p.stripe_invoice_id = $2`, kind, invoice)
}

func TestPGGrantOncePerInvoiceOutOfOrder(t *testing.T) {
	f := newPlan(t, "sub_g1", 6, 4, 0)
	start, end := time.Now().Unix(), time.Now().Add(30*24*time.Hour).Unix()
	inv := grantInvoice("in_g1", f.sub, start, end)
	sub := `{"id":"sub_g1","status":"active","customer":"cus_pg1","current_period_end":` + strconv.FormatInt(end, 10) + `}`
	pgDeliver(t, "evt_g1", "invoice.paid", inv)
	pgDeliver(t, "evt_g2", "customer.subscription.updated", sub)
	pgDeliver(t, "evt_g3", "invoice.paid", inv)
	pgDeliver(t, "evt_g4", "invoice.paid", inv)
	pgDeliver(t, "evt_g5", "customer.subscription.updated", sub)
	pgDeliver(t, "evt_g6", "invoice.paid", inv)
	if n := count(t, f.e, `SELECT count(*) FROM cb_grant_runs WHERE invoice_id = 'in_g1'`); n != 1 {
		t.Errorf("%d grant runs, want 1", n)
	}
	for kind, want := range map[string]int64{"day": 6, "hour": 240} {
		if n := count(t, f.e, `SELECT count(*) FROM cb_credits WHERE kind = $1 AND reason = 'purchase'`, kind); n != 1 {
			t.Errorf("%s: %d purchase rows, want 1", kind, n)
		}
		if n := f.sum(t, kind, "in_g1"); n != want {
			t.Errorf("%s: %d units, want %d", kind, n, want)
		}
	}
	if n := count(t, f.e, `SELECT count(*) FROM cb_credits k JOIN cb_grant_runs r ON r.purchase_id = k.purchase_id WHERE k.expires_at = to_timestamp($1)`, end); n != 2 {
		t.Errorf("%d rows expire at the period end, want 2", n)
	}
	if n := count(t, f.e, `SELECT count(*) FROM cb_credits WHERE kind = 'session'`); n != 0 {
		t.Errorf("%d session rows", n)
	}
}

func TestPGGrantCarriesOverUpToCap(t *testing.T) {
	f := newPlan(t, "sub_g2", 6, 4, 2)
	day := int64(24 * 3600)
	t0 := time.Now().Unix()
	pgDeliver(t, "evt_c1", "invoice.paid", grantInvoice("in_c1", f.sub, t0, t0+30*day))
	// 1 h of the 4 h is spent: 3 h unused, the cap of 2 h moves over.
	seed(t, f.e, `INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, expires_at)
		SELECT $1, 'hour', -60, 'booking', p.id, now() + interval '1 day' FROM cb_purchases p WHERE p.stripe_invoice_id = 'in_c1'`, f.cust)
	pgDeliver(t, "evt_c2", "invoice.paid", grantInvoice("in_c2", f.sub, t0+30*day, t0+60*day))
	if n := f.sum(t, "hour", "in_c2"); n != 240+120 {
		t.Errorf("new lot %d min, want 360", n)
	}
	if n := count(t, f.e, `SELECT count(*) FROM cb_credits k JOIN cb_purchases p ON p.id = k.purchase_id
		WHERE p.stripe_invoice_id = 'in_c2' AND k.kind = 'hour' AND k.reason = 'adjust' AND k.delta = 120`); n != 1 {
		t.Error("no +2 h adjust on the new lot")
	}
	if n := f.sum(t, "hour", "in_c1"); n != 240-60-120 {
		t.Errorf("old lot %d min, want 60", n)
	}
	if n := f.sum(t, "day", "in_c2"); n != 6 {
		t.Errorf("days %d, want 6 (no day cap: nothing carried)", n)
	}
	if n := f.sum(t, "day", "in_c1"); n != 6 {
		t.Errorf("old days %d, want 6", n)
	}
	pgDeliver(t, "evt_c3", "invoice.paid", grantInvoice("in_c2", f.sub, t0+30*day, t0+60*day))
	if n := f.sum(t, "hour", "in_c2"); n != 360 {
		t.Errorf("replay changed the new lot: %d", n)
	}
	if n := count(t, f.e, `SELECT count(*) FROM cb_credits WHERE kind IN ('day', 'hour') AND customer_id = $1`, f.cust); n != 7 {
		t.Errorf("%d ledger rows, want 7", n)
	}
}

func TestPGGrantNeedsStoredMembership(t *testing.T) {
	e := openPG(t)
	hookEnv(e)
	end := time.Now().Add(30 * 24 * time.Hour).Unix()
	body := eventBody("evt_n1", "invoice.paid", grantInvoice("in_n1", "sub_none", end-100, end))
	if status, _ := postHook(t, signedHookReq(body)); status != http.StatusServiceUnavailable {
		t.Fatalf("status %d, want 503", status)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_grant_runs`); n != 0 {
		t.Errorf("%d run rows", n)
	}
}

func TestPGGrantStudioPlanWithoutGrants(t *testing.T) {
	f := newPlan(t, "sub_g3", 0, 0, 0)
	end := time.Now().Add(30 * 24 * time.Hour).Unix()
	pgDeliver(t, "evt_s1", "invoice.paid", grantInvoice("in_s1", f.sub, end-100, end))
	if n := count(t, f.e, `SELECT count(*) FROM cb_grant_runs WHERE invoice_id = 'in_s1'`); n != 1 {
		t.Errorf("%d run rows, want 1", n)
	}
	if n := count(t, f.e, `SELECT count(*) FROM cb_credits`); n != 0 {
		t.Errorf("%d credit rows, want 0", n)
	}
}

func TestPGGrantParallelDeliveries(t *testing.T) {
	f := newPlan(t, "sub_g4", 6, 4, 0)
	end := time.Now().Add(30 * 24 * time.Hour).Unix()
	body := eventBody("evt_p1", "invoice.paid", grantInvoice("in_p1", f.sub, end-100, end))
	var bad atomic.Int32
	startTogether(20, func(int) {
		res, err := serve(signedHookReq(body))
		if err != nil || res.Status != http.StatusOK {
			bad.Add(1)
		}
	})
	if n := bad.Load(); n != 0 {
		t.Errorf("%d deliveries failed", n)
	}
	if n := count(t, f.e, `SELECT count(*) FROM cb_grant_runs`); n != 1 {
		t.Errorf("%d run rows, want 1", n)
	}
	if n := count(t, f.e, `SELECT count(*) FROM cb_credits WHERE reason = 'purchase'`); n != 2 {
		t.Errorf("%d purchase rows, want 2", n)
	}
}
