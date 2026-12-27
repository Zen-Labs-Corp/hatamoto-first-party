package main

import (
	"context"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// execQuiet runs SQL in the test schema and returns the error instead of
// failing the test, for use in goroutines.
func execQuiet(e *pgEnvT, sql string, args ...any) error {
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// negativeLedgers is how many customers have a negative hour balance.
func negativeLedgers(e *pgEnvT) (int64, error) {
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		return 0, err
	}
	var n int64
	err = tx.QueryRow(ctx, `SELECT count(*) FROM (SELECT customer_id FROM cb_credits WHERE kind = 'hour' GROUP BY customer_id HAVING sum(delta) < 0) x`).Scan(&n)
	return n, err
}

// TestAllowanceRaceRooms (A1, rooms): a member with 4 hours left holds 20
// different 2 hour slots at once, each hold confirmed as the payment step
// will. Exactly two of them spend the plan, the rest pay the member price
// by card, and the ledger never goes below zero.
func TestAllowanceRaceRooms(t *testing.T) {
	r := newRoomRig(t)
	c := addCustomer(t, r.e, true)
	planOf(t, r.e, c, 4, 240, 20, "active") // member price of a 2 h slot: 4000
	const n = 20
	var done atomic.Bool
	var polls sync.WaitGroup
	polls.Add(1)
	var negative atomic.Int64
	go func() {
		defer polls.Done()
		for !done.Load() {
			if k, err := negativeLedgers(r.e); err != nil || k > 0 {
				negative.Add(1)
			}
		}
	}()
	var mu sync.Mutex
	tally := map[string]int{}
	startTogether(n, func(i int) {
		start := r.at(10, 0).AddDate(0, 0, i)
		for range 400 {
			res, err := holdRoom(c, r.room, start, 2*time.Hour, holdOnline, r.s)
			if err != nil {
				t.Errorf("slot %d: %v", i, err)
				return
			}
			if res.Reason == "already" || res.Reason == "busy" {
				time.Sleep(time.Millisecond)
				continue
			}
			mu.Lock()
			tally[res.Reason]++
			mu.Unlock()
			if res.Reason == "ok" {
				// the hold is confirmed as the payment step does
				if err := execQuiet(r.e, `UPDATE cb_bookings SET status = 'booked', hold_expires_at = NULL WHERE id = $1`, res.BookingID); err != nil {
					t.Errorf("confirm: %v", err)
				}
			}
			return
		}
		t.Errorf("slot %d: never got a turn", i)
	})
	done.Store(true)
	polls.Wait()
	if tally["ok"] != n {
		t.Errorf("%v, want %d ok", tally, n)
	}
	if k := negative.Load(); k != 0 {
		t.Errorf("the ledger was negative (or unreadable) %d times", k)
	}
	if k := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE allowance_used = 120`); k != 2 {
		t.Errorf("%d bookings spent 2 h, want 2", k)
	}
	if k := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE allowance_used = 0 AND card_amount = 4000 AND price_cents = 4000 AND source = 'card'`); k != n-2 {
		t.Errorf("%d card bookings at the member price, want %d", k, n-2)
	}
	if k := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE allowance_used NOT IN (0, 120)`); k != 0 {
		t.Errorf("%d bookings with a partial spend", k)
	}
	left := count(t, r.e, `SELECT sum(delta) FROM cb_credits WHERE kind = 'hour'`)
	used := count(t, r.e, `SELECT COALESCE(sum(allowance_used), 0) FROM cb_bookings WHERE status IN ('held', 'booked')`)
	if left < 0 || left != 240-used {
		t.Errorf("ledger %d, want %d (240 minus %d used)", left, 240-used, used)
	}
	if k := count(t, r.e, `SELECT count(*) FROM cb_credits WHERE reason = 'booking'`); k != 2 {
		t.Errorf("%d spend rows, want 2", k)
	}
}

// dayPlanOf gives the customer an active plan that grants `days` desk days
// (0 = unlimited) with `left` of them left in a lot that ends in 20 days and
// a day discount of `percent` (0 = none).
func dayPlanOf(t *testing.T, e *pgEnvT, cust int64, days, left, percent int, status string) {
	t.Helper()
	seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, currency) VALUES ('Desk plan', 'membership', 11900, 'EUR')`)
	prod := count(t, e, `SELECT max(id) FROM cb_products`)
	if days > 0 {
		seed(t, e, `INSERT INTO cb_plan_grants (product_id, kind, quantity) VALUES ($1, 'day', $2)`, prod, days)
	} else {
		seed(t, e, `INSERT INTO cb_plan_grants (product_id, kind, quantity) VALUES ($1, 'day', NULL)`, prod)
	}
	if percent > 0 {
		seed(t, e, `INSERT INTO cb_discounts (product_id, applies_to, percent) VALUES ($1, 'day', $2)`, prod, percent)
	}
	seed(t, e, `INSERT INTO cb_memberships (customer_id, product_id, stripe_subscription_id, status, current_period_end)
		VALUES ($1, $2, $4, $3, now() + interval '20 days')`, cust, prod, status, "sub_"+strconv.FormatInt(cust, 10))
	ms := count(t, e, `SELECT max(id) FROM cb_memberships`)
	seed(t, e, `INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, membership_id, stripe_invoice_id)
		VALUES ($1, $2, 11900, 'EUR', 'stripe', 'paid', $3, $4)`, cust, prod, ms, "in_plan_"+strconv.FormatInt(cust, 10))
	if left > 0 {
		seed(t, e, `INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, expires_at)
			SELECT $1, 'day', $2, 'purchase', max(id), now() + interval '20 days' FROM cb_purchases WHERE membership_id = $3`, cust, left, ms)
	}
}

// TestAllowanceRaceDays (A1, days): a member with 2 days left holds 20
// different days at once, one date per hold. Exactly two of them are covered
// by the plan, the rest are card days, and the ledger never goes below zero.
func TestAllowanceRaceDays(t *testing.T) {
	e := openPG(t)
	const n = 20
	d := seedDeskDays(t, e, n, 5)
	c := addCustomer(t, e, true)
	dayPlanOf(t, e, c, 2, 2, 0, "active")
	s := pgSettings()
	s.DayStripDays = 40
	var done atomic.Bool
	var polls sync.WaitGroup
	polls.Add(1)
	var negative atomic.Int64
	go func() {
		defer polls.Done()
		for !done.Load() {
			var k int64
			ctx := context.Background()
			tx, err := e.pool.Begin(ctx)
			if err == nil {
				if _, err = tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err == nil {
					err = tx.QueryRow(ctx, `SELECT count(*) FROM (SELECT customer_id FROM cb_credits WHERE kind = 'day' GROUP BY customer_id HAVING sum(delta) < 0) x`).Scan(&k)
				}
				_ = tx.Rollback(ctx)
			}
			if err != nil || k > 0 {
				negative.Add(1)
			}
		}
	}()
	var mu sync.Mutex
	tally := map[string]int{}
	startTogether(n, func(i int) {
		for range 400 {
			res, err := holdDays(c, d.dates[i:i+1], s)
			if err != nil {
				t.Errorf("date %d: %v", i, err)
				return
			}
			if res.Reason == "busy" {
				time.Sleep(time.Millisecond)
				continue
			}
			mu.Lock()
			tally[res.Reason]++
			mu.Unlock()
			return
		}
		t.Errorf("date %d: never got a turn", i)
	})
	done.Store(true)
	polls.Wait()
	if tally["ok"] != n {
		t.Errorf("%v, want %d ok", tally, n)
	}
	if k := negative.Load(); k != 0 {
		t.Errorf("the ledger was negative (or unreadable) %d times", k)
	}
	if k := count(t, e, `SELECT count(*) FROM cb_bookings WHERE allowance_used = 1 AND card_amount = 0 AND source = 'membership'`); k != 2 {
		t.Errorf("%d covered bookings, want 2", k)
	}
	if k := count(t, e, `SELECT count(*) FROM cb_bookings WHERE allowance_used = 0 AND card_amount = 2500 AND source = 'card'`); k != n-2 {
		t.Errorf("%d card bookings, want %d", k, n-2)
	}
	if k := count(t, e, `SELECT sum(delta) FROM cb_credits WHERE kind = 'day'`); k != 0 {
		t.Errorf("%d days left, want 0", k)
	}
	if k := count(t, e, `SELECT count(*) FROM cb_credits WHERE kind = 'day' AND reason = 'booking'`); k != 2 {
		t.Errorf("%d spend rows, want 2", k)
	}
}
