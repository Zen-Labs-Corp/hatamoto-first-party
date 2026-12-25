package main

import (
	"encoding/json"
	"time"

	"hatamoto.dev/sdk"
)

// The hourly job: it expires quotes that ran out and reminds customers who have
// not answered. Each mail is claimed in the database before it is sent, so a
// rerun or a failed mail never sends it twice.

const (
	maintainBudget = 7 * time.Second
	// reviewWindow: only jobs marked done in the last 7 days are asked, so an
	// upgrade does not mail every past job.
	reviewWindow = 7 * 24 * time.Hour
)

const (
	// latestSentSQL picks the newest sent version of the quote q.
	latestSentSQL = `(SELECT max(version) FROM quote_versions WHERE quote_id = q.id AND sent_at IS NOT NULL)`

	// dueExpirySQL lists quoted requests whose latest sent version ran out: the
	// valid-until day has ended in the zone $1 at the moment $2, the customer has
	// not accepted that version (pending or accepted) and no payment session is
	// still open.
	dueExpirySQL = `SELECT COALESCE(jsonb_agg(t.doc ORDER BY t.id), '[]'::jsonb) FROM (
  SELECT q.id, jsonb_build_object('quote_id', q.id, 'request_id', r.id, 'version', v.version, 'ref', q.prefix || q.number,
    'name', c.name, 'email', CASE WHEN c.opted_out_at IS NULL THEN c.email ELSE '' END, 'valid_until', v.valid_until) AS doc
  FROM quotes q JOIN requests r ON r.id = q.request_id AND r.status = 'quoted'
  JOIN customers c ON c.id = r.customer_id
  JOIN quote_versions v ON v.quote_id = q.id AND v.version = ` + latestSentSQL + `
  WHERE v.valid_until IS NOT NULL AND ((v.valid_until + 1)::timestamp AT TIME ZONE $1::text) <= $2::timestamptz
    AND NOT EXISTS (SELECT 1 FROM acceptances a WHERE a.quote_id = q.id AND a.version = v.version AND a.state IN ('pending', 'accepted'))
    AND NOT EXISTS (SELECT 1 FROM payments p JOIN acceptances a ON a.id = p.acceptance_id
      WHERE a.quote_id = q.id AND p.status = 'pending' AND p.expires_at > $2::timestamptz)
  ORDER BY q.id LIMIT 20) t`

	// expireSQL moves a quoted request to lost "expired" and claims the expired
	// mail in the same statement; rows_affected 1 means the mail is ours to send.
	expireSQL = `WITH m AS (
  UPDATE requests SET status = 'lost', lost_reason = 'expired', updated_at = $4::timestamptz
  WHERE id = $1::bigint AND status = 'quoted' RETURNING id),
e AS (
  INSERT INTO request_events (request_id, from_status, to_status, actor, reason, created_at)
  SELECT id, 'quoted', 'lost', 'cron', 'expired', $4::timestamptz FROM m)
INSERT INTO followups (quote_id, version, kind, day, sent_at)
SELECT $2::bigint, $3::int, 'expired', 0, $4::timestamptz FROM m
ON CONFLICT DO NOTHING`

	// dueFollowupsSQL lists the quotes owed a reminder. $1 is the follow-up days
	// as JSON text, $2 the moment, $3 the site zone. The due day is the largest
	// day that has passed since the quote was mailed; nothing is listed when that
	// day or a later one was already sent.
	dueFollowupsSQL = `SELECT COALESCE(jsonb_agg(t.doc ORDER BY t.id), '[]'::jsonb) FROM (
  SELECT q.id, jsonb_build_object('quote_id', q.id, 'version', q.mailed_version, 'day', d.day, 'ref', q.prefix || q.number,
    'name', c.name, 'email', c.email, 'mailed_at', q.mailed_at, 'valid_until', v.valid_until) AS doc
  FROM quotes q JOIN requests r ON r.id = q.request_id AND r.status = 'quoted'
  JOIN customers c ON c.id = r.customer_id
  JOIN quote_versions v ON v.quote_id = q.id AND v.version = q.mailed_version AND v.sent_at IS NOT NULL
  CROSS JOIN LATERAL (SELECT max(dd.val::int) AS day FROM jsonb_array_elements_text($1::text::jsonb) AS dd(val)
    WHERE q.mailed_at + make_interval(days => dd.val::int) <= $2::timestamptz) d
  WHERE q.mailed_at IS NOT NULL AND q.mailed_version = ` + latestSentSQL + ` AND c.email <> '' AND c.opted_out_at IS NULL AND d.day IS NOT NULL
    AND (v.valid_until IS NULL OR ((v.valid_until + 1)::timestamp AT TIME ZONE $3::text) > $2::timestamptz)
    AND NOT EXISTS (SELECT 1 FROM acceptances a WHERE a.quote_id = q.id AND a.version = q.mailed_version AND a.state <> 'draft')
    AND NOT EXISTS (SELECT 1 FROM request_events e WHERE e.request_id = r.id AND e.actor = 'customer' AND e.created_at >= q.mailed_at)
    AND NOT EXISTS (SELECT 1 FROM followups f WHERE f.quote_id = q.id AND f.version = q.mailed_version AND f.kind = 'followup' AND f.day >= d.day)
  ORDER BY q.id LIMIT 20) t`

	// claimFollowupSQL claims one reminder; rows_affected 0 means it was claimed before.
	claimFollowupSQL = `INSERT INTO followups (quote_id, version, kind, day, sent_at)
VALUES ($1::bigint, $2::int, 'followup', $3::int, $4::timestamptz)
ON CONFLICT DO NOTHING`

	// dueReviewsSQL lists done requests owed a review mail; $1 is the start of the window.
	dueReviewsSQL = `SELECT COALESCE(jsonb_agg(t.doc ORDER BY t.id), '[]'::jsonb) FROM (
  SELECT r.id, jsonb_build_object('request_id', r.id, 'name', c.name, 'email', c.email) AS doc
  FROM requests r JOIN customers c ON c.id = r.customer_id
  WHERE r.status = 'done' AND c.email <> '' AND c.opted_out_at IS NULL
    AND NOT EXISTS (SELECT 1 FROM review_requests rr WHERE rr.request_id = r.id)
    AND EXISTS (SELECT 1 FROM request_events e WHERE e.request_id = r.id AND e.to_status = 'done' AND e.created_at >= $1::timestamptz)
  ORDER BY r.id LIMIT 20) t`

	// claimReviewSQL claims the one review mail of a request; rows_affected 0 means it was claimed before.
	claimReviewSQL = `INSERT INTO review_requests (request_id, optout_hash, sent_at)
VALUES ($1::bigint, $2::text, $3::timestamptz) ON CONFLICT DO NOTHING`

	// releaseReviewSQL gives the claim back when the mail was refused before it left, so the next run retries.
	releaseReviewSQL = `DELETE FROM review_requests WHERE request_id = $1::bigint`
)

// dueQuote is one row of the two lists.
type dueQuote struct {
	QuoteID    int64  `json:"quote_id"`
	RequestID  int64  `json:"request_id"`
	Version    int    `json:"version"`
	Day        int    `json:"day"`
	Ref        string `json:"ref"`
	Name       string `json:"name"`
	Email      string `json:"email"`
	MailedAt   string `json:"mailed_at"`
	ValidUntil string `json:"valid_until"`
}

// onCronMaintain is the hourly job. It never fails the run for a data problem:
// each error is logged without personal data and the job goes on.
func onCronMaintain(sdk.CronEvent) error {
	s, err := loadSettings()
	if err != nil {
		logf("warn", "quotes: maintain skipped, settings unreadable")
		return nil
	}
	zone, at, start := siteZone(), now(), time.Now()
	business := siteTitle()
	runExpiry(business, zone, at, start)
	runFollowups(s, business, zone, at, start)
	runReviews(s, business, at, start)
	if datesOn(s) {
		if resourcesStale(at) {
			if err := refreshResources(s); err != nil {
				logf("warn", "quotes: resources not refreshed")
			}
		}
		runHolds(s, business, zone, at, start)
	}
	return nil
}

func overBudget(start time.Time) bool { return time.Since(start) > maintainBudget }

// runExpiry expires the quotes that ran out and tells their customers.
func runExpiry(business, zone string, at, start time.Time) {
	var due []dueQuote
	if err := dbJSON(dueExpirySQL, &due, zone, at); err != nil {
		logf("warn", "quotes: expiry list unreadable")
		return
	}
	for _, d := range due {
		if overBudget(start) {
			return
		}
		n, err := dbExecN(expireSQL, d.RequestID, d.QuoteID, d.Version, at)
		if err != nil {
			logf("warn", "quotes: quote not expired")
			continue
		}
		if n != 1 || d.Email == "" {
			continue
		}
		subject, text, htmlBody := expiredMail(d.Ref, d.Name, d.ValidUntil, business)
		if err := sendQuoteMail(d.Email, subject, text, htmlBody); err != nil {
			logf("warn", "quotes: expired mail not sent: %s", mailErrorText(err))
		}
	}
}

// runFollowups sends the reminders that are due.
func runFollowups(s settings, business, zone string, at, start time.Time) {
	if len(s.FollowUpDays) == 0 {
		return
	}
	days, err := json.Marshal(s.FollowUpDays)
	if err != nil {
		return
	}
	var due []dueQuote
	if err := dbJSON(dueFollowupsSQL, &due, string(days), at, zone); err != nil {
		logf("warn", "quotes: follow-up list unreadable")
		return
	}
	for _, d := range due {
		if overBudget(start) {
			return
		}
		n, err := dbExecN(claimFollowupSQL, d.QuoteID, d.Version, d.Day, at)
		if err != nil {
			logf("warn", "quotes: follow-up not claimed")
			continue
		}
		if n != 1 {
			continue
		}
		sentOn := d.MailedAt
		if mailed, err := time.Parse(time.RFC3339Nano, d.MailedAt); err == nil {
			sentOn = siteDateAt(mailed, zone)
		}
		subject, text, htmlBody := followupMail(d.Ref, d.Name, sentOn, d.ValidUntil, business)
		if err := sendQuoteMail(d.Email, subject, text, htmlBody); err != nil {
			logf("warn", "quotes: follow-up mail not sent: %s", mailErrorText(err))
		}
	}
}

// runReviews sends the review mails that are due, one per finished job. The
// mail is claimed before it is sent. A mail the host refuses as unavailable or
// rate limited releases its claim and is retried by the next run (the 7-day
// window bounds it); any other failure keeps the claim and is not retried.
func runReviews(s settings, business string, at, start time.Time) {
	if !s.ReviewRequest || s.ReviewLink == "" {
		return
	}
	origin := siteOrigin()
	if origin == "" {
		logf("warn", "quotes: review mails skipped, the site address is unknown")
		return
	}
	var due []dueQuote
	if err := dbJSON(dueReviewsSQL, &due, at.Add(-reviewWindow)); err != nil {
		logf("warn", "quotes: review list unreadable")
		return
	}
	for _, d := range due {
		if overBudget(start) {
			return
		}
		tok := newToken()
		n, err := dbExecN(claimReviewSQL, d.RequestID, hashToken(tok), at)
		if err != nil {
			logf("warn", "quotes: review mail not claimed")
			continue
		}
		if n != 1 {
			continue
		}
		optout := origin + optoutPath + "?t=" + tok
		subject, text, htmlBody := reviewMail(d.Name, business, s.ReviewLink, optout)
		if err := sendMail(d.Email, subject, text, htmlBody, optout+"&h="+optOutHeaderMark); err != nil {
			logf("warn", "quotes: review mail not sent: %s", mailErrorText(err))
			if mailRetryable(err) {
				if err := dbExec(releaseReviewSQL, d.RequestID); err != nil {
					logf("warn", "quotes: review claim not released")
				}
			}
		}
	}
}
