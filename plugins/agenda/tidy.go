package main

import (
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnCron("tidy", func(sdk.CronEvent) error {
		tidy(clock())
		return nil
	})
}

// retentionBase is the date the retention months count from: the day after
// the last agenda day, else the close of the call. ok is false when neither
// is known, so nothing is ever deleted for want of a date.
func retentionBase(s settings) (base time.Time, ok bool) {
	var last *string
	if err := dbJSON(`SELECT to_jsonb(max(day)) FROM idx_sessions WHERE kind = 'session'`, &last); err != nil {
		return time.Time{}, false
	}
	if last != nil {
		if d, err := time.ParseInLocation("2006-01-02", *last, s.location()); err == nil {
			return d.AddDate(0, 0, 1), true
		}
	}
	return s.CFPCloses, !s.CFPCloses.IsZero()
}

// remindSQL queues the answer reminders: d7 when 3 to 7 days are left, d2 when
// 0 to 2 are. Only for an accepted, unanswered talk whose acceptance mail went
// out more than a day ago. The ref is unique per window, so a rerun adds nothing.
// $1 now, $2 today in the site's zone as a date.
const remindSQL = `INSERT INTO outbox (mail, proposal_id, ref, created_at)
SELECT 'answer-reminder', p.id, o.ref || CASE WHEN p.answer_by - $2::date <= 2 THEN ':d2' ELSE ':d7' END, $1::timestamptz
FROM proposals p JOIN decisions d ON d.proposal_id = p.id
JOIN outbox o ON o.proposal_id = p.id AND o.mail = 'decision-accepted' AND o.sent_at IS NOT NULL
  AND o.sent_at < $1::timestamptz - interval '1 day' AND o.ref = to_char(d.decided_at AT TIME ZONE 'UTC', ` + refFmt + `)
WHERE p.status = 'accepted' AND d.outcome = 'accepted' AND d.answer IS NULL
  AND p.answer_by IS NOT NULL AND p.answer_by >= $2::date AND p.answer_by - $2::date <= 7
ON CONFLICT DO NOTHING`

// tidy applies the retention rules. Every step is its own statement: a step
// that fails is skipped and the others still run. It never fails the cron.
// It queues the answer reminders (the mail cron sends them). The erasure after
// speaker_retention_months belongs to a later part.
func tidy(now time.Time) {
	s := loadSettings()
	if !s.unread { // never delete anything on default settings
		if base, ok := retentionBase(s); ok && !now.Before(base.AddDate(0, s.RetentionMonths, 0)) {
			// The foreign keys cascade to scores, comments, decisions, tokens and outbox rows.
			_ = dbExec(`DELETE FROM proposals WHERE status IN ('declined', 'withdrawn')`)
		}
		_ = dbExec(remindSQL, stamp(now), now.In(s.location()).Format(time.DateOnly))
		_ = dbExec(`DELETE FROM speakers_map s WHERE s.entry_id IS NULL AND NOT EXISTS (SELECT 1 FROM proposals p WHERE p.speaker_id = s.id)`)
	}
	at := stamp(now)
	_ = dbExec(`DELETE FROM tokens WHERE expires_at < $1::timestamptz`, at)
	_ = dbExec(`DELETE FROM meta WHERE expires_at IS NOT NULL AND expires_at < $1::timestamptz`, at)
	_ = dbExec(`DELETE FROM outbox WHERE sent_at IS NOT NULL AND sent_at < $1::timestamptz - interval '30 days'
  AND mail IN ('proposal-received', 'proposal-edited', 'answer-received')`, at)
}
