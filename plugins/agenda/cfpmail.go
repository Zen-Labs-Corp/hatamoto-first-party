package main

import (
	"errors"
	"strings"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	mailBatch    = 20
	mailMaxTries = 5
	mailBudget   = 8 * time.Second
)

func init() {
	guest.OnCron("mail", func(sdk.CronEvent) error {
		sendOutbox(clock().Add(mailBudget))
		return nil
	})
}

// outboxRow is a queued mail with what its text needs.
type outboxRow struct {
	ID         int64  `json:"id"`
	Mail       string `json:"mail"`
	ProposalID int64  `json:"proposal_id"`
	Title      string `json:"title"`
	Email      string `json:"email"`
	Name       string `json:"name"`
}

const pendingMailSQL = `SELECT COALESCE(jsonb_agg(to_jsonb(x)), '[]'::jsonb) FROM (
  SELECT o.id, o.mail, o.proposal_id, p.title, s.email, COALESCE(s.name, '') AS name
  FROM outbox o JOIN proposals p ON p.id = o.proposal_id JOIN speakers_map s ON s.id = p.speaker_id
  WHERE o.sent_at IS NULL AND o.tries < $1::int AND o.mail IN ('proposal-received', 'proposal-edited') AND s.email IS NOT NULL
  ORDER BY o.id LIMIT $2::int) x`

// claimMailSQL marks a row as sent before it is sent: of two overlapping
// runs only one claims it, so a mail goes out at most once.
const claimMailSQL = `WITH c AS (UPDATE outbox SET sent_at = $2::timestamptz WHERE id = $1 AND sent_at IS NULL RETURNING id)
SELECT to_jsonb(EXISTS (SELECT 1 FROM c))`

// sendOutbox sends the queued receipt and edit mails until the batch is done
// or the deadline passes. Each mail carries a fresh edit link, minted here and
// stored only as a hash. A failed send releases the row for the next run; a rate_limited one also
// stops the batch and costs no try.
func sendOutbox(deadline time.Time) {
	s := loadSettings()
	if s.unread {
		return
	}
	var rows []outboxRow
	if err := dbJSON(pendingMailSQL, &rows, mailMaxTries, mailBatch); err != nil || len(rows) == 0 {
		return
	}
	origin := siteOrigin(s)
	for _, row := range rows {
		now := clock()
		if now.After(deadline) {
			return
		}
		var claimed bool
		if err := dbJSON(claimMailSQL, &claimed, row.ID, stamp(now)); err != nil || !claimed {
			continue
		}
		link := ""
		if origin != "" && s.cfpPhase(now) == phaseOpen {
			tok, err := newEditToken()
			if err == nil {
				err = dbExec(`INSERT INTO tokens (hash, proposal_id, purpose, expires_at) VALUES (decode($1, 'hex'), $2, 'edit', $3::timestamptz)`,
					tokenHashHex(tok), row.ProposalID, stamp(s.editExpiry(now)))
			}
			if err != nil {
				releaseMail(row.ID, "token failed")
				continue
			}
			link = origin + pathCFPEdit + "?token=" + tok
		}
		subject, text := mailText(row, s, link)
		args := sdk.MailSendArgs{To: []string{row.Email}, Subject: subject, Text: text, Private: true}
		if err := callHost(sdk.FnMailSend, args, nil); err != nil {
			var he *sdk.HostError
			if errors.As(err, &he) && he.Code == sdk.ErrRateLimited {
				// The host quota is gone: not this mail's fault, so no try
				// is counted and the rest waits for the next run.
				requeueMail(row.ID)
				return
			}
			releaseMail(row.ID, "send failed")
		}
	}
}

// releaseMail puts a claimed row back in the queue. The recorded reason is a
// fixed code, never host text.
func releaseMail(id int64, reason string) {
	_ = dbExec(`UPDATE outbox SET sent_at = NULL, tries = tries + 1, last_error = $2 WHERE id = $1`, id, reason)
}

// requeueMail puts a claimed row back in the queue without counting a try.
func requeueMail(id int64) {
	_ = dbExec(`UPDATE outbox SET sent_at = NULL WHERE id = $1`, id)
}

// mailText is the subject (no personal data) and body of a queued mail.
func mailText(row outboxRow, s settings, link string) (subject, text string) {
	var b strings.Builder
	b.WriteString("Hello " + singleLine(row.Name) + ",\n\n")
	again := ""
	if row.Mail == "proposal-edited" {
		subject = "Your proposal was updated"
		b.WriteString("Your changes to \"" + singleLine(row.Title) + "\" are saved.\n")
		again = " again"
	} else {
		subject = "We have your proposal"
		b.WriteString("We have your proposal \"" + singleLine(row.Title) + "\".\n")
	}
	if link != "" {
		b.WriteString("Edit it" + again)
		if until := s.closeLabel(); until != "" {
			b.WriteString(" until " + until)
		}
		b.WriteString(": " + link + "\n")
	}
	if s.SenderName != "" {
		b.WriteString("\n" + singleLine(s.SenderName) + "\n")
	}
	return subject, b.String()
}
