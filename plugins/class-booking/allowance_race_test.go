package main

import (
	"context"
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
				// the confirm step is Task 6's; here it only ends the hold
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
