package main

// allowanceReturnSQL gives plan units back for cancelled bookings, once: a
// cancel row of the same kind, lot and expiry as the booking's spend row, and
// only while that lot is live (units of a lot whose period ended are lost).
// A late_cancelled booking gets nothing. The unique index on plan give-backs
// (cb_credits_plan_return_key) and the NOT EXISTS make a second call, a replayed
// webhook or the sweep after a crash write no second row. $1 booking id; 0 is
// the sweep over every cancelled booking (500 rows a run). Unlimited plans
// write no spend row, so they have nothing to give back.
const allowanceReturnSQL = `WITH s AS (SELECT k.customer_id, k.kind, -k.delta AS units, k.purchase_id, k.booking_id, k.expires_at
    FROM cb_credits k JOIN cb_bookings b ON b.id = k.booking_id
   WHERE k.kind IN ('day', 'hour') AND k.reason = 'booking' AND b.status IN ('cancelled', 'cancelled_by_studio')
     AND k.expires_at > now() AND ($1::bigint = 0 OR k.booking_id = $1::bigint)
     AND NOT EXISTS (SELECT 1 FROM cb_credits r WHERE r.booking_id = k.booking_id AND r.kind IN ('day', 'hour') AND r.reason = 'cancel')
   ORDER BY k.booking_id LIMIT 500)
INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, booking_id, expires_at)
SELECT customer_id, kind, units, 'cancel', purchase_id, booking_id, expires_at FROM s
ON CONFLICT DO NOTHING`

// returnAllowance gives the plan units of cancelled booking id back (0: sweep
// every cancelled booking, 500 a run). Best effort: a failure is logged and
// never fails the caller; the tick's sweep does it again.
func returnAllowance(id int64) {
	if err := dbExec(allowanceReturnSQL, id); err != nil {
		logStep("allowance return", err)
	}
}

// returnAllowances is returnAllowance for each booking a statement cancelled.
func returnAllowances(ids []int64) {
	for _, id := range ids {
		returnAllowance(id)
	}
}
