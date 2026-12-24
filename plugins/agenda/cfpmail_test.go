package main

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const mailSettings = `{"time_zone":"UTC","cfp_opens_at":"2027-02-01T09:00","cfp_closes_at":"2027-03-14T23:59","site_url":"https://example.org","sender_name":"The Team"}`

const mailRows = `[{"id":1,"mail":"proposal-received","proposal_id":7,"title":"Secret Title","email":"ada@example.org","name":"Ada Example"},
{"id":2,"mail":"proposal-edited","proposal_id":8,"title":"Other","email":"bob@example.org","name":"Bob Example"}]`

// mailHost fakes the host for the mail cron and records what it was asked.
type mailHost struct {
	settings string
	rows     string
	claim    string // reply to the claim statement
	sendErr  error
	sent     []sdk.MailSendArgs
	execs    []storeCall
	queries  []string
	fns      []string
}

func (h *mailHost) install(t *testing.T) {
	t.Helper()
	fixedClock(t, time.Date(2027, 2, 10, 6, 30, 0, 0, time.UTC))
	callHost = func(fn string, args, out any) error {
		h.fns = append(h.fns, fn)
		switch fn {
		case "settings.get":
			return jsonInto(h.settings, out)
		case "entities.get":
			return errors.New("not found")
		case "db.query":
			q := args.(map[string]any)["sql"].(string)
			h.queries = append(h.queries, q)
			if strings.Contains(q, "jsonb_agg") {
				return fakeCell(out, h.rows)
			}
			return fakeCell(out, h.claim)
		case "db.exec":
			a := args.(map[string]any)
			h.execs = append(h.execs, storeCall{a["sql"].(string), a["args"].([]any)})
			return nil
		case "mail.send":
			h.sent = append(h.sent, args.(sdk.MailSendArgs))
			return h.sendErr
		}
		t.Fatalf("unexpected host call %q", fn)
		return nil
	}
}

func newMailHost(t *testing.T) *mailHost {
	h := &mailHost{settings: mailSettings, rows: mailRows, claim: "true"}
	h.install(t)
	return h
}

var linkRe = regexp.MustCompile(`https://example\.org/cfp-edit\?token=([0-9a-f]{64})`)

func TestMailSendsOnceWithHashedToken(t *testing.T) {
	h := newMailHost(t)
	sendOutbox(clock().Add(time.Minute))
	if len(h.sent) != 2 {
		t.Fatalf("sent %d mails", len(h.sent))
	}
	for i, m := range h.sent {
		if !m.Private || len(m.To) != 1 {
			t.Errorf("mail %d = %+v", i, m)
		}
		if strings.Contains(m.Subject, "Ada") || strings.Contains(m.Subject, "Secret") || strings.Contains(m.Subject, "Bob") {
			t.Errorf("personal data in subject %q", m.Subject)
		}
		tok := linkRe.FindStringSubmatch(m.Text)
		if tok == nil {
			t.Fatalf("mail %d has no edit link:\n%s", i, m.Text)
		}
		ins := h.execs[i]
		if !strings.Contains(ins.sql, "INSERT INTO tokens") || ins.args[0] != tokenHashHex(tok[1]) || ins.args[1] != int64(7+i) {
			t.Errorf("token insert %d = %+v", i, ins)
		}
		for _, c := range h.execs {
			for _, a := range c.args {
				if a == tok[1] {
					t.Error("raw token reached the database")
				}
			}
		}
	}
	if h.sent[0].To[0] != "ada@example.org" || h.sent[0].Subject != "We have your proposal" ||
		!strings.Contains(h.sent[0].Text, "Edit it until 14 March: https://example.org/cfp-edit?token=") || !strings.HasSuffix(h.sent[0].Text, "The Team\n") {
		t.Errorf("receipt = %+v", h.sent[0])
	}
	if h.sent[1].Subject != "Your proposal was updated" || !strings.Contains(h.sent[1].Text, "Edit it again until 14 March") {
		t.Errorf("edit mail = %+v", h.sent[1])
	}
	if h.execs[0].args[2] != "2027-03-14T23:59:00Z" {
		t.Errorf("token expiry = %v", h.execs[0].args[2])
	}
}

func TestMailSendFailureReleasesRow(t *testing.T) {
	h := newMailHost(t)
	h.sendErr = errors.New("smtp: ada@example.org refused")
	sendOutbox(clock().Add(time.Minute))
	if len(h.sent) != 2 { // one attempt per row, no retry in the same run
		t.Errorf("sent = %d", len(h.sent))
	}
	var released int
	for _, c := range h.execs {
		if strings.Contains(c.sql, "sent_at = NULL, tries = tries + 1") {
			released++
			if c.args[1] != "send failed" {
				t.Errorf("recorded reason %v", c.args[1])
			}
		}
	}
	if released != 2 {
		t.Errorf("released = %d", released)
	}
}

func TestMailRateLimitedStopsBatchWithoutTry(t *testing.T) {
	h := newMailHost(t)
	h.sendErr = &sdk.HostError{Code: sdk.ErrRateLimited, Message: "slow down"}
	sendOutbox(clock().Add(time.Minute))
	if len(h.sent) != 1 {
		t.Errorf("sent = %d, want the batch to stop after the first", len(h.sent))
	}
	var requeued int
	for _, c := range h.execs {
		if strings.Contains(c.sql, "tries") {
			t.Errorf("a try was counted: %s", c.sql)
		}
		if strings.Contains(c.sql, "SET sent_at = NULL WHERE id") {
			requeued++
		}
	}
	if requeued != 1 {
		t.Errorf("requeued = %d", requeued)
	}
}

func TestMailClaimLostSendsNothing(t *testing.T) {
	h := newMailHost(t)
	h.claim = "false"
	sendOutbox(clock().Add(time.Minute))
	if len(h.sent) != 0 || len(h.execs) != 0 {
		t.Errorf("sent %d, execs %d", len(h.sent), len(h.execs))
	}
}

func TestMailWithoutOriginHasNoLinkNorToken(t *testing.T) {
	h := newMailHost(t)
	h.settings = strings.Replace(mailSettings, `"site_url":"https://example.org",`, "", 1)
	h.install(t)
	sendOutbox(clock().Add(time.Minute))
	if len(h.sent) != 2 || strings.Contains(h.sent[0].Text, "http") || len(h.execs) != 0 {
		t.Errorf("sent %+v, execs %d", h.sent, len(h.execs))
	}
}

func TestMailAfterCloseHasNoLink(t *testing.T) {
	h := newMailHost(t)
	fixedClock(t, time.Date(2027, 3, 20, 0, 0, 0, 0, time.UTC))
	sendOutbox(clock().Add(time.Minute))
	if len(h.sent) != 2 || strings.Contains(h.sent[0].Text, "http") || len(h.execs) != 0 {
		t.Errorf("sent %d, execs %d", len(h.sent), len(h.execs))
	}
}

func TestMailBudgetStops(t *testing.T) {
	h := newMailHost(t)
	sendOutbox(clock().Add(-time.Second))
	if len(h.sent) != 0 {
		t.Errorf("sent %d after the deadline", len(h.sent))
	}
}

func TestMailSettingsUnreadDoesNothing(t *testing.T) {
	h := newMailHost(t)
	callHost = func(fn string, _, _ any) error {
		h.fns = append(h.fns, fn)
		return errors.New("down")
	}
	sendOutbox(clock().Add(time.Minute))
	if len(h.fns) != 1 || h.fns[0] != "settings.get" {
		t.Errorf("host calls = %v", h.fns)
	}
}

func TestMailCronRegistered(t *testing.T) {
	h := newMailHost(t)
	h.rows = "[]"
	fire(t, "on_cron_mail", sdk.CronEvent{})
	if len(h.queries) != 1 || len(h.sent) != 0 {
		t.Errorf("queries %d, sent %d", len(h.queries), len(h.sent))
	}
}
