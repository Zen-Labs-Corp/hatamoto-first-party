package main

import (
	"errors"
	"strconv"
	"time"
)

// ledgerRequiredSQL: credits are required only while the owner sells entry
// credits (an active, undeleted plan that grants some). Without one, posting
// and renewing behave as before the credit plans existed.
const ledgerRequiredSQL = `SELECT to_jsonb(EXISTS (SELECT 1 FROM lst_credit_plans WHERE active AND deleted_at IS NULL AND credits > 0))`

// ledgerDaysSQL makes a spent credit's plan days the days of the draft post
// (the end date is today plus them). $1 days, $2 pending id, $3 contributor,
// $4 the clock.
const ledgerDaysSQL = `UPDATE lst_pending SET days = $1::int, updated_at = $4::timestamptz
 WHERE id = $2::bigint AND contributor_id = $3::bigint AND state = 'draft'`

// ledgerRequired reports whether a spend needs a credit.
func ledgerRequired() (bool, error) {
	var on bool
	err := dbJSON(ledgerRequiredSQL, &on)
	return on, err
}

// ledgerAllowance is the body of spendAllowance. kind is post (a new entry),
// edit (changes to a live entry: free), renew or feature. It returns the id
// of the spend row, 0 when nothing was spent, and false when the action must
// not go ahead (no credit, or a database error while credits are required).
func ledgerAllowance(cid int64, kind, entityID string, pendingID int64, at time.Time) (int64, bool) {
	switch kind {
	case "edit":
		return 0, true
	case "post", "renew":
		required, err := ledgerRequired()
		if err != nil {
			logLine("listings credit plans check failed")
			return 0, false
		}
		if !required {
			return 0, true
		}
	case "feature":
		// A feature credit is needed even when no entry plan is sold.
	default:
		return 0, false
	}
	var pid *int64
	reason := "renew"
	switch kind {
	case "post":
		reason = "entry"
		if loadSettings().Ledger.FreeFirstEntry {
			if _, err := ledgerGrantFree(cid, at); err != nil {
				logLine("listings free credit failed")
			}
		}
		if pendingID > 0 {
			pid = &pendingID
		}
	case "feature":
		reason = "feature"
	}
	sp, err := ledgerSpend(cid, reason, entityID, pid, at)
	switch {
	case errors.Is(err, errNoLedgerCredit):
		return 0, false
	case err != nil:
		logLine("listings credit spend failed")
		return 0, false
	}
	if pid != nil && sp.Days > 0 {
		if err := dbExec(ledgerDaysSQL, sp.Days, pendingID, cid, stamp(at)); err != nil {
			logID("listings credit days not set", strconv.FormatInt(sp.ID, 10))
		}
	}
	return sp.ID, true
}

// ledgerGiveBack returns the credit of a spend whose action did not go
// through. A failure is logged and the caller's reply stays as it was.
func ledgerGiveBack(spendID int64) {
	if spendID <= 0 {
		return
	}
	if _, err := ledgerReturn(spendID, now()); err != nil {
		logID("listings credit not given back", strconv.FormatInt(spendID, 10))
	}
}

// ledgerPendingSpendSQL finds the entry spend of a post (pending id $1).
const ledgerPendingSpendSQL = `SELECT coalesce((SELECT to_jsonb(id) FROM lst_credits WHERE pending_id = $1::bigint AND reason = 'entry' AND delta < 0 ORDER BY id DESC LIMIT 1), 'null'::jsonb)`

// ledgerReturnForPending gives back the entry credit spent on a post the
// owner rejected, once. A post without a spend returns false. Renewals spend
// with no pending id and are not given back.
func ledgerReturnForPending(pendingID int64, at time.Time) (bool, error) {
	var spend *int64
	if err := dbJSON(ledgerPendingSpendSQL, &spend, pendingID); err != nil || spend == nil {
		return false, err
	}
	return ledgerReturn(*spend, at)
}
