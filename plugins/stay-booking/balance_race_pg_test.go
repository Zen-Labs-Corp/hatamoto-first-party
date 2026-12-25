package main

import (
	"context"
	"testing"
	"time"
)

// A delivery of a paid balance event that waits for the delivery of the same
// session ahead of it is its duplicate: the balance stays booked and nothing is
// refunded. The first delivery is played by a transaction that holds the
// booking row, so the second one has taken its snapshot (the session still open)
// before the first one commits.
func TestBalanceDuplicateRacePG(t *testing.T) {
	s := openShop(t)
	rt, plan := pgFixture(t, s.pgEnvT, 2)
	id, _ := webhookBalanceBooking(t, s, rt, plan, "2027-06-01", "2027-06-03", "cs_race1")
	b := s.view(t, id)

	ctx := context.Background()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, q := range []string{"SET LOCAL search_path = " + s.schema,
		`SELECT 1 FROM stay_bookings WHERE id = ` + itoa(id) + ` FOR UPDATE`} {
		if _, err := tx.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	type result struct {
		out string
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := completeBalance(b, "cs_race1", "pi_test_cs_race1", 30000, "eur")
		done <- result{out, err}
	}()
	// Wait until the delivery is blocked on the booking row.
	deadline := time.Now().Add(20 * time.Second)
	for {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM pg_locks WHERE NOT granted`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			rows, err := tx.Query(ctx, `SELECT coalesce(wait_event_type,''), state, left(query,50) FROM pg_stat_activity WHERE backend_type='client backend'`)
			if err != nil {
				t.Fatal(err)
			}
			for rows.Next() {
				var a, b, c string
				if err := rows.Scan(&a, &b, &c); err != nil {
					t.Fatal(err)
				}
				t.Log(a, b, c)
			}
			t.Fatal("the second delivery never waited for the booking")
		}
	}
	for _, q := range []string{
		`UPDATE stay_payments SET status = 'paid' WHERE session_id = 'cs_race1'`,
		`UPDATE stay_bookings SET balance_paid_at = now(), paid_cents = 50000, balance_cents = 0 WHERE id = ` + itoa(id)} {
		if _, err := tx.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	r := <-done
	if r.err != nil || r.out != outDuplicate {
		t.Fatalf("second delivery = %q %v, want %s", r.out, r.err, outDuplicate)
	}
	if len(s.fetches) != 0 || count(t, s.pgEnvT, `SELECT count(*) FROM stay_payments WHERE session_id = 'cs_race1' AND status = 'paid'`) != 1 {
		t.Errorf("the balance was refunded: %v", s.fetches)
	}
}

// A balance paid while a cancellation of the booking is running is not decided
// by the payment: the delivery is retried, and once the booking is cancelled the
// money is refunded.
func TestBalanceDuringCancelPG(t *testing.T) {
	s := openShop(t)
	rt, plan := pgFixture(t, s.pgEnvT, 2)
	id, _ := webhookBalanceBooking(t, s, rt, plan, "2027-06-01", "2027-06-03", "cs_cancel1")
	seed(t, s.pgEnvT, `UPDATE stay_bookings SET guest_email = 'ana@example.com', cancel_claimed_at = now() WHERE id = $1`, id)
	b := s.view(t, id)

	if out, err := completeBalance(b, "cs_cancel1", "pi_test_cs_cancel1", 30000, "eur"); err == nil {
		t.Fatalf("balance paid during a cancellation was decided: %q", out)
	}
	if v := s.view(t, id); v.BalancePaidAt != "" || v.PaidCents != 20000 || len(s.fetches) != 0 {
		t.Fatalf("booking changed or refunded while cancelling: %+v %v", v, s.fetches)
	}
	// The cancellation finishes; Stripe sends the event again.
	seed(t, s.pgEnvT, `UPDATE stay_bookings SET status = 'cancelled', cancel_claimed_at = NULL WHERE id = $1`, id)
	if out, err := completeBalance(b, "cs_cancel1", "pi_test_cs_cancel1", 30000, "eur"); err != nil || out != outBalanceLate {
		t.Fatalf("retry = %q %v", out, err)
	}
	if len(s.fetches) != 1 || count(t, s.pgEnvT, `SELECT count(*) FROM stay_payments WHERE session_id = 'cs_cancel1' AND status = 'refunded' AND refunded_cents = 30000`) != 1 {
		t.Errorf("the balance was not refunded: %v", s.fetches)
	}
	// The guest is told about the balance payment, with its amount.
	var payload string
	if err := dbJSON(`SELECT to_jsonb(payload) FROM stay_mail_queue WHERE kind = 'late_refund' AND ref_id = $1`, &payload, id); err != nil || payload != balanceRefundPrefix+"30000" {
		t.Errorf("late_refund payload = %q %v", payload, err)
	}
}
