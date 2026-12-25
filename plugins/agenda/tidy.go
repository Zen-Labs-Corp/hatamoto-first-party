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

// tidy applies the retention rules. Every step is its own statement: a step
// that fails is skipped and the others still run. It never fails the cron.
// Answer reminders and the erasure after speaker_retention_months belong to
// the decisions part.
func tidy(now time.Time) {
	s := loadSettings()
	if !s.unread { // never delete anything on default settings
		if base, ok := retentionBase(s); ok && !now.Before(base.AddDate(0, s.RetentionMonths, 0)) {
			// The foreign keys cascade to scores, comments, decisions, tokens and outbox rows.
			_ = dbExec(`DELETE FROM proposals WHERE status IN ('declined', 'withdrawn')`)
		}
		_ = dbExec(`DELETE FROM speakers_map s WHERE s.entry_id IS NULL AND NOT EXISTS (SELECT 1 FROM proposals p WHERE p.speaker_id = s.id)`)
	}
	at := stamp(now)
	_ = dbExec(`DELETE FROM tokens WHERE expires_at < $1::timestamptz`, at)
	_ = dbExec(`DELETE FROM meta WHERE expires_at IS NOT NULL AND expires_at < $1::timestamptz`, at)
	_ = dbExec(`DELETE FROM outbox WHERE sent_at IS NOT NULL AND sent_at < $1::timestamptz - interval '30 days'`, at)
}
