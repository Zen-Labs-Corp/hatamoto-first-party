package main

import (
	"fmt"
	"time"

	"hatamoto.dev/sdk"
)

// The mail queue (pti_mail_queue) is filled when a form is sent. A submit sends its
// own rows at once (sendNow); the upkeep job sends the rest and retries. Every message goes out private: the site's mail log keeps no
// body and masks the recipient. Nothing here logs a recipient or a subject.

const (
	mailLease      = 10 * time.Minute // how long a claimed row is left alone
	mailBackoff    = 5 * time.Minute  // first retry delay, doubled per attempt
	maxMailBackoff = 6 * time.Hour
)

// sendMail sends one message to one recipient, privately.
func sendMail(to, subject, body string) error {
	return callHost(sdk.FnMailSend, sdk.MailSendArgs{To: []string{to}, Subject: subject, Text: body, Private: true}, nil)
}

// queuedMail is a claimed row of the mail queue.
type queuedMail struct {
	ID       int64  `json:"id"`
	To       string `json:"to"`
	Subject  string `json:"subject"`
	Body     string `json:"body"`
	Attempts int    `json:"attempts"`
}

// $1 now, $2 lease in seconds. One statement takes the oldest due row and
// moves its next_at forward, so a drain running at the same time skips it.
const sqlClaimMail = `WITH c AS (SELECT id FROM pti_mail_queue WHERE next_at <= $1::timestamptz ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED),
 u AS (UPDATE pti_mail_queue m SET next_at = $1::timestamptz + $2::int * interval '1 second', attempts = m.attempts + 1
  FROM c WHERE m.id = c.id RETURNING m.id, m."to", m.subject, m.body, m.attempts)
SELECT coalesce((SELECT to_jsonb(u) FROM u), 'null'::jsonb)`

// claimMail leases the oldest due message; nil when none is due.
func claimMail(at time.Time) (*queuedMail, error) {
	var q *queuedMail
	err := dbJSON(sqlClaimMail, &q, at.UTC().Format(time.RFC3339Nano), int(mailLease/time.Second))
	return q, err
}

// drainMail sends queued mail, oldest first, until the deadline or max
// messages. A sent message is deleted. A failed one stays, due again after a
// delay that grows with its attempts; a rate-limit or unavailable answer
// stops the run (the lease runs out and the rest is tried next time).
func drainMail(deadline time.Time, max int) error {
	for i := 0; i < max && now().Before(deadline); i++ {
		q, err := claimMail(now())
		if err != nil || q == nil {
			return err
		}
		if deliver(q) {
			return nil
		}
	}
	return nil
}

// deliver sends one claimed message. A sent one is deleted; a failed one stays,
// due again after a delay that grows with its attempts. stop is true after a
// rate-limit or unavailable answer: the lease runs out and the rest waits.
func deliver(q *queuedMail) (stop bool) {
	err := sendMail(q.To, q.Subject, q.Body)
	if err == nil {
		if err := dbExec(`DELETE FROM pti_mail_queue WHERE id = $1::bigint`, q.ID); err != nil {
			logLine(fmt.Sprintf("mail delete failed id=%d code=%s", q.ID, hostCode(err)))
		}
		return false
	}
	code := hostCode(err)
	logLine(fmt.Sprintf("mail failed id=%d code=%s", q.ID, code))
	if code == string(sdk.ErrRateLimited) || code == string(sdk.ErrUnavailable) {
		return true
	}
	delay := min(mailBackoff<<min(q.Attempts, 10), maxMailBackoff)
	_ = dbExec(`UPDATE pti_mail_queue SET next_at = $2::timestamptz + $3::int * interval '1 second' WHERE id = $1::bigint`,
		q.ID, now().UTC().Format(time.RFC3339Nano), int(delay/time.Second))
	return false
}

// sendNowBudget is how long a submit spends sending its own mail.
const sendNowBudget = 3 * time.Second

// $1 now, $2 lease in seconds, $3 id. attempts = 0, not next_at: next_at is the
// database clock, which the plugin clock may lag. Any claim bumps attempts, so
// a row the upkeep took is skipped here and never sent twice. A row that was
// claimed and is still queued with a future next_at is a send in flight, hung
// or failed: nothing is claimed while one exists, so a slow mail host does not
// hold every later submit; the upkeep retries those rows.
const sqlClaimMailID = `WITH c AS (SELECT id FROM pti_mail_queue WHERE id = $3::bigint AND attempts = 0
   AND NOT EXISTS (SELECT 1 FROM pti_mail_queue WHERE attempts > 0 AND next_at > $1::timestamptz) FOR UPDATE SKIP LOCKED),
 u AS (UPDATE pti_mail_queue m SET next_at = $1::timestamptz + $2::int * interval '1 second', attempts = m.attempts + 1
  FROM c WHERE m.id = c.id RETURNING m.id, m."to", m.subject, m.body, m.attempts)
SELECT coalesce((SELECT to_jsonb(u) FROM u), 'null'::jsonb)`

// sendNow sends the rows a submit just queued, by id, within sendNowBudget.
// What is not sent stays queued for the upkeep. It never returns an error.
func sendNow(ids []int64) {
	deadline := now().Add(sendNowBudget)
	for _, id := range ids {
		if !now().Before(deadline) {
			return
		}
		var q *queuedMail
		if err := dbJSON(sqlClaimMailID, &q, now().UTC().Format(time.RFC3339Nano), int(mailLease/time.Second), id); err != nil {
			logLine(fmt.Sprintf("mail claim failed id=%d code=%s", id, hostCode(err)))
			return
		}
		if q == nil {
			continue
		}
		if deliver(q) {
			return
		}
	}
}
