package main

import "time"

const (
	giftAidBatch   = 200
	giftAidBatches = 5

	// giftAidEndCancelledSQL ends the declaration made with the first gift of a
	// cancelled subscription, at the cancellation date. The webhook runs it too.
	giftAidEndCancelledSQL = `UPDATE giftaid_declarations x SET ended_at = s.cancelled_at, end_reason = 'cancelled'
FROM gifts o JOIN subscriptions s ON s.id = o.subscription_id
WHERE o.id = x.gift_id AND x.ended_at IS NULL AND s.status = 'cancelled' AND s.cancelled_at IS NOT NULL`

	// giftAidEndSingleSQL ends a single-gift declaration on a one-off gift when that gift is paid.
	giftAidEndSingleSQL = `UPDATE giftaid_declarations x SET ended_at = o.paid_at, end_reason = 'single_gift'
FROM gifts o WHERE o.id = x.gift_id AND x.ended_at IS NULL AND x.scope = 'this_gift'
 AND o.frequency = 'one_off' AND o.status IN ('paid', 'refunded') AND o.paid_at IS NOT NULL`

	// giftAidLapseSQL ends an enduring declaration whose donor gave nothing
	// since the retention cutoff $1 and has no running subscription.
	giftAidLapseSQL = `UPDATE giftaid_declarations x SET ended_at = now(), end_reason = 'lapsed'
WHERE x.ended_at IS NULL AND x.scope = 'enduring' AND x.declared_at < $1::timestamptz
 AND NOT EXISTS (SELECT 1 FROM donors dn WHERE (dn.id = x.donor_id OR dn.email_lc = x.email_lc) AND dn.last_gift_at >= $1::timestamptz)
 AND NOT EXISTS (SELECT 1 FROM subscriptions s WHERE s.donor_id = x.donor_id AND s.status <> 'cancelled')`

	// giftAidDropUnpaidSQL deletes up to $1 declarations whose gift expired or failed
	// more than 30 days ago. Expired is not final: a late webhook still marks the gift paid.
	giftAidDropUnpaidSQL = `DELETE FROM giftaid_declarations WHERE id IN (SELECT x.id FROM giftaid_declarations x
 JOIN gifts o ON o.id = x.gift_id WHERE o.status IN ('expired', 'failed') AND o.created_at < now() - interval '30 days' ORDER BY x.id LIMIT $1::int)`

	// giftAidDeleteSQL deletes up to $2 declarations that ended before $1 (6 years ago).
	giftAidDeleteSQL = `DELETE FROM giftaid_declarations WHERE id IN (SELECT id FROM giftaid_declarations
 WHERE ended_at < $1::timestamptz ORDER BY id LIMIT $2::int)`
)

// giftAidStep ends, lapses and deletes declarations. It runs with the switch
// off too: kept records still expire. Gift amounts, dates and designation are
// not touched.
func giftAidStep(s settings, over func() bool) error {
	cutoff := now().UTC().AddDate(-s.RetentionYears, 0, 0).Format(time.RFC3339)
	gone := now().UTC().AddDate(-6, 0, 0).Format(time.RFC3339)
	if err := dbExec(giftAidEndCancelledSQL); err != nil {
		return err
	}
	if err := dbExec(giftAidEndSingleSQL); err != nil {
		return err
	}
	if err := dbExec(giftAidLapseSQL, cutoff); err != nil {
		return err
	}
	if err := giftAidBatched(over, giftAidDropUnpaidSQL, giftAidBatch); err != nil {
		return err
	}
	return giftAidBatched(over, giftAidDeleteSQL, gone, giftAidBatch)
}

// giftAidBatched runs a delete (its last argument is the batch size) until a
// batch comes back short, at most giftAidBatches times or until the budget is used.
func giftAidBatched(over func() bool, sql string, args ...any) error {
	for range giftAidBatches {
		if over() {
			return nil
		}
		n, err := dbExecN(sql, args...)
		if err != nil {
			return err
		}
		if n < giftAidBatch {
			return nil
		}
	}
	return nil
}
