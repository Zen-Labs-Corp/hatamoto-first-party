package main

import (
	"errors"
	"time"

	"hatamoto.dev/sdk"
)

const (
	maxMailAttempts = 6
	mailBackoff     = time.Minute
	maxMailBackoff  = time.Hour
)

// queueRemindersSQL ($1 reminder hours) queues one reminder for each
// confirmed booking that starts within the window and has none yet. The
// claim (reminder_queued_at) and the queue row are one statement, so two
// overlapping runs never queue a booking twice. The reminder is at most once:
// a guest is not mailed twice for one booking even when the answer to a send
// was lost.
const queueRemindersSQL = `WITH due AS (UPDATE tb_bookings SET reminder_queued_at = now()
  WHERE id IN (SELECT id FROM tb_bookings WHERE status = 'confirmed' AND reminder_queued_at IS NULL AND starts_at > now()
      AND starts_at - make_interval(hours => $1::int) <= now() ORDER BY starts_at LIMIT 50 FOR UPDATE SKIP LOCKED)
    AND reminder_queued_at IS NULL RETURNING id),
q AS (INSERT INTO tb_mail_queue (kind, booking_id, at_most_once) SELECT 'reminder', id, true FROM due RETURNING 1)
SELECT jsonb_build_object('queued', (SELECT count(*) FROM q))`

// claimMailSQL ($1 booking id or 0, $2 kind or ”) takes the oldest due
// entry, or the one entry of a booking and kind, and marks it as being sent.
// An entry whose send began more than 10 minutes ago is taken again unless it
// is at most once: then a send whose outcome is unknown is never repeated.
const claimMailSQL = `WITH c AS (SELECT id FROM tb_mail_queue WHERE next_at <= now()
    AND (sending_at IS NULL OR (NOT at_most_once AND sending_at < now() - interval '10 minutes'))
    AND ($1::bigint = 0 OR (booking_id = $1::bigint AND kind = $2::text))
  ORDER BY next_at, id LIMIT 1 FOR UPDATE SKIP LOCKED),
u AS (UPDATE tb_mail_queue q SET sending_at = now(), attempts = q.attempts + 1 FROM c WHERE q.id = c.id
  RETURNING q.id, q.kind, q.booking_id, q.at_most_once, q.attempts)
SELECT COALESCE((SELECT to_jsonb(u) FROM u), 'null'::jsonb)`

// deleteMailSQL ($1 entry) and retryMailSQL ($1 entry, $2 seconds to wait)
// finish or release an entry.
const (
	deleteMailSQL = `DELETE FROM tb_mail_queue WHERE id = $1::bigint`
	retryMailSQL  = `UPDATE tb_mail_queue SET sending_at = NULL, next_at = now() + make_interval(secs => $2::int) WHERE id = $1::bigint`
)

// bookingByIDSQL ($1 booking) is the booking in the shape of
// bookingByTokenSQL, or null.
const bookingByIDSQL = `SELECT COALESCE((SELECT to_jsonb(r) FROM (
  SELECT b.id, b.status, COALESCE(b.ref, '') AS ref, b.service_id, b.service_name, b.area_id, b.area_name,
    extract(epoch FROM b.starts_at)::bigint AS starts, extract(epoch FROM b.ends_at)::bigint AS ends, b.party,
    COALESCE(b.name, '') AS name, COALESCE(b.email, '') AS email, COALESCE(b.phone, '') AS phone, b.occasion, b.seq,
    COALESCE(b.token_sealed, '') AS token_sealed,
    b.pay_kind, b.pay_cents, b.noshow_fee_cents, b.per_guest_cents, b.currency,
    COALESCE(extract(epoch FROM b.cancel_by)::bigint, 0) AS cancel_by, b.experience_id, b.experience_name,
    COALESCE((SELECT x.code FROM tb_experiences x WHERE x.id = b.experience_id), '') AS experience_code, b.price_option,
    b.details_saved_at IS NOT NULL AS details_saved
  FROM tb_bookings b WHERE b.id = $1::bigint) r), 'null'::jsonb)`

type queuedMail struct {
	ID         int64  `json:"id"`
	Kind       string `json:"kind"`
	BookingID  int64  `json:"booking_id"`
	AtMostOnce bool   `json:"at_most_once"`
	Attempts   int    `json:"attempts"`
}

// queueReminders queues the due reminders. It does nothing when reminders
// are off (0 hours).
func queueReminders(s engineSettings) (int, error) {
	if s.ReminderHours <= 0 {
		return 0, nil
	}
	var out struct {
		Queued int `json:"queued"`
	}
	err := dbJSON(queueRemindersSQL, &out, s.ReminderHours)
	return out.Queued, err
}

func claimMail(bookingID int64, kind string) (*queuedMail, error) {
	var q *queuedMail
	err := dbJSON(claimMailSQL, &q, bookingID, kind)
	return q, err
}

// deliver sends one claimed entry and settles it. stop is true when the host
// asked to slow down: the caller leaves the rest queued.
//   - Sent: the entry is deleted. When that delete fails an at-least-once mail
//     is sent again later; an at-most-once one is not, its claim stays.
//   - Rate limited or unavailable: nothing was sent, the entry is released.
//   - Any other error: an at-most-once entry is dropped (the send may have
//     happened), the others back off and are dropped after maxMailAttempts.
//   - The booking is not in the state the mail is about: the entry is dropped
//     and nothing is sent.
func deliver(q *queuedMail, s engineSettings, origin string) (stop bool, err error) {
	var b *bookingView
	if err := dbJSON(bookingByIDSQL, &b, q.BookingID); err != nil {
		_ = dbExec(retryMailSQL, q.ID, 60)
		return false, err
	}
	to := ""
	if q.Kind == mailOwner {
		to = s.Contact
	} else if b != nil {
		to = b.Email
	}
	if b == nil || to == "" || !wanted(q.Kind, b) {
		return false, dbExec(deleteMailSQL, q.ID)
	}
	subject, text, body := compose(q.Kind, b, s, origin)
	if subject == "" { // nothing to say (a payment mail whose payment row is gone)
		return false, dbExec(deleteMailSQL, q.ID)
	}
	sendErr := sendMail(to, subject, text, body)
	var he *sdk.HostError
	switch {
	case sendErr == nil:
		return false, dbExec(deleteMailSQL, q.ID)
	case errors.As(sendErr, &he) && (he.Code == sdk.ErrRateLimited || he.Code == sdk.ErrUnavailable):
		_ = dbExec(retryMailSQL, q.ID, 60)
		return true, sendErr
	case q.AtMostOnce || q.Attempts >= maxMailAttempts:
		return false, dbExec(deleteMailSQL, q.ID)
	}
	delay := min(mailBackoff<<q.Attempts, maxMailBackoff)
	_ = dbExec(retryMailSQL, q.ID, int(delay/time.Second))
	return false, sendErr
}

// drainMail sends due mail in order, at most max entries and not past the
// deadline. It stops at the first rate-limit or unavailable answer.
func drainMail(deadline time.Time, max int) error {
	s, err := readEngineSettings()
	if err != nil {
		return err
	}
	origin := siteOrigin()
	for range max {
		if !now().Before(deadline) {
			return nil
		}
		q, err := claimMail(0, "")
		if err != nil || q == nil {
			return err
		}
		stop, err := deliver(q, s, origin)
		if stop {
			return nil
		}
		if err != nil {
			logStep("mail", err)
		}
	}
	return nil
}

// deliverNow sends the queued mail of a booking and kind at once, so a guest
// does not wait for the cron. A failure leaves the entry for the cron.
func deliverNow(bookingID int64, kind string) {
	q, err := claimMail(bookingID, kind)
	if err != nil || q == nil {
		if err != nil {
			logStep("mail", err)
		}
		return
	}
	s, err := readEngineSettings()
	if err != nil {
		_ = dbExec(retryMailSQL, q.ID, 60)
		return
	}
	if _, err := deliver(q, s, siteOrigin()); err != nil {
		logStep("mail", err)
	}
}

// deliverBooking sends a booking's guest mail and its owner mail.
func deliverBooking(guestKind string) func(int64) {
	return func(id int64) {
		deliverNow(id, guestKind)
		deliverNow(id, mailOwner)
	}
}
