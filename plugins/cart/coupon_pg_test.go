package main

import (
	"testing"
)

// The attempt that owns a coupon is recorded when the coupon is marked open,
// so the clean-up reaches it even when the session create then fails.
func TestPGCouponAttemptSurvivesFailedSession(t *testing.T) {
	e := openPG(t)
	id, _ := seedOrder(t, e, seedOrd{Status: "pending", Hold: "released", Paid: -1})
	if err := dbExec(sqlCouponOpen, id, stamp(now()), 1); err != nil {
		t.Fatal(err)
	}
	// the session create failed: sqlStoreSession never ran
	var due []struct {
		ID      int64 `json:"id"`
		Attempt int   `json:"attempt"`
	}
	if err := dbJSON(sqlCouponsDue, &due, 10); err != nil {
		t.Fatal(err)
	}
	if len(due) != 1 || due[0].ID != id || due[0].Attempt != 1 {
		t.Fatalf("due = %+v, want the order with attempt 1", due)
	}
}

// A /pay restart after the clean-up marked the order done opens it again, and a
// clean-up pass that read the older attempt cannot mark the newer coupon done.
func TestPGCouponRestartAfterCleanUp(t *testing.T) {
	e := openPG(t)
	id, _ := seedOrder(t, e, seedOrd{Status: "pending", Hold: "released", Paid: -1})
	if err := dbExec(sqlCouponOpen, id, stamp(now()), 1); err != nil {
		t.Fatal(err)
	}
	if err := dbExec(sqlCouponDone, id, stamp(now()), 1); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND coupon_state = 'done'`, id); n != 1 {
		t.Fatal("the clean-up did not mark the order done")
	}
	// /pay: attempt 2 marks its coupon open again
	if err := dbExec(sqlCouponOpen, id, stamp(now()), 2); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND coupon_state = 'open' AND session_attempt = 2`, id); n != 1 {
		t.Fatal("the restart left the order unmarked")
	}
	// a pass that read attempt 1 finishes late
	if err := dbExec(sqlCouponDone, id, stamp(now()), 1); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND coupon_state = 'open'`, id); n != 1 {
		t.Fatal("a stale clean-up marked the newer coupon done")
	}
}
