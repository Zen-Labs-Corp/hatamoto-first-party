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
