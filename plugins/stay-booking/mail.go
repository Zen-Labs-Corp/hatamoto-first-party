package main

import (
	"errors"
	"strings"
	"time"
	"unicode"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	maxMailAttempts = 10
	mailBackoff     = 5 * time.Minute
	maxMailBackoff  = 24 * time.Hour
	maxSubject      = 200
	mailBudget      = 8 * time.Second // the cron call may run 10 s
	mailBatch       = 100
	// mailLease is how long a claimed entry is hidden from other drains while
	// it is being sent.
	mailLease = "2 minutes"
)

func init() {
	guest.OnCron(cronMail, func(sdk.CronEvent) error {
		mailCron(mailBudget)
		return nil
	})
}

// mailCron is the five-minute job: it ends held bookings whose room ran out,
// queues the house guide and pre-arrival check-in emails and the balance reminders, then sends queued mail. Each step swallows its own errors, so the cron never
// fails and the next run goes on where this one stopped.
func mailCron(budget time.Duration) {
	deadline := now().Add(budget)
	over := func() bool { return !now().Before(deadline) }
	if err := expireHeldBookings(over); err != nil {
		logMailStep("held", err)
	}
	if !over() { // before the check-in step: one email per booking
		if err := queueGuideMail(); err != nil {
			logMailStep("guide", err)
		}
	}
	if !over() {
		if err := queuePrearrival(); err != nil {
			logMailStep("prearrival", err)
		}
	}
	if !over() {
		if err := queueBalanceReminders(); err != nil {
			logMailStep("balance", err)
		}
	}
	if !over() {
		if err := drainMail(over, mailBatch); err != nil {
			logMailStep("drain", err)
		}
	}
}

// logMailStep writes one warn line: the step and the host error code only.
func logMailStep(step string, err error) {
	code := "error"
	var he *sdk.HostError
	if errors.As(err, &he) {
		code = he.Code
	}
	logLine("stay-booking mail " + step + " failed: " + code)
}

func logLine(msg string) {
	_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": msg}, nil)
}

// outMail is one message, ready for mail.send.
type outMail struct{ To, Subject, Text, HTML string }

// plainText trims s and turns control characters into spaces; keepLines lets
// line breaks and tabs stay.
func plainText(s string, keepLines bool) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case keepLines && (r == '\n' || r == '\t'):
			return r
		case r == '\r' && keepLines:
			return -1
		case unicode.IsControl(r):
			return ' '
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// sendMail sends one message to one recipient. The subject is one line.
func sendMail(m outMail) error {
	return callHost(sdk.FnMailSend, map[string]any{
		"to":      []string{m.To},
		"subject": capRunes(plainText(m.Subject, false), maxSubject),
		"text":    m.Text,
		"html":    m.HTML,
	}, nil)
}

// deliver composes and sends one queue entry. sent is false when there was
// nothing to send (the booking is gone or not in the state the mail needs,
// no recipient); err is set when it should be tried again. The confirmation
// is marked sent on the booking, so it never goes out twice.
func deliver(kind string, ref int64, payload string) (sent bool, err error) {
	m, ok, err := compose(kind, ref, payload)
	if err != nil || !ok {
		return false, err
	}
	if err := sendMail(m); err != nil {
		return false, err
	}
	if kind == mailConfirm {
		_ = dbExec(`UPDATE stay_bookings SET mailed_at = now() WHERE id = $1`, ref)
	}
	return true, nil
}

type queuedMail struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind"`
	RefID    int64  `json:"ref_id"`
	Payload  string `json:"payload"`
	Attempts int    `json:"attempts"`
}

// claimMail takes the oldest due entry in one statement: the lease moves its
// next_at forward, so a drain running at the same time skips it. nil when
// nothing is due.
func claimMail() (*queuedMail, error) {
	var q *queuedMail
	err := dbJSON(`WITH c AS (SELECT id FROM stay_mail_queue WHERE next_at <= now() ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED),
 u AS (UPDATE stay_mail_queue m SET next_at = now() + interval '`+mailLease+`' FROM c WHERE m.id = c.id
    RETURNING m.id, m.kind, m.ref_id, m.payload, m.attempts)
SELECT coalesce((SELECT to_jsonb(u) FROM u), 'null'::jsonb)`, &q)
	return q, err
}

// drainMail sends queued mail in order, at most max entries while over() is
// false. It stops at the first rate-limit or unavailable answer, leaving the
// rest queued; any other error backs that entry off, and one that keeps
// failing is dropped.
func drainMail(over func() bool, max int) error {
	for done := 0; done < max && !over(); done++ {
		q, err := claimMail()
		if err != nil {
			return err
		}
		if q == nil {
			return nil
		}
		_, err = deliver(q.Kind, q.RefID, q.Payload)
		var he *sdk.HostError
		switch {
		case err == nil:
			_ = dbExec(`DELETE FROM stay_mail_queue WHERE id = $1`, q.ID)
		case errors.As(err, &he) && (he.Code == sdk.ErrRateLimited || he.Code == sdk.ErrUnavailable):
			return nil // the lease runs out and the entry is tried again
		case q.Attempts+1 >= maxMailAttempts:
			_ = dbExec(`DELETE FROM stay_mail_queue WHERE id = $1`, q.ID)
		default:
			delay := min(mailBackoff<<q.Attempts, maxMailBackoff)
			_ = dbExec(`UPDATE stay_mail_queue SET attempts = attempts + 1, next_at = now() + $2 * interval '1 second' WHERE id = $1`,
				q.ID, int64(delay/time.Second))
		}
	}
	return nil
}
