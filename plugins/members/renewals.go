package main

import (
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnCron("renewals", onRenewals) }

const (
	renewalBatch = 50
	// renewalBudget is the time one run may spend starting batches; the 10 s
	// cron limit leaves room for the mails in flight.
	renewalBudget = 6 * time.Second
	// reminderKeepMonths is how long a sent-reminder row is kept.
	reminderKeepMonths = 13
	reminderCleanBatch = 500
	reminderDateLayout = "2 January 2006"
)

const (
	// sqlDueReminders lists the yearly plans that end within $2 days and have
	// no reminder for that period end yet. Invoice plans always qualify, card
	// plans only when $3 is true. A plan that is set to end, or a member who is
	// not active, is never mailed.
	sqlDueReminders = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', id, 'email', email, 'tier', tier, 'end', period_end, 'invoice', invoice)), '[]'::jsonb) FROM (` +
		`SELECT m.id, m.email, coalesce(t.name, m.tier_slug) AS tier, m.current_period_end AS period_end, m.collection = 'invoice' AS invoice ` +
		`FROM members m LEFT JOIN tiers t ON t.slug = m.tier_slug ` +
		`WHERE m.status = 'active' AND m.plan_status IN ('active', 'trialing') AND m.plan_interval = 'year' AND NOT m.cancel_at_period_end ` +
		`AND m.current_period_end > $1::timestamptz AND m.current_period_end <= $1::timestamptz + $2::int * interval '1 day' ` +
		`AND (m.collection = 'invoice' OR $3::boolean) ` +
		`AND NOT EXISTS (SELECT 1 FROM renewal_reminders r WHERE r.member_id = m.id AND r.period_end = m.current_period_end) ` +
		`ORDER BY m.current_period_end, m.id LIMIT $4::int) due`
	// sqlClaimReminder claims one reminder; it changes a row only for the run
	// that got there first.
	sqlClaimReminder   = `INSERT INTO renewal_reminders (member_id, period_end, sent_at) VALUES ($1::bigint, $2::timestamptz, $3::timestamptz) ON CONFLICT DO NOTHING`
	sqlUnclaimReminder = `DELETE FROM renewal_reminders WHERE member_id = $1::bigint AND period_end = $2::timestamptz`
	sqlPruneReminders  = `DELETE FROM renewal_reminders WHERE (member_id, period_end) IN (SELECT member_id, period_end FROM renewal_reminders WHERE period_end < $1::timestamptz LIMIT $2::int)`
)

type dueReminder struct {
	ID      int64     `json:"id"`
	Email   string    `json:"email"`
	Tier    string    `json:"tier"`
	End     time.Time `json:"end"`
	Invoice bool      `json:"invoice"`
}

// onRenewals mails each member one reminder per period end, then drops old
// reminder rows. A mail error releases the row (the next run retries) and ends
// the run, so a mail outage is not retried in a loop.
func onRenewals(sdk.CronEvent) error {
	t := now()
	deadline := t.Add(renewalBudget)
	pruneReminders(t, deadline)
	s, err := loadSettings()
	if err != nil {
		logWarn("renewals: settings " + hostCode(err))
		return nil
	}
	days := s.reminderDays()
	if days == 0 {
		return nil
	}
	for now().Before(deadline) {
		var due []dueReminder
		if err := dbJSON(sqlDueReminders, &due, timeArg(now()), days, s.RenewalReminderCard, renewalBatch); err != nil {
			logWarn("renewals: list " + hostCode(err))
			return nil
		}
		for _, d := range due {
			if !now().Before(deadline) {
				return nil
			}
			if !remindOne(d, days, s) {
				return nil
			}
		}
		if len(due) < renewalBatch {
			return nil
		}
	}
	return nil
}

// remindOne claims and mails one reminder. It reports false when the run
// should stop.
func remindOne(d dueReminder, days int, s settings) bool {
	end := timeArg(d.End)
	n, err := dbExecN(sqlClaimReminder, d.ID, end, timeArg(now()))
	if err != nil {
		logWarn("renewals: claim " + hostCode(err))
		return false
	}
	if n == 0 {
		return true
	}
	if err := sendRenewalReminder(d.Email, d.Tier, d.End.UTC().Format(reminderDateLayout), d.Invoice, days, s); err != nil {
		if err := dbExec(sqlUnclaimReminder, d.ID, end); err != nil {
			logWarn("renewals: release " + hostCode(err))
		}
		return false
	}
	return true
}

// pruneReminders deletes one batch of reminder rows older than 13 months.
func pruneReminders(t, deadline time.Time) {
	if !now().Before(deadline) {
		return
	}
	if _, err := dbExecN(sqlPruneReminders, timeArg(t.AddDate(0, -reminderKeepMonths, 0)), reminderCleanBatch); err != nil {
		logWarn("renewals: prune " + hostCode(err))
	}
}
