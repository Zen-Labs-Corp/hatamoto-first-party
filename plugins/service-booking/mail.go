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
	mailBatch       = 50
	reminderBatch   = 50
	pruneBatch      = 500
	// mailLease is how long a claimed row is hidden from other drains while
	// it is being sent.
	mailLease = "2 minutes"
)

func init() {
	guest.OnCron("mail", func(sdk.CronEvent) error {
		mailCron(mailBudget)
		return nil
	})
}

// mailCron is the five-minute job: it ends held bookings that lapsed, queues
// the reminders that came due, sends queued mail and prunes old rows. Each
// step swallows its own errors, so the cron never fails and the next run goes
// on where this one stopped. Reminders are due by the Go clock (now), never
// by the database clock.
func mailCron(budget time.Duration) {
	deadline := now().Add(budget)
	over := func() bool { return !now().Before(deadline) }
	if err := expireHeld(over); err != nil {
		logMailStep("held", err)
	}
	if !over() {
		if err := queueReminders(now(), loadSettings().ReminderHours); err != nil {
			logMailStep("reminders", err)
		}
	}
	if set := loadSettings(); !over() && set.AfterVisitEmail && set.ReviewURL != "" {
		if err := queueAfterVisit(now()); err != nil {
			logMailStep("after_visit", err)
		}
	}
	if !over() {
		if err := drainMail(over, mailBatch); err != nil {
			logMailStep("drain", err)
		}
	}
	if !over() {
		if err := pruneMail(); err != nil {
			logMailStep("prune", err)
		}
	}
}

// logMailStep writes one warn line: the step and the host error code only,
// never an address.
func logMailStep(step string, err error) {
	code := "error"
	var he *sdk.HostError
	if errors.As(err, &he) {
		code = he.Code
	}
	_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": "service-booking mail " + step + " failed: " + code}, nil)
}

// queueRemindersSQL claims the online bookings that start within the reminder
// window and queues their reminder, in ONE statement, so two overlapping runs
// never queue a booking twice. $1 is the time now by the Go clock, $2 the
// reminder hours. A booking made inside the window gets no reminder, and a
// move resets the claim. The ref carries the start, so a reminder for an old
// time is a different row and is skipped when it is composed.
const queueRemindersSQL = `WITH due AS (UPDATE sbk_bookings SET reminder_queued_at = $1::timestamptz WHERE id IN (
   SELECT id FROM sbk_bookings WHERE status = 'confirmed' AND source = 'online' AND reminder_queued_at IS NULL
     AND starts_at > $1::timestamptz AND starts_at <= $1::timestamptz + make_interval(hours => $2::int)
     AND created_at <= starts_at - make_interval(hours => $2::int)
   ORDER BY starts_at LIMIT $3::int FOR UPDATE SKIP LOCKED) RETURNING id, client_id, starts_at),
 q AS (INSERT INTO sbk_mail_queue (kind, ref, to_email)
   SELECT '` + mailReminder + `', due.id || ':' || extract(epoch FROM due.starts_at)::bigint, c.email
   FROM due JOIN sbk_clients c ON c.id = due.client_id WHERE c.email <> ''
   ON CONFLICT ON CONSTRAINT sbk_mail_queue_kind_ref_key DO NOTHING RETURNING 1)
SELECT jsonb_build_object('due', (SELECT count(*) FROM due), 'queued', (SELECT count(*) FROM q))`

// queueReminders queues the reminders due at the given time.
func queueReminders(at time.Time, hours int64) error {
	var out struct {
		Due int64 `json:"due"`
	}
	return dbJSON(queueRemindersSQL, &out, utcText(at), hours, reminderBatch)
}

// queueAfterVisitSQL claims the visits that ended between two hours and three
// days ago and queues one thank-you mail each, in ONE statement, so two
// overlapping runs never queue a booking twice. A test visit (it has a parent
// booking) and a booking without a client are never claimed; the look-back
// keeps a first switch-on from mailing old clients. $1 is the time now by the
// Go clock, $2 the batch size.
const queueAfterVisitSQL = `WITH due AS (UPDATE sbk_bookings SET after_visit_queued_at = $1::timestamptz WHERE id IN (
   SELECT id FROM sbk_bookings WHERE status IN ('confirmed', 'arrived', 'done') AND parent_booking_id IS NULL
     AND after_visit_queued_at IS NULL AND client_id IS NOT NULL
     AND ends_at <= $1::timestamptz - interval '2 hours' AND ends_at > $1::timestamptz - interval '72 hours'
   ORDER BY ends_at LIMIT $2::int FOR UPDATE SKIP LOCKED) RETURNING id, client_id),
 q AS (INSERT INTO sbk_mail_queue (kind, ref, to_email)
   SELECT '` + mailAfterVisit + `', due.id::text, c.email FROM due JOIN sbk_clients c ON c.id = due.client_id WHERE c.email <> ''
   ON CONFLICT ON CONSTRAINT sbk_mail_queue_kind_ref_key DO NOTHING RETURNING 1)
SELECT jsonb_build_object('due', (SELECT count(*) FROM due), 'queued', (SELECT count(*) FROM q))`

// queueAfterVisit queues the after-visit mails due at the given time.
func queueAfterVisit(at time.Time) error {
	var out struct {
		Due int64 `json:"due"`
	}
	return dbJSON(queueAfterVisitSQL, &out, utcText(at), reminderBatch)
}

// claimMailSQL takes the oldest due row in one statement: the lease moves its
// send_after forward, so a drain running at the same time skips it. A row that
// failed ten times is not claimed again.
const claimMailSQL = `WITH c AS (SELECT id FROM sbk_mail_queue WHERE sent_at IS NULL AND attempts < $1::int AND send_after <= now()
   ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED),
 u AS (UPDATE sbk_mail_queue m SET send_after = now() + interval '` + mailLease + `', attempts = m.attempts + 1 FROM c WHERE m.id = c.id
   RETURNING m.id, m.kind, m.ref, m.to_email, m.attempts)
SELECT COALESCE((SELECT to_jsonb(u) FROM u), 'null'::jsonb)`

type queuedMail struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind"`
	Ref      string `json:"ref"`
	To       string `json:"to_email"`
	Attempts int    `json:"attempts"`
}

// claimMail is the next due row, nil when nothing is due.
func claimMail() (*queuedMail, error) {
	var q *queuedMail
	err := dbJSON(claimMailSQL, &q, maxMailAttempts)
	return q, err
}

// outMail is one message, ready for mail.send. Private sets the mail.send
// flag of the same name, for a message that carries a personal form link or
// belongs to a video appointment.
type outMail struct {
	To, Subject, Text, HTML string
	Private                 bool
}

// mailText trims s and turns control characters into spaces.
func mailText(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s))
}

// sendMail sends one message to one recipient. The subject is one line.
func sendMail(m outMail) error {
	args := map[string]any{
		"to":      []string{m.To},
		"subject": capRunes(mailText(m.Subject), maxSubject),
		"text":    m.Text,
		"html":    m.HTML,
	}
	if m.Private {
		args["private"] = true
	}
	return callHost(sdk.FnMailSend, args, nil)
}

// mailEnv is what composing needs besides the booking, read once per drain.
type mailEnv struct {
	set    settings
	origin string // "" = no links
	key    []byte
}

// loadMailEnv reads the settings and the site address. A host error, or a time
// zone that does not load, is an error: the times in a mail must be right, so
// the rows wait.
func loadMailEnv() (mailEnv, error) {
	set := defaultSettings()
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &set); err != nil {
		return mailEnv{}, err
	}
	if set.BadTimezone != "" {
		return mailEnv{}, errors.New("the time zone setting does not load")
	}
	env := mailEnv{set: set, origin: siteOrigin()}
	if env.origin != "" {
		key, err := hmacSecret()
		if err != nil {
			return mailEnv{}, err
		}
		env.key = key
	}
	return env, nil
}

// drainMail sends queued mail in order, at most max rows while over() is
// false. It stops at the first rate-limit or unavailable answer and gives that
// attempt back; any other error backs the row off, and a row that fails ten
// times is left alone. A row with nothing to send (the booking is gone or not
// in the state the mail needs) is marked done like a sent one.
func drainMail(over func() bool, max int) error {
	var env *mailEnv
	for done := 0; done < max && !over(); done++ {
		q, err := claimMail()
		if err != nil || q == nil {
			return err
		}
		if env == nil {
			e, err := loadMailEnv()
			if err != nil {
				_ = giveBack(q.ID)
				return err
			}
			env = &e
		}
		m, ok, err := compose(q.Kind, q.Ref, q.To, *env)
		if err == nil && ok {
			err = sendMail(m)
		}
		var he *sdk.HostError
		switch {
		case err == nil:
			if err := dbExec(`UPDATE sbk_mail_queue SET sent_at = now() WHERE id = $1`, q.ID); err != nil {
				return err
			}
		case errors.As(err, &he) && (he.Code == sdk.ErrRateLimited || he.Code == sdk.ErrUnavailable):
			_ = giveBack(q.ID)
			return nil
		default:
			delay := min(mailBackoff<<(q.Attempts-1), maxMailBackoff)
			_ = dbExec(`UPDATE sbk_mail_queue SET send_after = now() + $2 * interval '1 second' WHERE id = $1`,
				q.ID, int64(delay/time.Second))
		}
	}
	return nil
}

// giveBack returns the attempt a claim took: the row was not tried.
func giveBack(id int64) error {
	return dbExec(`UPDATE sbk_mail_queue SET attempts = greatest(attempts - 1, 0), send_after = now() WHERE id = $1`, id)
}

// pruneMail deletes rows sent more than 30 days ago, and rows that gave up
// that long ago, in one batch. Sent rows stay until then: their kind and ref
// are what keeps a mail from going out twice.
func pruneMail() error {
	return dbExec(`DELETE FROM sbk_mail_queue WHERE id IN (SELECT id FROM sbk_mail_queue
   WHERE sent_at < now() - interval '30 days' OR (sent_at IS NULL AND attempts >= $2::int AND send_after < now() - interval '30 days')
   ORDER BY id LIMIT $1::int)`, pruneBatch, maxMailAttempts)
}
