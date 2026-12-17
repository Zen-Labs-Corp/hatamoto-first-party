package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const reminderRows = `[{"id":7,"ends_at":"2027-01-08T12:00:00Z","plan":"Front <b>","entry":"Cafe & Co","email":"jo@shop.example.org"},
 {"id":8,"ends_at":"2027-01-08T13:00:00Z","plan":"Front","entry":"Bar","email":"al@shop.example.org"},
 {"id":9,"ends_at":"2027-01-08T14:00:00Z","plan":"Front","entry":"Gone","email":""}]`

func cronHost(t *testing.T) *mailHost {
	h := newMailHost(t)
	h.settings = `{"reminder_days":10,"alerts_path":"/account"}`
	h.entities = func(fn string, args map[string]any) (string, error) {
		return `{"id":"p0","url":"https://shop.example/account"}`, nil
	}
	h.answer = func(c call) (string, error) {
		if c.sql == remindSQL {
			return reminderRows, nil
		}
		return "null", nil
	}
	return h
}

func TestPlacementCronUsesTheGoClock(t *testing.T) {
	h := cronHost(t)
	if err := onPlacements(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	want := map[string][]any{
		expireHoldsSQL:      {stamp(now())},
		endPlacementsSQL:    {stamp(now())},
		remindSQL:           {stamp(now()), 10, remindersPerRun},
		deleteEventsSQL:     {stamp(now()), stripeEventsDays},
		deletePlacementsSQL: {stamp(now()), placementKeepYears},
		ledgerExpireSQL:     {stamp(now())},
		ledgerPurgeSQL:      {stamp(now()), placementKeepYears},
		ledgerApplySQL:      {stamp(now())},
		ledgerUnfeatureSQL:  {stamp(now())},
	}
	seen := 0
	for _, c := range h.dbCalls() {
		assertGuardWords(t, c.sql)
		if strings.Contains(strings.ToLower(c.sql), "now()") {
			t.Errorf("cron SQL reads the database clock: %.60q", c.sql)
		}
		args, ok := want[c.sql]
		if !ok {
			t.Errorf("unexpected statement %.60q", c.sql)
			continue
		}
		seen++
		if len(c.args) != len(args) {
			t.Errorf("args %v, want %v", c.args, args)
			continue
		}
		for i := range args {
			if c.args[i] != args[i] && !(i > 0 && toInt(c.args[i]) == toInt(args[i])) {
				t.Errorf("arg %d = %v, want %v", i, c.args[i], args[i])
			}
		}
	}
	if seen != len(want) {
		t.Errorf("ran %d statements, want %d", seen, len(want))
	}
}

func toInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return -1
}

func TestPlacementCronMailsEachReminderOnce(t *testing.T) {
	h := cronHost(t)
	if err := onPlacements(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if len(h.sent) != 2 || h.sent[0].To != "jo@shop.example.org" || h.sent[1].To != "al@shop.example.org" {
		t.Fatalf("mails = %+v", h.sent)
	}
	m := h.sent[0]
	if m.Subject != "Your featured spot ends on 8 January" || !strings.Contains(m.Text, "does not renew by itself") ||
		strings.Contains(m.HTML, "<b>") || !strings.Contains(m.HTML, "Cafe &amp; Co") || !strings.Contains(m.Text, "https://shop.example/") {
		t.Errorf("mail = %+v", m)
	}
}

func TestPlacementCronMailErrorDoesNotStopTheRest(t *testing.T) {
	h := cronHost(t)
	h.sendErr = func(n int) error {
		if n == 1 {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "jo@shop.example.org down"}
		}
		return nil
	}
	if err := onPlacements(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if len(h.sent) != 2 {
		t.Errorf("sent %d, want both tried", len(h.sent))
	}
	if len(planSQLCalls(h.fakeHost, "DELETE FROM lst_placements")) != 1 {
		t.Error("retention did not run after the mail error")
	}
	for _, l := range h.logs {
		if strings.Contains(l, "@") {
			t.Errorf("log holds an address: %q", l)
		}
	}
}

func TestPlacementCronStepFailureIsLoggedByNumber(t *testing.T) {
	h := cronHost(t)
	base := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == endPlacementsSQL {
			return "", errors.New("boom")
		}
		return base(c)
	}
	if err := onPlacements(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, l := range h.logs {
		found = found || strings.Contains(l, "step failed: 2")
	}
	if !found || len(h.sent) != 2 {
		t.Errorf("logs %v sent %d", h.logs, len(h.sent))
	}
}

func TestPlacementCronDropsTheCacheWhenRowsChange(t *testing.T) {
	h := cronHost(t)
	h.kv[placedCacheKey] = []byte(`[]`)
	if err := onPlacements(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	// The fake answers rows_affected 1 for every update, so the cache goes.
	if _, ok := h.kv[placedCacheKey]; ok {
		t.Error("cache kept although rows changed")
	}
}

func TestReminderMailEscapesAndSaysNoRenew(t *testing.T) {
	m := reminderMail("", "a@b.example", "<script>x</script>", "A & B", time.Date(2027, 1, 6, 9, 0, 0, 0, time.UTC))
	if m.Subject != "Your featured spot ends on 6 January" || strings.Contains(m.HTML, "<script>") ||
		!strings.Contains(m.HTML, "A &amp; B") || !strings.Contains(m.Text, "It does not renew by itself.") || strings.Contains(m.HTML, "href") {
		t.Errorf("mail = %+v", m)
	}
}
