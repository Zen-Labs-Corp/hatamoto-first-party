package main

import (
	"time"

	"hatamoto.dev/sdk"
)

// Bounds of one expiry run. The cron default timeout is 10 s.
const (
	expiryBudget = 7 * time.Second
	sessionBatch = 2000
	closeBatch   = 50
)

// Statements of the expiry job, one per call.
const (
	sqlPurgeFails      = `DELETE FROM cg_door_fails WHERE window_start < now() - interval '24 hours'`
	sqlPurgeFindLimits = `DELETE FROM cg_find_limits WHERE sent_at < now() - interval '1 hour'`
	sqlPurgeMailLog    = `DELETE FROM cg_mail_log WHERE sent_at < now() - interval '90 days'`

	// sqlPurgeSessionsBatch deletes up to $1 sessions that expired or belong to a closed gallery.
	sqlPurgeSessionsBatch = `DELETE FROM cg_sessions WHERE id IN (SELECT s.id FROM cg_sessions s
  LEFT JOIN cg_galleries g ON g.id = s.gallery_id
  WHERE s.expires_at < now() OR g.closed_at IS NOT NULL ORDER BY s.id LIMIT $1::int)`

	// sqlCloseDue closes up to $3 galleries whose closing date is before $1 (today, UTC), stamps them $2, ends
	// their sessions and answers the closed rows as JSON (invited = the client got the invite).
	sqlCloseDue = `WITH c AS (UPDATE cg_galleries SET closed_at = $2::timestamptz, updated_at = $2::timestamptz
  WHERE id IN (SELECT id FROM cg_galleries WHERE closed_at IS NULL AND closes_on < $1::date ORDER BY id LIMIT $3::int)
  RETURNING id, title, client_email, invited_at, closes_on),
d AS (DELETE FROM cg_sessions WHERE gallery_id IN (SELECT id FROM c))
SELECT COALESCE(jsonb_agg(jsonb_build_object('id', c.id, 'title', c.title, 'client_email', c.client_email,
  'invited', c.invited_at IS NOT NULL, 'closes_on', to_char(c.closes_on, 'YYYY-MM-DD'))), '[]'::jsonb) FROM c`
)

// expiryJob is the hourly job: purge, close at the date, closed mail and reminders.
// It stops at its time budget and never returns an error.
func expiryJob(sdk.CronEvent) error {
	deadline := now().Add(expiryBudget)
	over := func() bool { return !now().Before(deadline) }
	purgeExpired()
	purgeSessions(over)
	closeDue(over)
	sendReminders(over)
	return nil
}

// purgeExpired deletes old lockout counters, find limits and mail log rows.
// Each statement is idempotent; one failing does not stop the others.
func purgeExpired() {
	for _, step := range []struct{ name, sql string }{
		{"door_fails", sqlPurgeFails}, {"find_limits", sqlPurgeFindLimits}, {"mail_log", sqlPurgeMailLog},
	} {
		if err := dbExec(step.sql); err != nil {
			warnLog("expiry "+step.name+" failed", err)
		}
	}
}

// purgeSessions deletes expired sessions and those of closed galleries in batches until a batch is not full or the budget is gone.
func purgeSessions(over func() bool) {
	for !over() {
		n, err := dbExecN(sqlPurgeSessionsBatch, sessionBatch)
		if err != nil {
			warnLog("expiry sessions failed", err)
			return
		}
		if n < sessionBatch {
			return
		}
	}
}

// closedGallery is a gallery closeDue just closed.
type closedGallery struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	ClientEmail string `json:"client_email"`
	Invited     bool   `json:"invited"`
	ClosesOn    string `json:"closes_on"`
}

// closedText is the mail the client gets when the gallery closes.
func closedText(g closedGallery, site, ownerEmail string) string {
	owner := "the owner"
	if ownerEmail != "" {
		owner = ownerEmail
	}
	return "The gallery " + g.Title + " closed on " + longDate(&g.ClosesOn) + ". Write to " + owner + " if you need more time.\n" + mailFooter(site, ownerEmail)
}

// closeDue closes the galleries past their closing date in batches and mails the invited clients.
// The closing itself is done in the statement; mails stop when the budget is gone or the host refuses mail.
func closeDue(over func() bool) {
	var site, owner string
	loaded, mailing := false, true
	for !over() {
		var rows []closedGallery
		if err := dbJSON(sqlCloseDue, &rows, today(), now().UTC().Format(time.RFC3339), closeBatch); err != nil {
			warnLog("expiry close failed", err)
			return
		}
		for _, g := range rows {
			if !mailing || over() {
				mailing = false
				break
			}
			if !g.Invited || !looksLikeEmail(g.ClientEmail) {
				continue
			}
			if !loaded {
				site, owner, loaded = siteTitle(), loadSettings().OwnerEmail, true
			}
			switch code := serviceMail(g.ClientEmail, mailSubject("Your gallery has closed: ", g.Title, ""), closedText(g, site, owner), nil); code {
			case "":
				logMail(g.ID, 0, mailKindClosed, g.ClientEmail)
			case sdk.ErrRateLimited, sdk.ErrUnavailable:
				mailing = false
			}
		}
		if len(rows) < closeBatch {
			return
		}
	}
}
