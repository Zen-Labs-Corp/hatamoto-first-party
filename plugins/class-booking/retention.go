package main

import "time"

const (
	// retainBatch customers are anonymised per statement, at most retainBatches
	// statements per run: the hourly cron catches up over several runs.
	retainBatch   = 200
	retainBatches = 5
)

// retentionPick selects customers whose last activity (sign-up, sign-in, the
// latest class, the latest payment) lies before $3 and who keep nothing alive:
// no active or past-due membership, no unused credit, no coming booking.
// $3 cut-off, $4 batch size.
const retentionPick = `SELECT c.id FROM cb_customers c
 WHERE c.anonymised_at IS NULL
   AND greatest(c.created_at, c.last_seen_at,
        COALESCE((SELECT max(b.starts_at) FROM cb_bookings b WHERE b.customer_id = c.id), '-infinity'),
        COALESCE((SELECT max(p.paid_at) FROM cb_purchases p WHERE p.customer_id = c.id), '-infinity')) < $3::timestamptz
   AND NOT EXISTS (SELECT 1 FROM cb_memberships m WHERE m.customer_id = c.id AND m.status IN ('active', 'past_due'))
   AND NOT EXISTS (SELECT 1 FROM cb_bookings f WHERE f.customer_id = c.id AND f.status IN ('held', 'booked') AND f.starts_at > now())
   AND ` + creditsLeftExpr + ` = 0
 ORDER BY c.id LIMIT $4::int`

var retentionSQL = anonymiseSQL(retentionPick)

// purgeWalkinsSQL deletes the walk-in names the register took in sessions that
// started before the retention cut. $1 cut.
const purgeWalkinsSQL = `DELETE FROM cb_register WHERE walkin_name IS NOT NULL
 AND session_id IN (SELECT id FROM cb_sessions WHERE starts_at < $1::timestamptz)`

// retention anonymises the customers past the retention months, in batches,
// and stops when the budget is used. Credits, purchases and memberships stay.
func retention(s settings, over func() bool) error {
	cut := now().UTC().AddDate(0, -s.RetentionMonths, 0)
	if err := dbExec(purgeWalkinsSQL, cut.Format(time.RFC3339)); err != nil {
		return err
	}
	for range retainBatches {
		if over() {
			return nil
		}
		var out anonymised
		if err := dbJSON(retentionSQL, &out, "system", "", cut.Format(time.RFC3339), retainBatch); err != nil {
			return err
		}
		if out.Done < retainBatch {
			return nil
		}
	}
	return nil
}
