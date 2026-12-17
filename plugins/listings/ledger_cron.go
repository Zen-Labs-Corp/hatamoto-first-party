package main

// Credit ledger upkeep, run by the placements cron after its own steps. The
// clock is $1, never the database clock. Each statement is safe to repeat.
const (
	// A purchase that never got a payment: its Checkout session ended after
	// an hour, two hours leave room for a late webhook (which still grants).
	ledgerExpireSQL = `UPDATE lst_credits SET status = 'expired', updated_at = $1::timestamptz
 WHERE reason = 'purchase' AND status = 'open' AND created_at < $1::timestamptz - interval '2 hours'`
	// The books are kept for seven years. grant_id is ON DELETE SET NULL, so
	// purging an old grant leaves its newer rows valid.
	ledgerPurgeSQL = `DELETE FROM lst_credits WHERE coalesce(expires_at, paid_at, created_at) < $1::timestamptz - make_interval(years => $2::int)`
)

// ledgerMaintain runs the ledger steps 6 to 8 of onPlacements; each is
// skipped once the job is over its budget, and a failing step is reported by
// its number without stopping the next.
func ledgerMaintain(at string, over func() bool, fail func(int)) {
	if over() {
		return
	}
	if err := dbExec(ledgerExpireSQL, at); err != nil {
		fail(6)
	}
	if over() {
		return
	}
	if err := dbExec(ledgerPurgeSQL, at, placementKeepYears); err != nil {
		fail(7)
	}
	if over() {
		return
	}
	if err := ledgerFeatured(now()); err != nil {
		fail(8)
	}
}
