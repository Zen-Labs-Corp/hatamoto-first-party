package main

import (
	"strings"
	"time"
)

// The hold part of the hourly job: reminders, expiry (release or warn) and the
// hand-over of a freed date to the next request in the queue. Every mail is
// claimed in the database before it is sent; a rerun never sends it twice.

const holdBatch = 20

// holdDocExpr and holdDocFrom select one hold with the customer behind it, as a jsonb doc. A
// customer who opted out has an empty email, like the other quote mails.
const holdDocExpr = `jsonb_build_object('id', d.id, 'resource', d.resource, 'resource_name', COALESCE(rc.name, d.resource), 'date', d.date,
  'request_id', d.request_id, 'ref', COALESCE(q.prefix || q.number, ''), 'name', COALESCE(c.name, ''),
  'email', CASE WHEN c.opted_out_at IS NULL THEN COALESCE(c.email, '') ELSE '' END, 'expires_at', d.expires_at) AS doc`

const holdDocFrom = `FROM dates d LEFT JOIN resources_cache rc ON rc.slug = d.resource LEFT JOIN requests r ON r.id = d.request_id
  LEFT JOIN customers c ON c.id = r.customer_id LEFT JOIN quotes q ON q.request_id = r.id`

// dueHoldRemindersSQL lists holds that have not ended and end within $2 days
// of the moment $1, and have not been reminded.
const dueHoldRemindersSQL = `SELECT COALESCE(jsonb_agg(t.doc ORDER BY t.id), '[]'::jsonb) FROM (
  SELECT d.id, ` + holdDocExpr + ` ` + holdDocFrom + `
  WHERE d.state = 'held' AND d.parent_id IS NULL AND d.reminded_at IS NULL AND d.expires_at > $1::timestamptz
    AND d.expires_at <= $1::timestamptz + make_interval(days => $2::int)
  ORDER BY d.id LIMIT 20) t`

const claimHoldReminderSQL = `UPDATE dates SET reminded_at = $2::timestamptz WHERE id = $1::bigint AND state = 'held' AND reminded_at IS NULL`
const releaseHoldReminderSQL = `UPDATE dates SET reminded_at = NULL WHERE id = $1::bigint AND state = 'held'`

// graceNoPendingSQL keeps a hold alive while a payment session for it is
// still open (or ended less than an hour ago): the payment event may be late.
const graceNoPendingSQL = `NOT EXISTS (SELECT 1 FROM payments p WHERE p.date_id = d.id AND p.status = 'pending'
  AND p.expires_at > $1::timestamptz - interval '1 hour')`

// dueHoldExpirySQL lists holds that ended and are not kept by a pending
// payment. With $2 = 'warn' it lists only the ones not warned about yet.
const dueHoldExpirySQL = `SELECT COALESCE(jsonb_agg(t.doc ORDER BY t.id), '[]'::jsonb) FROM (
  SELECT d.id, ` + holdDocExpr + ` ` + holdDocFrom + `
  WHERE d.state = 'held' AND d.parent_id IS NULL AND d.expires_at <= $1::timestamptz AND ` + graceNoPendingSQL + `
    AND ($2::text <> 'warn' OR d.warned_at IS NULL)
  ORDER BY d.id LIMIT 20) t`

// expireHoldSQL frees an ended hold (its covered rows go with it) unless a
// payment session is still pending for it.
const expireHoldSQL = `DELETE FROM dates d WHERE d.id = $2::bigint AND d.state = 'held' AND d.parent_id IS NULL
  AND d.expires_at <= $1::timestamptz AND ` + graceNoPendingSQL

const claimHoldWarnSQL = `UPDATE dates SET warned_at = $2::timestamptz WHERE id = $1::bigint AND state = 'held' AND warned_at IS NULL`

type holdDoc struct {
	ID           int64     `json:"id"`
	Resource     string    `json:"resource"`
	ResourceName string    `json:"resource_name"`
	Date         string    `json:"date"`
	RequestID    int64     `json:"request_id"`
	Ref          string    `json:"ref"`
	Name         string    `json:"name"`
	Email        string    `json:"email"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// until is the last day of the hold at the site (the hold ends at midnight
// after it).
func (h holdDoc) until(zone string) string {
	return siteDateAt(h.ExpiresAt.Add(-time.Second), zone)
}

func (h holdDoc) ownerNote(kind, zone string) ownerNote {
	return ownerNote{Kind: kind, Ref: h.Ref, Customer: h.Name, Resource: h.ResourceName, Day: h.Date, Until: h.until(zone)}
}

// runHolds sends the reminders that are due, then ends the holds that ran
// out. It does nothing while dates are off.
func runHolds(s settings, business, zone string, at, start time.Time) {
	if !datesOn(s) {
		return
	}
	runHoldReminders(s, business, zone, at, start)
	runHoldExpiry(s, business, zone, at, start)
}

func runHoldReminders(s settings, business, zone string, at, start time.Time) {
	if s.Dates.HoldReminderDays < 1 {
		return
	}
	var due []holdDoc
	if err := dbJSON(dueHoldRemindersSQL, &due, at, s.Dates.HoldReminderDays); err != nil {
		logf("warn", "quotes: hold reminder list unreadable")
		return
	}
	for _, h := range due {
		if overBudget(start) {
			return
		}
		n, err := dbExecN(claimHoldReminderSQL, h.ID, at)
		if err != nil {
			logf("warn", "quotes: hold reminder not claimed")
			continue
		}
		if n != 1 {
			continue
		}
		notifyOwner(s, h.ownerNote("hold_ending", zone))
		if h.Email == "" {
			continue
		}
		subject, text, htmlBody := holdReminderMail(h.Ref, h.Name, h.ResourceName, h.Date, h.until(zone), business, "")
		if err := sendQuoteMail(h.Email, subject, text, htmlBody); err != nil {
			logf("warn", "quotes: hold reminder not sent: %s", mailErrorText(err))
			if mailRetryable(err) {
				if err := dbExec(releaseHoldReminderSQL, h.ID); err != nil {
					logf("warn", "quotes: hold reminder claim not released")
				}
			}
		}
	}
}

func runHoldExpiry(s settings, business, zone string, at, start time.Time) {
	var due []holdDoc
	if err := dbJSON(dueHoldExpirySQL, &due, at, s.Dates.HoldExpiry); err != nil {
		logf("warn", "quotes: hold expiry list unreadable")
		return
	}
	for _, h := range due {
		if overBudget(start) {
			return
		}
		if s.Dates.HoldExpiry == "warn" {
			n, err := dbExecN(claimHoldWarnSQL, h.ID, at)
			if err != nil || n != 1 {
				continue
			}
			notifyOwner(s, h.ownerNote("hold_ending", zone))
			continue
		}
		n, err := dbExecN(expireHoldSQL, at, h.ID)
		if err != nil {
			logf("warn", "quotes: hold not released")
			continue
		}
		if n != 1 {
			continue
		}
		if h.Email != "" {
			subject, text, htmlBody := holdEndedMail(h.Ref, h.Name, h.ResourceName, h.Date, business)
			if err := sendQuoteMail(h.Email, subject, text, htmlBody); err != nil {
				logf("warn", "quotes: hold ended mail not sent: %s", mailErrorText(err))
			}
		}
		handOver(s, h.Resource, h.Date)
	}
}

// queueHeadSQL reads the first request in line for a date whose request is
// not lost, with what the mails need. $1 resource, $2 day.
const queueHeadSQL = `SELECT COALESCE((SELECT jsonb_build_object('queue_id', dq.id, 'request_id', dq.request_id,
    'version', COALESCE((SELECT max(v.version) FROM quote_versions v JOIN quotes q2 ON q2.id = v.quote_id
      WHERE q2.request_id = dq.request_id AND v.sent_at IS NOT NULL), 0),
    'resource_name', COALESCE(rc.name, dq.resource), 'ref', COALESCE(q.prefix || q.number, ''), 'name', c.name,
    'email', CASE WHEN c.opted_out_at IS NULL THEN c.email ELSE '' END)
  FROM date_queue dq JOIN requests r ON r.id = dq.request_id JOIN customers c ON c.id = r.customer_id
    LEFT JOIN quotes q ON q.request_id = r.id LEFT JOIN resources_cache rc ON rc.slug = dq.resource
  WHERE dq.resource = $1::text AND dq.date = $2::date AND r.status <> 'lost'
  ORDER BY dq.position, dq.id LIMIT 1), 'null'::jsonb)`

// handOverSQL is holdSQL for the queue head plus the removal of its queue row
// ($8), in the one statement: the row leaves the queue only when the hold was
// written.
var handOverSQL = strings.Replace(holdSQL, "qd AS (",
	"dq AS (DELETE FROM date_queue WHERE id = $8::bigint AND EXISTS (SELECT 1 FROM ok)),\nqd AS (", 1)

// handOver offers a freed date to the next request in the queue: a hold of
// the usual length, a mail to that customer and a notice to the owner. It is
// a separate statement from the release that freed the date. Any failure
// leaves the queue as it was.
func handOver(s settings, resource, day string) {
	if !datesOn(s) || !s.Dates.Queue || checkDay(s, day) != nil {
		return
	}
	var head *struct {
		QueueID      int64  `json:"queue_id"`
		RequestID    int64  `json:"request_id"`
		Version      int    `json:"version"`
		ResourceName string `json:"resource_name"`
		Ref          string `json:"ref"`
		Name         string `json:"name"`
		Email        string `json:"email"`
	}
	if err := dbJSON(queueHeadSQL, &head, resource, day); err != nil {
		logf("warn", "quotes: queue unreadable")
		return
	}
	if head == nil {
		return
	}
	var v any
	if head.Version > 0 {
		v = head.Version
	}
	at, zone := now(), siteZone()
	expires := holdExpiresAt(s, at, zone)
	n, err := guardedExec(handOverSQL, resource, day, "held", head.RequestID, v, expires.UTC().Format(time.RFC3339Nano),
		at.UTC().Format(time.RFC3339Nano), head.QueueID)
	if err != nil || n == 0 {
		return
	}
	until := siteDateAt(expires.Add(-time.Second), zone)
	if head.Email != "" {
		subject, text, htmlBody := queueHoldPassedMail(head.Ref, head.Name, head.ResourceName, day, until, siteTitle(), "")
		if err := sendQuoteMail(head.Email, subject, text, htmlBody); err != nil {
			logf("warn", "quotes: queue mail not sent: %s", mailErrorText(err))
		}
	}
	notifyOwner(s, ownerNote{Kind: "hold_passed", Ref: head.Ref, Customer: head.Name, Resource: head.ResourceName, Day: day, Until: until})
}

// requestMailSQL reads the customer behind a request for a hold mail.
const requestMailSQL = `SELECT COALESCE((SELECT jsonb_build_object('ref', COALESCE(q.prefix || q.number, ''), 'name', c.name,
    'email', CASE WHEN c.opted_out_at IS NULL THEN c.email ELSE '' END,
    'resource_name', COALESCE((SELECT name FROM resources_cache WHERE slug = $2::text), $2::text))
  FROM requests r JOIN customers c ON c.id = r.customer_id LEFT JOIN quotes q ON q.request_id = r.id WHERE r.id = $1::bigint), 'null'::jsonb)`

func init() {
	notifyHoldPlaced = func(requestID int64, resource, day string, expires time.Time) {
		var who *struct {
			Ref          string `json:"ref"`
			Name         string `json:"name"`
			Email        string `json:"email"`
			ResourceName string `json:"resource_name"`
		}
		if err := dbJSON(requestMailSQL, &who, requestID, resource); err != nil || who == nil || who.Email == "" {
			return
		}
		until := siteDateAt(expires.Add(-time.Second), siteZone())
		subject, text, htmlBody := holdPlacedMail(who.Ref, who.Name, who.ResourceName, day, until, siteTitle(), "")
		if err := sendQuoteMail(who.Email, subject, text, htmlBody); err != nil {
			logf("warn", "quotes: hold mail not sent: %s", mailErrorText(err))
		}
	}
}
