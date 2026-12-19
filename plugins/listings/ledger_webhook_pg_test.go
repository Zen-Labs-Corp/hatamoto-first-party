package main

import (
	"strconv"
	"testing"
)

// pgPurchase seeds an open purchase of 3 credits with an add-on, whose
// Stripe session is cs_test_c<id>, the one ledgerEventFor names.
func pgPurchase(t *testing.T, e *pgEnvT, cid int64) int64 {
	t.Helper()
	id := ledgerPurchase(t, e, cid, 3, "pending", 1)
	seed(t, e, `UPDATE lst_credits SET session_id = 'cs_test_c' || id::text, currency = 'GBP' WHERE id = $1`, id)
	return id
}

func TestPGLedgerWebhookGrantsOnce(t *testing.T) {
	e := openPG(t)
	e.settings = stripeSettings
	cid := ledgerSeedContributor(t, e)
	id := pgPurchase(t, e, cid)
	idStr := strconv.FormatInt(id, 10)
	completed := ledgerEventFor(idStr, "evt_pg1", "checkout.session.completed", "paid", 9900, "gbp", "pi_test_abc123")
	if code, word := replyStatus(t, serveStripeWebhook(signedWebhook(completed))); code != 200 || word != "granted" {
		t.Fatalf("first: %d %q", code, word)
	}
	// Stripe sends a second event type for the same purchase.
	async := ledgerEventFor(idStr, "evt_pg2", "checkout.session.async_payment_succeeded", "paid", 9900, "gbp", "pi_test_abc123")
	if _, word := replyStatus(t, serveStripeWebhook(signedWebhook(async))); word != "duplicate" {
		t.Errorf("second event: %q, want duplicate", word)
	}
	if _, word := replyStatus(t, serveStripeWebhook(signedWebhook(completed))); word != "duplicate" {
		t.Errorf("replay: %q, want duplicate", word)
	}
	if n := count(t, e, `SELECT remaining FROM lst_credits WHERE id = $1`, id); n != 3 {
		t.Errorf("remaining = %d, want 3 granted once", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_credits WHERE reason = 'addon' AND grant_id = $1`, id); n != 1 {
		t.Errorf("add-on rows = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_credits WHERE id = $1 AND status = 'paid' AND payment_intent = 'pi_test_abc123' AND paid_minor = 9900 AND expires_at IS NOT NULL`, id); n != 1 {
		t.Error("purchase row not paid with its intent, amount and expiry")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_stripe_events WHERE placement_id IS NULL`); n != 2 {
		t.Errorf("events with no placement = %d, want 2 (one per event id)", n)
	}
}

func TestPGLedgerWebhookExpiredThenPaid(t *testing.T) {
	e := openPG(t)
	e.settings = stripeSettings
	cid := ledgerSeedContributor(t, e)
	id := pgPurchase(t, e, cid)
	idStr := strconv.FormatInt(id, 10)
	ended := ledgerEventFor(idStr, "evt_pg3", "checkout.session.expired", "unpaid", 0, "gbp", "")
	if _, word := replyStatus(t, serveStripeWebhook(signedWebhook(ended))); word != "cancelled" {
		t.Fatalf("expired: %q", word)
	}
	paid := ledgerEventFor(idStr, "evt_pg4", "checkout.session.completed", "paid", 9900, "gbp", "pi_test_abc123")
	if _, word := replyStatus(t, serveStripeWebhook(signedWebhook(paid))); word != "late" {
		t.Errorf("late payment: %q", word)
	}
	if n := count(t, e, `SELECT remaining FROM lst_credits WHERE id = $1`, id); n != 3 {
		t.Errorf("remaining = %d, want 3", n)
	}
}

func TestPGLedgerWebhookLowerTotalIsRefused(t *testing.T) {
	e := openPG(t)
	e.settings = stripeSettings
	cid := ledgerSeedContributor(t, e)
	id := pgPurchase(t, e, cid)
	idStr := strconv.FormatInt(id, 10)
	low := ledgerEventFor(idStr, "evt_pg5", "checkout.session.completed", "paid", 100, "gbp", "pi_test_abc123")
	if code, word := replyStatus(t, serveStripeWebhook(signedWebhook(low))); code != 200 || word != "mismatch" {
		t.Fatalf("lower total: %d %q", code, word)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_credits WHERE id = $1 AND status = 'open'`, id); n != 1 {
		t.Error("a refused payment changed the purchase")
	}
}
