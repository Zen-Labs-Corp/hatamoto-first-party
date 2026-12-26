package main

import (
	"strings"
	"testing"
)

// expiryHost is payHost whose expiry batch answers from a list.
func expiryHost(t *testing.T, batches ...string) *payHostT {
	h := newPayHost(t)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "UPDATE stay_bookings SET status = 'expired'") {
			h.order = append(h.order, "batch")
			if len(batches) == 0 {
				return `[]`, nil
			}
			out := batches[0]
			batches = batches[1:]
			return out, nil
		}
		return inner(c)
	}
	return h
}

func never() bool { return false }

func TestExpireHeldWithoutHoldRowSQL(t *testing.T) {
	// A missing hold row counts as lapsed: NOT EXISTS, never a join on holds.
	if !strings.Contains(heldBatchSQL, "NOT EXISTS (SELECT 1 FROM stay_holds h WHERE h.id = b.hold_id AND h.expires_at > now())") ||
		strings.Contains(strings.ToUpper(heldBatchSQL), "JOIN STAY_HOLDS") {
		t.Error("held bookings are selected by NOT EXISTS of a live hold")
	}
	if !strings.Contains(heldBatchSQL, "b.status = 'held'") || !strings.Contains(heldBatchSQL, "SKIP LOCKED") {
		t.Error("only held bookings, skipping locked rows")
	}
	assertGuardWords(t, heldBatchSQL)
	assertGuardWords(t, pruneBatchSQL)
	if !strings.Contains(pruneBatchSQL, "kind NOT IN ('owner_feed_broken', 'owner_feed_recovered', 'owner_channel_clash')") {
		t.Error("the prune step must keep queued feed and clash emails (ref_id is a feed or event id)")
	}
}

func TestExpiredHoldFreesNights(t *testing.T) {
	h := expiryHost(t, `[{"id":4,"hold_id":7,"sessions":["cs_test_old1"]},{"id":5,"hold_id":null,"sessions":[]}]`)
	h.answers["POST https://api.stripe.com/v1/checkout/sessions/cs_test_old1/expire"] = [2]string{"200", `{}`}
	if err := expireHeldBookings(never); err != nil {
		t.Fatal(err)
	}
	if rel := h.statements("DELETE FROM stay_nights WHERE hold_id"); len(rel) != 1 || rel[0].args[0] != int64(7) {
		t.Errorf("releases = %+v", rel)
	}
	if len(h.fetches) != 1 || !strings.HasSuffix(h.fetches[0].url, "/cs_test_old1/expire") {
		t.Errorf("order = %v", h.order)
	}
	if m := h.statements("UPDATE stay_payments SET status = 'expired'"); len(m) != 1 || m[0].args[0] != int64(4) || m[0].args[1] != "cs_test_old1" {
		t.Errorf("session not closed in the books: %+v", m)
	}
}

func TestExpireStripeFailureStillExpires(t *testing.T) {
	h := expiryHost(t, `[{"id":4,"hold_id":7,"sessions":["cs_test_old1"]}]`) // the fake Stripe answers 404
	if err := expireHeldBookings(never); err != nil {
		t.Fatal(err)
	}
	if len(h.statements("DELETE FROM stay_nights WHERE hold_id")) != 1 {
		t.Error("a Stripe failure left the room held")
	}
	if len(h.statements("UPDATE stay_payments SET status = 'expired'")) != 0 {
		t.Error("a session Stripe did not close was closed in the books")
	}
}

func TestExpireIdempotentAndBounded(t *testing.T) {
	h := expiryHost(t) // nothing to do: one statement
	if err := expireHeldBookings(never); err != nil || len(h.statements("UPDATE stay_bookings SET status = 'expired'")) != 1 {
		t.Fatalf("%v %d", err, len(h.statements("UPDATE stay_bookings SET status = 'expired'")))
	}
	full := make([]string, 0, 9)
	row := `{"id":1,"hold_id":null,"sessions":[]}`
	batch := "[" + strings.TrimSuffix(strings.Repeat(row+",", flowBatch), ",") + "]"
	for range 9 {
		full = append(full, batch)
	}
	h2 := expiryHost(t, full...)
	if err := expireHeldBookings(never); err != nil {
		t.Fatal(err)
	}
	if n := len(h2.statements("UPDATE stay_bookings SET status = 'expired'")); n != flowBatches {
		t.Errorf("%d batches, want %d", n, flowBatches)
	}
	h3 := expiryHost(t, batch)
	if err := expireHeldBookings(func() bool { return true }); err != nil || len(h3.dbCalls()) != 0 {
		t.Errorf("a step past its budget called the host: %v", h3.dbCalls())
	}
}

func TestPruneOldBookingsBounded(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `50`, nil }
	if err := pruneOldBookings(1095, never); err != nil {
		t.Fatal(err)
	}
	calls := h.dbCalls()
	if len(calls) != flowBatches || calls[0].args[0] != int64(1095) && calls[0].args[0] != 1095 || calls[0].args[1] != retentionBatch {
		t.Errorf("%d calls, args %v", len(calls), calls[0].args)
	}
	h2 := newFakeHost(t)
	h2.answer = func(call) (string, error) { return `3`, nil } // a short batch ends it
	_ = pruneOldBookings(1095, never)
	if len(h2.dbCalls()) != 1 {
		t.Errorf("%d calls after a short batch", len(h2.dbCalls()))
	}
	h3 := newFakeHost(t)
	_ = pruneOldBookings(1095, func() bool { return true })
	_ = pruneOldBookings(0, never)
	if len(h3.dbCalls()) != 0 {
		t.Error("pruned past the budget or with no retention")
	}
	if !strings.Contains(pruneBatchSQL, "status <> 'held'") {
		t.Error("a held booking must never be pruned")
	}
}

// Real Postgres: the expiry statement against the scaffold's tables.
func TestExpireHeldPG(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 3)
	held := func(in, out string) int64 {
		res, err := hold(stayReq(rt, plan, in, out))
		if err != nil || res.Status != "held" {
			t.Fatalf("%+v %v", res, err)
		}
		return res.HoldID
	}
	book := func(code, status string, holdID any) int64 {
		seed(t, e, `INSERT INTO stay_bookings (code, secret, pay_code, status, room_type_id, check_in, check_out, adults, hold_id)
VALUES ($1, md5($1), 'sb' || $1, $2, $3, '2027-05-10', '2027-05-12', 2, $4)`, code, status, rt, holdID)
		return count(t, e, `SELECT id FROM stay_bookings WHERE code = $1`, code)
	}
	lapsed := book("AA-0001", "held", held("2027-05-10", "2027-05-12"))
	seed(t, e, `UPDATE stay_holds SET expires_at = now() - interval '1 minute' WHERE id = (SELECT hold_id FROM stay_bookings WHERE id = $1)`, lapsed)
	seed(t, e, `UPDATE stay_nights SET expires_at = now() - interval '1 minute' WHERE hold_id = (SELECT hold_id FROM stay_bookings WHERE id = $1)`, lapsed)
	gone := book("AA-0002", "held", held("2027-05-10", "2027-05-12"))
	seed(t, e, `DELETE FROM stay_nights WHERE hold_id = (SELECT hold_id FROM stay_bookings WHERE id = $1)`, gone)
	seed(t, e, `DELETE FROM stay_holds WHERE id = (SELECT hold_id FROM stay_bookings WHERE id = $1)`, gone) // the scaffold's cleanup did it
	live := book("AA-0003", "held", held("2027-05-10", "2027-05-12"))
	seed(t, e, `INSERT INTO stay_payments (booking_id, session_id, amount_cents, currency) VALUES ($1, 'cs_test_lapsed1', 100, 'EUR')`, lapsed)
	confirmedHold := held("2027-06-10", "2027-06-12")
	conf := book("AA-0004", "confirmed", nil)
	seed(t, e, `UPDATE stay_nights SET booking_id = $1 WHERE hold_id = $2`, conf, confirmedHold)
	seed(t, e, `DELETE FROM stay_holds WHERE id = $1`, confirmedHold)

	if err := expireHeldBookings(never); err != nil {
		t.Fatal(err)
	}
	status := func(id int64) string {
		var s string
		if err := dbJSON(`SELECT to_jsonb(status) FROM stay_bookings WHERE id = $1`, &s, id); err != nil {
			t.Fatal(err)
		}
		return s
	}
	for name, want := range map[string][2]any{"lapsed hold": {lapsed, "expired"}, "hold row gone": {gone, "expired"},
		"live hold": {live, "held"}, "confirmed": {conf, "confirmed"}} {
		if got := status(want[0].(int64)); got != want[1] {
			t.Errorf("%s: status %s, want %s", name, got, want[1])
		}
	}
	if n := count(t, e, `SELECT count(*) FROM stay_holds WHERE id = (SELECT hold_id FROM stay_bookings WHERE id = $1)`, lapsed); n != 0 {
		t.Errorf("the lapsed hold row is still there")
	}
	if n := count(t, e, `SELECT count(*) FROM stay_nights WHERE booking_id = $1`, conf); n != 2 {
		t.Errorf("confirmed nights = %d, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_payments WHERE status = 'expired'`); n != 0 { // no Stripe keys here: nothing confirmed the expiry
		t.Errorf("expired sessions = %d", n)
	}
	// Running it again changes nothing.
	if err := expireHeldBookings(never); err != nil || status(live) != "held" || status(lapsed) != "expired" {
		t.Errorf("second run: %v", err)
	}
	// A freed room can be held again by someone else.
	if res, err := hold(stayReq(rt, plan, "2027-05-10", "2027-05-12")); err != nil || res.Status != "held" {
		t.Errorf("rehold = %+v %v", res, err)
	}
}

func TestPruneOldBookingsPG(t *testing.T) {
	e := openPG(t)
	rt, _ := pgFixture(t, e, 1)
	unit := count(t, e, `SELECT id FROM stay_units LIMIT 1`)
	book := func(code, status, out string) int64 {
		seed(t, e, `INSERT INTO stay_bookings (code, secret, pay_code, status, room_type_id, check_in, check_out, adults)
VALUES ($1, md5($1), 'sb' || $1, $2, $3, $4::date - 2, $4::date, 2)`, code, status, rt, out)
		return count(t, e, `SELECT id FROM stay_bookings WHERE code = $1`, code)
	}
	oldDone := book("BB-0001", "confirmed", "2020-01-05")
	oldCancelled := book("BB-0002", "cancelled", "2020-01-05")
	oldHeld := book("BB-0003", "held", "2020-01-05")
	recent := book("BB-0004", "confirmed", "2099-01-05")
	seed(t, e, `INSERT INTO stay_extras (code, name, price_cents, unit) VALUES ('late', 'Late', 100, 'stay')`)
	for _, id := range []int64{oldDone, recent} {
		seed(t, e, `INSERT INTO stay_booking_extras (booking_id, extra_id, qty, unit_cents, total_cents) SELECT $1, id, 1, 100, 100 FROM stay_extras`, id)
		seed(t, e, `INSERT INTO stay_payments (booking_id, session_id, amount_cents, currency) VALUES ($1::bigint, 'cs_test_p' || ($1::bigint)::text, 100, 'EUR')`, id)
		seed(t, e, `INSERT INTO stay_webhook_events (provider, event_id, booking_id) VALUES ('stripe', 'evt_' || ($1::bigint)::text, $1::bigint)`, id)
		seed(t, e, `INSERT INTO stay_mail_queue (kind, ref_id) VALUES ('confirm', $1)`, id)
	}
	seed(t, e, `INSERT INTO stay_nights (unit_id, night, booking_id) VALUES ($1, '2020-01-03', $2), ($1, '2099-01-03', $3)`, unit, oldDone, recent)

	if err := pruneOldBookings(365, never); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_bookings WHERE id = ANY($1)`, []int64{oldDone, oldCancelled}); n != 0 {
		t.Errorf("%d old bookings are left", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_bookings WHERE id = ANY($1)`, []int64{oldHeld, recent}); n != 2 {
		t.Errorf("a held or recent booking was pruned (%d left)", n)
	}
	for _, table := range []string{"stay_booking_extras", "stay_payments", "stay_nights"} {
		if n := count(t, e, `SELECT count(*) FROM `+table+` WHERE booking_id = $1`, oldDone); n != 0 {
			t.Errorf("%s keeps %d rows of a pruned booking", table, n)
		}
		if n := count(t, e, `SELECT count(*) FROM `+table+` WHERE booking_id = $1`, recent); n != 1 {
			t.Errorf("%s lost the rows of a kept booking", table)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM stay_webhook_events`); n != 1 {
		t.Errorf("%d webhook events", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_mail_queue`); n != 1 {
		t.Errorf("%d queued mails", n)
	}
}
