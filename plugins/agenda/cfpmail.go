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
	ID          int64  `json:"id"`
	Mail        string `json:"mail"`
	ProposalID  int64  `json:"proposal_id"`
	Title       string `json:"title"`
	Email       string `json:"email"`
	Name        string `json:"name"`
	Ref         string `json:"ref"`
	Format      string `json:"format"`
	Track       string `json:"track"`
	Status      string `json:"status"`
	Outcome     string `json:"outcome"`      // the proposal's current decision, "" = none
	Answer      string `json:"answer"`       // the speaker's answer, "" = none
	DecisionRef string `json:"decision_ref"` // ref a decision mail has while its decision is current
}

// pendingMailSQL lists the rows to send, receipts last: a flood of new
// proposals must not hold back decisions, answers, reminders or edit notices.
// $1 max tries, $2 batch size, $3 whether a site origin is known: without one
// the mails with an answer link wait.
const pendingMailSQL = `SELECT COALESCE(jsonb_agg(to_jsonb(x)), '[]'::jsonb) FROM (
  SELECT o.id, o.mail, o.proposal_id, p.title, COALESCE(s.email, '') AS email, COALESCE(s.name, '') AS name,
    o.ref, p.format, p.track, p.status, COALESCE(d.outcome, '') AS outcome, COALESCE(d.answer, '') AS answer,
    COALESCE(to_char(d.decided_at AT TIME ZONE 'UTC', ` + refFmt + `), '') AS decision_ref
  FROM outbox o JOIN proposals p ON p.id = o.proposal_id
  LEFT JOIN speakers_map s ON s.id = p.speaker_id LEFT JOIN decisions d ON d.proposal_id = p.id
  WHERE o.sent_at IS NULL AND o.tries < $1::int
    AND o.mail IN ('proposal-received', 'proposal-edited', 'decision-accepted', 'decision-waitlisted', 'decision-declined', 'answer-reminder', 'answer-received')
    AND (s.email IS NOT NULL OR o.mail = 'answer-received')
    AND ($3::bool OR o.mail NOT IN ('decision-accepted', 'answer-reminder'))
  ORDER BY (o.mail = 'proposal-received'), o.id LIMIT $2::int) x`

// answerTokenSQL sets the answer deadline when it is not set yet and stores a
// hashed answer token that stops working at local midnight after it. It gives
// the deadline back, null when the proposal is no longer accepted.
// $1 token hash as hex, $2 proposal id, $3 deadline to use when none is set, $4 zone name.
const answerTokenSQL = `WITH u AS (UPDATE proposals SET answer_by = COALESCE(answer_by, $3::date) WHERE id = $2 AND status = 'accepted' RETURNING answer_by),
t AS (INSERT INTO tokens (hash, proposal_id, purpose, expires_at)
  SELECT decode($1, 'hex'), $2, 'answer', ((answer_by + 1)::timestamp AT TIME ZONE $4::text) FROM u RETURNING 1)
SELECT to_jsonb((SELECT answer_by FROM u))`

// pathCFPConfirm is the page where a speaker answers an acceptance.
const pathCFPConfirm = "/cfp-confirm"

// stale reports whether a queued decision or reminder mail no longer matches
// the proposal: it was decided again, or answered, since the row was queued.
func stale(r outboxRow) bool {
	switch r.Mail {
	case "decision-accepted", "decision-waitlisted", "decision-declined":
		return r.Outcome != strings.TrimPrefix(r.Mail, "decision-") || r.Ref != r.DecisionRef
	case "answer-reminder":
		return r.Status != "accepted" || r.Answer != "" || !strings.HasPrefix(r.Ref, r.DecisionRef+":")
	}
	return false
}

// linkMail reports whether the mail carries an answer link.
func linkMail(mail string) bool { return mail == "decision-accepted" || mail == "answer-reminder" }

// claimMailSQL marks a row as sent before it is sent: of two overlapping
// runs only one claims it, so a mail goes out at most once.
const claimMailSQL = `WITH c AS (UPDATE outbox SET sent_at = $2::timestamptz WHERE id = $1 AND sent_at IS NULL RETURNING id)
SELECT to_jsonb(EXISTS (SELECT 1 FROM c))`

// sendOutbox sends the queued mails until the batch is done
// or the deadline passes. Each mail with a link carries a fresh edit or answer
// token, minted here and stored only as a hash. A failed send releases the row for the next run; a rate_limited one also
// stops the batch and costs no try.
func sendOutbox(deadline time.Time) {
	s := loadSettings()
	if s.unread {
		return
	}
	origin := siteOrigin(s)
	var rows []outboxRow
	if err := dbJSON(pendingMailSQL, &rows, mailMaxTries, mailBatch, origin != ""); err != nil || len(rows) == 0 {
		return
	}
	for _, row := range rows {
		now := clock()
		if now.After(deadline) {
			return
		}
		if linkMail(row.Mail) && origin == "" {
			continue
		}
		var claimed bool
		if err := dbJSON(claimMailSQL, &claimed, row.ID, stamp(now)); err != nil || !claimed {
			continue
		}
		if stale(row) || (row.Mail == "answer-received" && s.NotifyEmail == "") {
			dropMail(row.ID)
			continue
		}
		var subject, text string
		to := row.Email
		switch {
		case linkMail(row.Mail):
			link, by, err := answerLink(row, s, origin, now)
			if err != nil {
				releaseMail(row.ID, "token failed")
				continue
			}
			if link == "" {
				dropMail(row.ID)
				continue
			}
			subject, text = decisionText(row.Mail, s, mailVars{Name: row.Name, Title: row.Title, Link: link, AnswerBy: by, Format: row.Format, Track: row.Track})
		case row.Mail == "answer-received":
			to = s.NotifyEmail
			subject, text = noticeText(row.Ref, mailVars{Name: row.Name, Title: row.Title})
		case strings.HasPrefix(row.Mail, "decision-"):
			subject, text = decisionText(row.Mail, s, mailVars{Name: row.Name, Title: row.Title, Format: row.Format, Track: row.Track})
		default:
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
			subject, text = mailText(row, s, link)
		}
		args := sdk.MailSendArgs{To: []string{to}, Subject: subject, Text: text, Private: true}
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

// answerLink mints the answer token of a decision or reminder mail and returns
// the link and the answer deadline as a label. The link is empty when the
// proposal is no longer accepted.
func answerLink(row outboxRow, s settings, origin string, now time.Time) (link, by string, err error) {
	tok, err := newEditToken()
	if err != nil {
		return "", "", err
	}
	loc := s.location()
	def := now.In(loc).AddDate(0, 0, s.AnswerDays).Format(time.DateOnly)
	var deadline *string
	if err := dbJSON(answerTokenSQL, &deadline, tokenHashHex(tok), row.ProposalID, def, loc.String()); err != nil {
		return "", "", err
	}
	if deadline == nil {
		return "", "", nil
	}
	d, err := time.Parse(time.DateOnly, *deadline)
	if err != nil {
		return "", "", err
	}
	return origin + pathCFPConfirm + "?token=" + tok, d.Format("2 January"), nil
}

// dropMail removes a claimed row that must not be sent: a decision that was
// changed or answered since, or a notice nobody receives.
func dropMail(id int64) {
	_ = dbExec(`DELETE FROM outbox WHERE id = $1`, id)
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
