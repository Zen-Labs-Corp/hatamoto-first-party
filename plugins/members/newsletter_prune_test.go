package main

import (
	"slices"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// nlPrune is the newsletter tables the prune statements work on, in memory. It
// is replaced each time a prune model is installed.
var nlPrune *nlPruneModel

type nlSend struct {
	id      int64
	created time.Time
}

type nlHookEvent struct {
	provider, id string
	received     time.Time
}

type nlPruneModel struct {
	sends        []nlSend
	hookEvents   []nlHookEvent
	suppressions []string
}

// useNewsletterPrune registers the two newsletter deletes next to the scaffold
// ones (usePruneModel calls it). The handlers apply the cutoff and the batch
// size they are given, as the statements do.
func (h *fakeHost) useNewsletterPrune() {
	nlPrune = &nlPruneModel{}
	h.db[sqlPruneSends] = func(a []any) (string, int64, error) {
		cutoff, limit := argTime(a, 0), int(argInt(a, 1))
		var n int
		nlPrune.sends = slices.DeleteFunc(nlPrune.sends, func(s nlSend) bool {
			if n < limit && s.created.Before(cutoff) {
				n++
				return true
			}
			return false
		})
		return "null", int64(n), nil
	}
	h.db[sqlPruneHookEvents] = func(a []any) (string, int64, error) {
		cutoff, limit := argTime(a, 0), int(argInt(a, 1))
		var n int
		nlPrune.hookEvents = slices.DeleteFunc(nlPrune.hookEvents, func(e nlHookEvent) bool {
			if n < limit && e.received.Before(cutoff) {
				n++
				return true
			}
			return false
		})
		return "null", int64(n), nil
	}
}

func TestPruneNewsletter(t *testing.T) {
	site(t)
	nlPrune.sends = []nlSend{{1, monthsAgo(14)}, {2, monthsAgo(12)}, {3, monthsAgo(13).Add(-time.Hour)}}
	nlPrune.hookEvents = []nlHookEvent{
		{"postmark", "a", t0.Add(-31 * 24 * time.Hour)},
		{"postmark", "b", t0.Add(-29 * 24 * time.Hour)},
	}
	nlPrune.suppressions = []string{"hash-kept"}
	if err := onPrune(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if len(nlPrune.sends) != 1 || nlPrune.sends[0].id != 2 {
		t.Errorf("sends left %+v", nlPrune.sends)
	}
	if len(nlPrune.hookEvents) != 1 || nlPrune.hookEvents[0].id != "b" {
		t.Errorf("webhook events left %+v", nlPrune.hookEvents)
	}
	if len(nlPrune.suppressions) != 1 {
		t.Errorf("suppressions %v", nlPrune.suppressions)
	}
}

// TestPruneNewsletterFailsOpen: a failing newsletter delete is logged and the
// run still ends without an error.
func TestPruneNewsletterFailsOpen(t *testing.T) {
	h, _ := site(t)
	h.db[sqlPruneSends] = func([]any) (string, int64, error) {
		return "", 0, &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	}
	if err := onPrune(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	var logged bool
	for _, l := range h.logs {
		logged = logged || l == "prune: sends unavailable"
	}
	if !logged {
		t.Errorf("logs %v", h.logs)
	}
}

// TestErasureRemovesSends: deleting a member (the prune does it, and nothing
// else does) takes its sends and welcome with it; the old send log is pruned
// by age. Real Postgres; skipped when MEMBERS_TEST_DATABASE_URL is unset.
func TestErasureRemovesSends(t *testing.T) {
	e := openPG(t)
	e.settings = `{}`
	seed(t, e, `INSERT INTO members (email, status, added_by) VALUES ('a@example.com', 'unsubscribed', 'form'), ('b@example.com', 'active', 'form')`)
	seed(t, e, `INSERT INTO issues (entity_id, subject, audience, mode, state, provider) VALUES ('e1', 'Hello', '{"kind":"everyone"}', 'now', 'done', 'site')`)
	seed(t, e, `INSERT INTO sends (issue_id, member_id, code, variant, state, created_at) SELECT (SELECT id FROM issues), id, md5(email) || md5(email || 'x'), 'full', 'sent', now() FROM members`)
	seed(t, e, `INSERT INTO welcomes (member_id, code, state) SELECT id, md5(email) || md5(email || 'w'), 'sent' FROM members`)
	seed(t, e, `INSERT INTO suppressions (hash, reason) VALUES (repeat('a', 64), 'bounce')`)
	seed(t, e, `DELETE FROM members WHERE email = 'a@example.com'`)
	if n := count(t, e, `SELECT count(*) FROM sends`); n != 1 {
		t.Errorf("%d sends after the erasure, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM welcomes`); n != 1 {
		t.Errorf("%d welcomes after the erasure, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM suppressions`); n != 1 {
		t.Errorf("suppressions %d", n)
	}

	// The prune drops the 14-month-old send and keeps the 12-month-old one.
	seed(t, e, `UPDATE sends SET created_at = now() - interval '14 months'`)
	seed(t, e, `INSERT INTO members (email, status, added_by) VALUES ('c@example.com', 'active', 'form')`)
	seed(t, e, `INSERT INTO sends (issue_id, member_id, code, variant, state, created_at) SELECT (SELECT id FROM issues), id, md5(email) || md5(email || 'y'), 'full', 'sent', now() - interval '12 months' FROM members WHERE email = 'c@example.com'`)
	seed(t, e, `INSERT INTO webhook_events (provider, event_id, received_at) VALUES ('postmark', 'old', now() - interval '31 days'), ('postmark', 'new', now())`)
	if err := onPrune(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM sends`); n != 1 {
		t.Errorf("%d sends after the prune, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM webhook_events`); n != 1 {
		t.Errorf("%d webhook events after the prune, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM suppressions`); n != 1 {
		t.Errorf("the prune removed a suppression")
	}
}
