package main

import (
	"errors"
	"net/mail"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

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
	// ownerMailPrefix starts the kinds that go to the owner; their sending is
	// not on the order timeline.
	ownerMailPrefix = "owner_"
	// mailLease is how long a claimed entry is hidden from other drains while
	// it is being sent.
	mailLease = 2 * time.Minute
)

// A claimed entry's next_at moves forward in the same statement, so a drain
// running at the same time skips it. $1 is now, $2 the lease in seconds.
const (
	sqlClaimMail = `WITH c AS (SELECT id FROM mail_queue WHERE next_at <= $1::timestamptz ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED),
 u AS (UPDATE mail_queue m SET next_at = $1::timestamptz + $2 * interval '1 second' FROM c WHERE m.id = c.id
    RETURNING m.id, m.kind, m.order_id, m.attempts, m.dedupe)
SELECT coalesce((SELECT to_jsonb(u) FROM u), 'null'::jsonb)`
	sqlMailDone = `DELETE FROM mail_queue WHERE id = $1`
	// sqlMailEvent puts a sent customer mail on the order timeline. $1 order
	// id, $2 now, $3 the mail kind (never an address).
	sqlMailEvent = `INSERT INTO order_events (order_id, at, actor, kind, text) SELECT $1::bigint, $2::timestamptz, 'system', 'mail', $3::text WHERE $1::bigint > 0`
	sqlMailRetry = `UPDATE mail_queue SET attempts = attempts + 1, next_at = $2::timestamptz WHERE id = $1`
)

func init() {
	guest.OnCron(cronMail, func(sdk.CronEvent) error {
		mailCron(mailBudget)
		return nil
	})
}

// mailCron sends the queued mail. It swallows its errors, so the cron never
// fails and the next run goes on where this one stopped.
func mailCron(budget time.Duration) {
	deadline := now().Add(budget)
	over := func() bool { return !now().Before(deadline) }
	busy, err := drainQueue(over, mailBatch)
	if err != nil {
		code := "error"
		var he *sdk.HostError
		if errors.As(err, &he) {
			code = he.Code
		}
		logLine("cart mail drain failed: " + code)
	}
	if busy {
		return // order mail first: recovery and review mail wait for the next tick
	}
	recoverMail(over)
}

func logLine(msg string) {
	_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": msg}, nil)
}

// outMail is one message, ready for mail.send.
// Headers is sent only when it is not empty (List-Unsubscribe of the recovery mail).
type outMail struct {
	To, Subject, Text, HTML string
	Headers                 map[string]string
}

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

// validEmail reports a plain address of a sane length.
func validEmail(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && len(s) <= 254
}

// capBytes cuts s to at most n bytes, on a rune boundary: the host limits a
// subject in bytes.
func capBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// sendMail sends one message to one recipient. The subject is one line.
func sendMail(m outMail) error {
	args := map[string]any{
		"to":      []string{m.To},
		"subject": capBytes(plainText(m.Subject, false), maxSubject),
		"text":    m.Text,
		"html":    m.HTML,
	}
	if len(m.Headers) > 0 {
		args["headers"] = m.Headers
	}
	return callHost(sdk.FnMailSend, args, nil)
}

type queuedMail struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind"`
	OrderID  int64  `json:"order_id"`
	Attempts int    `json:"attempts"`
	Dedupe   string `json:"dedupe"`
}

// detail is what a queue entry carries beyond kind and order: the part of its
// dedupe key after "<kind>:<order id>:", "" for kinds that have none.
func (q queuedMail) detail() string {
	if parts := strings.SplitN(q.Dedupe, ":", 3); len(parts) == 3 {
		return parts[2]
	}
	return ""
}

// claimMail takes the oldest due entry; nil when nothing is due.
func claimMail() (*queuedMail, error) {
	var q *queuedMail
	err := dbJSON(sqlClaimMail, &q, stamp(now()), int64(mailLease/time.Second))
	return q, err
}

// drainMail is drainQueue for the callers that do not need to know whether
// mail was left due.
func drainMail(over func() bool, max int) error {
	_, err := drainQueue(over, max)
	return err
}

// drainQueue sends queued mail in order, at most max entries while over() is
// false. It stops at the first rate-limit or unavailable answer, leaving the
// rest queued; any other error backs that entry off, and one that keeps
// failing is dropped. An entry with nothing to send (unknown kind, order
// gone, no recipient) is dropped so the queue never sticks. busy reports a
// drain that may have left due mail: the host limited or could not send, or max
// was reached.
func drainQueue(over func() bool, max int) (busy bool, err error) {
	done := 0
	for ; done < max && !over(); done++ {
		q, err := claimMail()
		if err != nil {
			return false, err
		}
		if q == nil {
			return false, nil
		}
		m, ok, err := compose(q.Kind, q.OrderID, q.detail())
		if err == nil && ok {
			err = sendMail(m)
		}
		var he *sdk.HostError
		switch {
		case err == nil && ok && q.Kind == mailGiftCardSent:
			// The queue row goes and the card is marked sent in one statement; a
			// failure leaves the row, and the next attempt mints a fresh code.
			cardID, _ := strconv.ParseInt(q.detail(), 10, 64)
			_ = dbExec(sqlGiftSentDone, q.ID, stamp(now()), cardID)
			_ = dbExec(sqlMailEvent, q.OrderID, stamp(now()), q.Kind)
		case err == nil:
			_ = dbExec(sqlMailDone, q.ID)
			if ok && !strings.HasPrefix(q.Kind, ownerMailPrefix) {
				_ = dbExec(sqlMailEvent, q.OrderID, stamp(now()), q.Kind)
			}
		case errors.As(err, &he) && (he.Code == sdk.ErrRateLimited || he.Code == sdk.ErrUnavailable):
			return true, nil // the lease runs out and the entry is tried again
		case q.Attempts+1 >= maxMailAttempts:
			_ = dbExec(sqlMailDone, q.ID)
		default:
			delay := min(mailBackoff<<q.Attempts, maxMailBackoff)
			_ = dbExec(sqlMailRetry, q.ID, stamp(now().Add(delay)))
		}
	}
	return done >= max, nil
}
