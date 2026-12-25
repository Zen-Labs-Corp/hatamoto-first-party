package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// tidyHost fakes the host for the tidy cron and records the statements.
type tidyHost struct {
	settings string
	lastDay  string // cell of the max(day) query
	dayErr   error
	execs    []storeCall
	fns      []string
}

func (h *tidyHost) install() {
	callHost = func(fn string, args, out any) error {
		h.fns = append(h.fns, fn)
		switch fn {
		case "settings.get":
			return jsonInto(h.settings, out)
		case "db.query":
			if h.dayErr != nil {
				return h.dayErr
			}
			return fakeCell(out, h.lastDay)
		case "db.exec":
			a := args.(map[string]any)
			h.execs = append(h.execs, storeCall{a["sql"].(string), a["args"].([]any)})
			return nil
		}
		return errors.New("unexpected " + fn)
	}
}

func (h *tidyHost) ran(part string) bool {
	for _, c := range h.execs {
		if strings.Contains(c.sql, part) {
			return true
		}
	}
	return false
}

const tidySettings = `{"time_zone":"Europe/London","retention_months":6}`

func runTidy(t *testing.T, h *tidyHost, at string) {
	t.Helper()
	h.install()
	now, err := time.Parse(time.RFC3339, at)
	if err != nil {
		t.Fatal(err)
	}
	fixedClock(t, now)
	tidy(now)
}

func TestTidyRetentionBoundaryInZone(t *testing.T) {
	// Last agenda day 2027-06-03: the base is 2027-06-04 00:00 London (BST, 23:00Z the day before).
	before := &tidyHost{settings: tidySettings, lastDay: `"2027-06-03"`}
	runTidy(t, before, "2027-12-03T22:59:00Z")
	if before.ran("DELETE FROM proposals") {
		t.Error("proposals deleted before the retention is over")
	}
	// 2027-12-04 00:00 London is GMT, so 00:00Z.
	after := &tidyHost{settings: tidySettings, lastDay: `"2027-06-03"`}
	runTidy(t, after, "2027-12-04T00:00:00Z")
	if !after.ran("DELETE FROM proposals WHERE status IN ('declined', 'withdrawn')") {
		t.Error("proposals not deleted once the retention is over")
	}
}

func TestTidyDeletesOnlyDeclinedAndWithdrawn(t *testing.T) {
	h := &tidyHost{settings: tidySettings, lastDay: `"2020-01-01"`}
	runTidy(t, h, "2027-01-01T00:00:00Z")
	for _, c := range h.execs {
		if strings.Contains(c.sql, "FROM proposals WHERE") {
			for _, kept := range []string{"submitted", "accepted", "waitlisted", "confirmed", "cancelled"} {
				if strings.Contains(c.sql, kept) {
					t.Errorf("statement names %s", kept)
				}
			}
		}
		if strings.Contains(strings.ToLower(c.sql), "now()") {
			t.Errorf("SQL now() in %s", c.sql)
		}
	}
}

func TestTidyBaseFallsBackToClose(t *testing.T) {
	h := &tidyHost{settings: `{"time_zone":"UTC","retention_months":6,"cfp_closes_at":"2027-03-14T23:59"}`, lastDay: `null`}
	runTidy(t, h, "2027-09-14T23:58:00Z")
	if h.ran("DELETE FROM proposals") {
		t.Error("deleted before close + 6 months")
	}
	h = &tidyHost{settings: `{"time_zone":"UTC","retention_months":6,"cfp_closes_at":"2027-03-14T23:59"}`, lastDay: `null`}
	runTidy(t, h, "2027-09-14T23:59:00Z")
	if !h.ran("DELETE FROM proposals") {
		t.Error("not deleted at close + 6 months")
	}
}

func TestTidyNoDateDeletesNoProposals(t *testing.T) {
	h := &tidyHost{settings: tidySettings, lastDay: `null`}
	runTidy(t, h, "2040-01-01T00:00:00Z")
	if h.ran("DELETE FROM proposals") {
		t.Error("proposals deleted without a base date")
	}
	for _, part := range []string{"DELETE FROM speakers_map", "DELETE FROM tokens", "DELETE FROM meta", "DELETE FROM outbox"} {
		if !h.ran(part) {
			t.Errorf("step %q did not run", part)
		}
	}
}

func TestTidySettingsUnreadDeletesNoPersonalData(t *testing.T) {
	h := &tidyHost{}
	callHost = func(fn string, args, out any) error {
		h.fns = append(h.fns, fn)
		if fn == "db.exec" {
			a := args.(map[string]any)
			h.execs = append(h.execs, storeCall{a["sql"].(string), nil})
			return nil
		}
		return errors.New("down")
	}
	fixedClock(t, time.Date(2040, 1, 1, 0, 0, 0, 0, time.UTC))
	tidy(clock())
	if h.ran("DELETE FROM proposals") || h.ran("DELETE FROM speakers_map") {
		t.Error("deleted proposals or speakers with unreadable settings")
	}
	if !h.ran("DELETE FROM tokens") {
		t.Error("expired tokens not removed")
	}
}

func TestTidyFailingStepDoesNotStopTheRest(t *testing.T) {
	h := &tidyHost{settings: tidySettings, dayErr: errors.New("down")}
	runTidy(t, h, "2040-01-01T00:00:00Z")
	if h.ran("DELETE FROM proposals") || !h.ran("INSERT INTO outbox") || !h.ran("DELETE FROM tokens") || !h.ran("DELETE FROM meta") {
		t.Errorf("statements = %v", h.execs)
	}
}

func TestTidyKeepsTheSigningKeyAndScheduledSpeakers(t *testing.T) {
	h := &tidyHost{settings: tidySettings, lastDay: `null`}
	runTidy(t, h, "2040-01-01T00:00:00Z")
	for _, c := range h.execs {
		if strings.Contains(c.sql, "DELETE FROM meta") && !strings.Contains(c.sql, "expires_at IS NOT NULL") {
			t.Error("meta delete could remove the signing key")
		}
		if strings.Contains(c.sql, "DELETE FROM speakers_map") && !strings.Contains(c.sql, "entry_id IS NULL") {
			t.Error("speakers with an entry are deletable")
		}
	}
}

func TestTidyCronRegistered(t *testing.T) {
	h := &tidyHost{settings: tidySettings, lastDay: `null`}
	h.install()
	fixedClock(t, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	fire(t, "on_cron_tidy", struct{}{})
	if !h.ran("DELETE FROM tokens") {
		t.Error("cron did not run tidy")
	}
}

func TestTidyQueuesRemindersWithLocalDate(t *testing.T) {
	h := &tidyHost{settings: tidySettings, lastDay: `null`}
	// 23:30Z on 5 July is already 6 July in London (BST).
	runTidy(t, h, "2027-07-05T23:30:00Z")
	var got *storeCall
	for i, c := range h.execs {
		if strings.Contains(c.sql, "INSERT INTO outbox") {
			got = &h.execs[i]
		}
	}
	if got == nil {
		t.Fatal("no reminder statement")
	}
	if got.args[0] != "2027-07-05T23:30:00Z" || got.args[1] != "2027-07-06" {
		t.Errorf("args = %v", got.args)
	}
	for _, part := range []string{"':d2'", "':d7'", "ON CONFLICT DO NOTHING", "d.answer IS NULL", "interval '1 day'", "p.status = 'accepted'"} {
		if !strings.Contains(got.sql, part) {
			t.Errorf("sql lacks %q", part)
		}
	}
}

func TestTidyNoRemindersOnUnreadSettings(t *testing.T) {
	h := &tidyHost{}
	callHost = func(fn string, args, out any) error {
		if fn == "db.exec" {
			a := args.(map[string]any)
			h.execs = append(h.execs, storeCall{a["sql"].(string), nil})
			return nil
		}
		return errors.New("down")
	}
	fixedClock(t, time.Date(2040, 1, 1, 0, 0, 0, 0, time.UTC))
	tidy(clock())
	if h.ran("INSERT INTO outbox") {
		t.Error("reminders queued on unreadable settings")
	}
}

func TestTidyPurgeKeepsDecisionMails(t *testing.T) {
	h := &tidyHost{settings: tidySettings, lastDay: `null`}
	runTidy(t, h, "2040-01-01T00:00:00Z")
	var purge string
	for _, c := range h.execs {
		if strings.Contains(c.sql, "DELETE FROM outbox") {
			purge = c.sql
		}
	}
	for _, part := range []string{"'proposal-received'", "'proposal-edited'", "'answer-received'"} {
		if !strings.Contains(purge, part) {
			t.Errorf("purge does not cover %s: %s", part, purge)
		}
	}
	if strings.Contains(purge, "decision-") || strings.Contains(purge, "answer-reminder") {
		t.Errorf("purge touches decision keys: %s", purge)
	}
}
