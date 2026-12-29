package main

import (
	"encoding/json"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnCron("mailretry", onMailRetry) }

// The host lets a plugin send 360 mails an hour with a burst of 10, so a
// cohort that starts at once (many sign-in links, receipts and certificates in
// a minute) hits rate_limited after the tenth. A mail refused for that reason
// is kept here and sent again by the one-minute mailretry cron, a few per tick,
// until it expires. Any other failure is tried again up to retryAttempts times
// in all, then the mail is dropped; a put-back keeps the mail's id and creation
// time, so the oldest still goes first.

const (
	// linkMailTTL is how long a sign-in or confirm mail waits: its link works
	// for 15 minutes, so a retry after 10 is the last that is still useful.
	linkMailTTL = 10 * time.Minute
	// courseMailTTL is how long a receipt or certificate mail waits.
	courseMailTTL = 24 * time.Hour
	// retryPerTick is how many waiting mails one run sends; the quota refills
	// at one mail every ten seconds, so a minute holds six.
	retryPerTick = 5
	// retryAttempts is how many sends of a waiting mail may fail with an error
	// other than rate_limited before it is dropped.
	retryAttempts = 3
)

// sqlMailRetryAdd queues one mail unless 500 wait already, so a flood cannot
// fill the table. Arguments: kind,
// address, subject, text, html, expiry.
const sqlMailRetryAdd = `INSERT INTO mail_retry (kind, to_email, subject, body_text, body_html, expires_at) ` +
	`SELECT $1::text, $2::text, left($3::text, 300), $4::text, $5::text, $6::timestamptz WHERE (SELECT count(*) FROM mail_retry) < 500`

// sqlMailRetryTake removes the expired mails and hands out up to $2 of the
// others, oldest first, in one statement: the rows leave the table when they
// are taken, so two overlapping runs never send one mail twice.
const sqlMailRetryTake = `WITH x AS (DELETE FROM mail_retry WHERE expires_at <= $1::timestamptz), ` +
	`d AS (DELETE FROM mail_retry WHERE id IN (SELECT id FROM mail_retry WHERE expires_at > $1::timestamptz ORDER BY id LIMIT $2::int FOR UPDATE SKIP LOCKED) RETURNING *) ` +
	`SELECT coalesce(jsonb_agg(jsonb_build_object('id', id, 'created_at', created_at, 'kind', kind, 'to', to_email, 'subject', subject, 'text', body_text, 'html', body_html, ` +
	`'attempts', attempts, 'expires_at', expires_at) ORDER BY id), '[]'::jsonb) FROM d`

// sqlMailRetryPut puts a taken mail back with its id, creation time and attempt
// count. Arguments: id, created_at, kind, address, subject, text, html,
// attempts, expiry.
const sqlMailRetryPut = `INSERT INTO mail_retry (id, created_at, kind, to_email, subject, body_text, body_html, attempts, expires_at) ` +
	`VALUES ($1::bigint, $2::timestamptz, $3::text, $4::text, $5::text, $6::text, $7::text, $8::int, $9::timestamptz)`

// retrySealContext binds the sealed body of a waiting mail to this use.
const retrySealContext = "mail_retry"

// sealBody seals the text and HTML of a mail into one value for body_text: a
// waiting sign-in mail holds a live link, and the table must not hold it as
// plain text (a database dump would). body_html stays empty.
func sealBody(text, html string) (string, error) {
	b, _ := json.Marshal([2]string{text, html})
	return sealValue(string(b), retrySealContext)
}

// openBody is the text and HTML sealBody sealed.
func openBody(sealed string) (text, html string, ok bool) {
	plain, ok := openValue(sealed, retrySealContext)
	var parts [2]string
	if !ok || json.Unmarshal([]byte(plain), &parts) != nil {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// mailOut is one mail to send.
type mailOut struct {
	Kind, To, Subject, Text, HTML string
	// TTL is how long the mail may wait for quota.
	TTL time.Duration
	// Queue keeps a mail the quota refused. Leave it off for a caller that
	// retries on its own (delivery, renewal reminders): it would send twice.
	Queue bool
}

// sendMail sends m through the host. With m.Queue, a mail the quota refuses is
// queued for the retry cron; the error is still returned, so a caller logs and
// answers as before.
func sendMail(m mailOut) error {
	err := callHost(sdk.FnMailSend, map[string]any{
		"to":      []string{m.To},
		"subject": m.Subject,
		"text":    m.Text,
		"html":    m.HTML,
	}, nil)
	if err != nil && m.Queue && hostCode(err) == sdk.ErrRateLimited {
		queueMail(m)
	}
	return err
}

// queueMail keeps m for the retry cron with its body sealed. A host that cannot
// seal queues nothing: the mail is lost, which beats a link in plain text.
func queueMail(m mailOut) {
	sealed, err := sealBody(m.Text, m.HTML)
	if err != nil {
		logWarn("mail: retry seal " + hostCode(err))
		return
	}
	if err := dbExec(sqlMailRetryAdd, m.Kind, m.To, m.Subject, sealed, "", timeArg(now().Add(m.TTL))); err != nil {
		logWarn("mail: retry queue " + hostCode(err))
	}
}

// waitingMail is a queued mail as the take statement answers it; Text holds
// the sealed body and HTML is empty.
type waitingMail struct {
	ID        int64     `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Kind      string    `json:"kind"`
	To        string    `json:"to"`
	Subject   string    `json:"subject"`
	Text      string    `json:"text"`
	HTML      string    `json:"html"`
	Attempts  int       `json:"attempts"`
	ExpiresAt time.Time `json:"expires_at"`
}

// onMailRetry sends the waiting mails. It stops at the first rate_limited
// answer and puts that mail back, so the quota gets time to refill.
func onMailRetry(sdk.CronEvent) error {
	var rows []waitingMail
	if err := dbJSON(sqlMailRetryTake, &rows, timeArg(now()), retryPerTick); err != nil {
		logWarn("mail: retry take " + hostCode(err))
		return nil
	}
	for i, w := range rows {
		text, html, ok := openBody(w.Text)
		if !ok {
			logWarn("mail: retry open " + w.Kind)
			continue
		}
		err := callHost(sdk.FnMailSend, map[string]any{"to": []string{w.To}, "subject": w.Subject, "text": text, "html": html}, nil)
		if err == nil {
			continue
		}
		code := hostCode(err)
		logWarn("mail: retry " + w.Kind + " " + code)
		if code == sdk.ErrRateLimited {
			// Put this one and every untried mail back for the next tick.
			for _, rest := range rows[i:] {
				putBack(rest, rest.Attempts)
			}
			return nil
		}
		if w.Attempts+1 < retryAttempts {
			putBack(w, w.Attempts+1)
		}
	}
	return nil
}

func putBack(w waitingMail, attempts int) {
	if err := dbExec(sqlMailRetryPut, w.ID, timeArg(w.CreatedAt), w.Kind, w.To, w.Subject, w.Text, w.HTML, attempts, timeArg(w.ExpiresAt)); err != nil {
		logWarn("mail: retry requeue " + hostCode(err))
	}
}
