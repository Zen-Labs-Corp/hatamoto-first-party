package main

import "time"

const (
	voucherBatch   = 500 // rows one statement changes
	voucherBatches = 20  // statements one run of a step may use
	// voucherPendingKeep is how long a voucher that was never paid waits before
	// it is voided: the Checkout session of a purchase lasts well under a day.
	voucherPendingKeep = 24 * time.Hour
	// voucherFailsKeep is how long the counter of a 15-minute window stays; the
	// check only reads the current window.
	voucherFailsKeep = 24 * time.Hour
	// voucherAbandonedKeep is how long a voucher that was voided without ever
	// being paid keeps its names and addresses.
	voucherAbandonedKeep = 30 * 24 * time.Hour
)

// expireVouchersSQL zeroes the balance of active vouchers past their last day
// and writes the matching expire row, so the ledger still adds up to the
// balance. $1 the site-local day. A voucher another run or a spend has locked
// is skipped and found next time.
const expireVouchersSQL = `WITH o AS (SELECT id, balance_cents FROM sbk_vouchers
   WHERE status = 'active' AND expires_on < $1::date AND balance_cents > 0 ORDER BY id LIMIT 500 FOR UPDATE SKIP LOCKED),
 u AS (UPDATE sbk_vouchers v SET balance_cents = 0, updated_at = now() FROM o WHERE v.id = o.id RETURNING v.id, o.balance_cents),
 l AS (INSERT INTO sbk_voucher_ledger (voucher_id, booking_id, delta_cents, reason, by_role)
   SELECT id, NULL, -balance_cents, 'expire', 'system' FROM u RETURNING 1)
SELECT jsonb_build_object('done', (SELECT count(*) FROM u), 'ledger', (SELECT count(*) FROM l))`

// voidStaleSQL voids vouchers that were started but never paid. $1 the
// moment before which a pending voucher was created.
const voidStaleSQL = `WITH u AS (UPDATE sbk_vouchers SET status = 'void', updated_at = now() WHERE id IN (
   SELECT id FROM sbk_vouchers WHERE status = 'pending' AND created_at < $1::timestamptz ORDER BY id LIMIT 500 FOR UPDATE SKIP LOCKED) RETURNING 1)
SELECT jsonb_build_object('done', (SELECT count(*) FROM u))`

// deleteOldFailsSQL deletes the failed-check counters of finished windows.
// $1 the moment before which a window started.
const deleteOldFailsSQL = `WITH d AS (DELETE FROM sbk_voucher_fails WHERE bucket IN (
   SELECT bucket FROM sbk_voucher_fails WHERE bucket < $1::timestamptz ORDER BY bucket LIMIT 500 FOR UPDATE SKIP LOCKED) RETURNING 1)
SELECT jsonb_build_object('done', (SELECT count(*) FROM d))`

// deleteAbandonedVouchersSQL deletes vouchers that were never paid (void, never
// activated) once they are old enough, so the buyer's and recipient's details
// do not wait for the expiry date. $1 the moment before which one was created.
const deleteAbandonedVouchersSQL = `WITH d AS (DELETE FROM sbk_vouchers WHERE id IN (
   SELECT id FROM sbk_vouchers WHERE status = 'void' AND activated_at IS NULL AND created_at < $1::timestamptz ORDER BY id LIMIT 500 FOR UPDATE SKIP LOCKED) RETURNING 1)
SELECT jsonb_build_object('done', (SELECT count(*) FROM d))`

// deleteOldVouchersSQL deletes vouchers whose last day is further back than
// the retention. The ledger goes with them; payments, bookings and the audit
// trail keep their rows (the audit trail keeps the number, no name or address
// is left in it). $1 the day before which a voucher expired.
const deleteOldVouchersSQL = `WITH d AS (DELETE FROM sbk_vouchers WHERE id IN (
   SELECT id FROM sbk_vouchers WHERE expires_on < $1::date ORDER BY id LIMIT 500 FOR UPDATE SKIP LOCKED) RETURNING 1)
SELECT jsonb_build_object('done', (SELECT count(*) FROM d))`

// pruneVouchers is the voucher part of maintain: expire what ran out, void
// what was never paid, delete what is past its retention. Each step repeats
// while it filled a batch and over() is false. A settings read error skips
// the whole step (the day and the retention are the site's); a host error ends
// it and is returned.
func pruneVouchers(over func() bool) error {
	set, err := loadSettingsStrict()
	if err != nil {
		return err
	}
	at := now()
	local := at.In(set.Loc)
	steps := []struct {
		sql string
		arg string
	}{
		{expireVouchersSQL, local.Format(dateLayout)},
		{voidStaleSQL, at.Add(-voucherPendingKeep).UTC().Format(time.RFC3339)},
		{deleteOldFailsSQL, at.Add(-voucherFailsKeep).UTC().Format(time.RFC3339)},
		{deleteAbandonedVouchersSQL, at.Add(-voucherAbandonedKeep).UTC().Format(time.RFC3339)},
		{deleteOldVouchersSQL, local.AddDate(-int(set.RetentionVoucherYears), 0, 0).Format(dateLayout)},
	}
	for _, s := range steps {
		for range voucherBatches {
			if over() {
				return nil
			}
			var out struct {
				Done int64 `json:"done"`
			}
			if err := dbJSON(s.sql, &out, s.arg); err != nil {
				return err
			}
			if out.Done < voucherBatch {
				break
			}
		}
	}
	return nil
}
