package main

// queueBalanceRemindersSQL ($1 hotel-local today as a date) claims and queues
// the balance reminders of confirmed bookings that still owe the balance:
// reminder 1 from seven days before balance_due, reminder 2 from the day
// before it, none after the due date. The counter is claimed and the mail is
// queued in one statement, so overlapping runs queue each reminder once. The
// payload is the number of days left.
const queueBalanceRemindersSQL = `WITH due AS (SELECT id, balance_due - $1::date AS left_days,
    CASE WHEN balance_due - $1::date <= 1 THEN 2 ELSE 1 END AS step
  FROM stay_bookings
  WHERE status = 'confirmed' AND balance_due IS NOT NULL AND balance_paid_at IS NULL AND balance_cents > 0
    AND $1::date BETWEEN balance_due - 7 AND balance_due
    AND balance_reminded < CASE WHEN balance_due - $1::date <= 1 THEN 2 ELSE 1 END
  ORDER BY balance_due, id LIMIT 50),
c AS (UPDATE stay_bookings b SET balance_reminded = due.step, updated_at = now() FROM due
  WHERE b.id = due.id AND b.balance_reminded < due.step RETURNING b.id, due.left_days)
INSERT INTO stay_mail_queue (kind, ref_id, payload) SELECT 'balance_reminder', id, left_days::text FROM c`

// queueBalanceReminders queues the due balance reminders (at most 50 per run).
// Hotel, full-payment and pay-at-hotel bookings have no balance_due and never
// match. The date is the hotel-local today, passed from Go.
func queueBalanceReminders() error {
	return dbExec(queueBalanceRemindersSQL, hotelToday(loadFlowSettings().Loc))
}

// alertUnpaidSQL ($1 hotel-local today as a date) queues one owner email for
// every confirmed or arrived booking whose balance is still unpaid after
// balance_due. The once-marker is the stay_meta key 'bu:<booking id>', inserted
// in the same statement; markers of bookings that no longer owe (paid,
// cancelled, deleted) are pruned.
const alertUnpaidSQL = `WITH gone AS (DELETE FROM stay_meta m WHERE m.key LIKE 'bu:%' AND NOT EXISTS (
    SELECT 1 FROM stay_bookings b WHERE 'bu:' || b.id = m.key AND b.balance_paid_at IS NULL
      AND b.status IN ('confirmed', 'arrived') AND b.balance_due IS NOT NULL) RETURNING 1),
late AS (SELECT id FROM stay_bookings WHERE status IN ('confirmed', 'arrived') AND balance_due IS NOT NULL
    AND balance_paid_at IS NULL AND balance_cents > 0 AND balance_due < $1::date ORDER BY balance_due, id LIMIT 50),
mark AS (INSERT INTO stay_meta (key, value) SELECT 'bu:' || id, $1::text FROM late ON CONFLICT (key) DO NOTHING RETURNING key)
INSERT INTO stay_mail_queue (kind, ref_id, payload) SELECT 'owner_balance_unpaid', substr(key, 4)::bigint, '' FROM mark`

// alertUnpaidBalances queues the owner's unpaid-balance emails (at most 50 per
// run) and prunes the markers of bookings that no longer owe. It changes no
// booking: nothing is cancelled automatically.
func alertUnpaidBalances() error {
	return dbExec(alertUnpaidSQL, hotelToday(loadFlowSettings().Loc))
}
