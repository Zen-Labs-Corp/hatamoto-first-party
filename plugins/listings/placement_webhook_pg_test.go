package main

import (
	"testing"
	"time"
)

// pgHeld seeds a placement of 2900 GBP in the given status whose Stripe
// session is cs_test_s<id>, the one sessionEventFor names.
func pgHeld(t *testing.T, e *pgEnvT, status string) int64 {
	t.Helper()
	plan := pgPlan(t, e, 1)
	var id int64
	err := e.pool.QueryRow(t.Context(), `INSERT INTO `+e.schema+`.lst_placements
 (plan_id, scope_id, entity_id, slot, status, hold_until, amount_minor, currency, created_at, updated_at)
 VALUES ($1, 'cafes', 'p1', 1, $2, $3, 2900, 'GBP', $4, $4) RETURNING id`,
		plan, status, now().Add(time.Hour), now()).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE lst_placements SET session_id = 'cs_test_s' || id::text WHERE id = $1`, id)
	return id
}

func pgRow(t *testing.T, e *pgEnvT, id int64) (status, intent string, starts, ends *time.Time) {
	t.Helper()
	err := e.pool.QueryRow(t.Context(), `SELECT status, payment_intent, starts_at, ends_at FROM `+e.schema+`.lst_placements WHERE id = $1`, id).Scan(&status, &intent, &starts, &ends)
	if err != nil {
		t.Fatal(err)
	}
	return
}

func TestPGWebhookActivatesOnceAndKeepsLatePayment(t *testing.T) {
	e := openPG(t)
	e.settings = stripeSettings
	id := pgHeld(t, e, "held")
	ev := sessionEventFor(id, "evt_pg1", "checkout.session.completed", "paid", 2900, "gbp")
	if code, word := replyStatus(t, serveStripeWebhook(signedWebhook(ev))); code != 200 || word != "activated" {
		t.Fatalf("first: %d %q", code, word)
	}
	st, pi, starts, ends := pgRow(t, e, id)
	if st != "active" || pi != "pi_test_abc123" || starts == nil || !starts.Equal(now()) || ends == nil || !ends.Equal(now().AddDate(0, 0, 30)) {
		t.Errorf("row = %s %s %v %v", st, pi, starts, ends)
	}
	if _, word := replyStatus(t, serveStripeWebhook(signedWebhook(ev))); word != "duplicate" {
		t.Errorf("replay: %q", word)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_stripe_events`); n != 1 {
		t.Errorf("events = %d, want 1", n)
	}

	// A payment for a hold that was cancelled meanwhile is stored, not placed.
	late := pgHeld(t, e, "cancelled")
	ev = sessionEventFor(late, "evt_pg2", "checkout.session.completed", "paid", 2900, "gbp")
	if _, word := replyStatus(t, serveStripeWebhook(signedWebhook(ev))); word != "late" {
		t.Fatalf("late: %q", word)
	}
	if st, pi, starts, _ := pgRow(t, e, late); st != "cancelled" || pi != "pi_test_abc123" || starts != nil {
		t.Errorf("late row = %s %s %v", st, pi, starts)
	}
}
