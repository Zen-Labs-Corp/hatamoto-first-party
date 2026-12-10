package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// mailRig fakes a queue with one row that is offered again after every claim.
type mailRig struct {
	*fakeHost
	bh       *bookHost
	attempts int
	facts    string
	kind     string
}

const rigFacts = `{"to":"lea@example.test","name":"Lea","class":"Sample Class","instructor":"Instructor One","room":"Room A","starts_at":"2030-01-07T07:00:00Z","booking_id":9,"source":"desk","position":0,"credits":0,"allowance":null}`

func newMailRig(t *testing.T) *mailRig {
	t.Helper()
	r := &mailRig{fakeHost: newFakeHost(t), attempts: 0, facts: rigFacts, kind: "booked"}
	r.bh = withBookHost(t)
	r.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM cb_meta"):
			return testKeyCell, nil
		case strings.Contains(c.sql, "FROM cb_mail_templates"):
			return `{}`, nil
		case strings.Contains(c.sql, "FOR UPDATE SKIP LOCKED"):
			return `{"id":5,"kind":"` + r.kind + `","ref_id":9,"attempts":` + itoa(r.attempts) + `}`, nil
		case strings.Contains(c.sql, "'allowance'"):
			return r.facts, nil
		}
		return "null", nil
	}
	return r
}

func (r *mailRig) count(prefix string) int {
	n := 0
	for _, c := range r.calls {
		if strings.HasPrefix(c.sql, prefix) {
			n++
		}
	}
	return n
}

func TestDrainStopsOnRateLimited(t *testing.T) {
	r := newMailRig(t)
	r.bh.mailErr = &sdk.HostError{Code: sdk.ErrRateLimited}
	mailCron(time.Minute)
	if r.count("WITH c AS (SELECT id FROM cb_mail_queue") != 1 {
		t.Errorf("%d claims, want the run to stop after the first", r.count("WITH c AS (SELECT id FROM cb_mail_queue"))
	}
	if r.count("UPDATE cb_mail_queue") != 0 || r.count("DELETE FROM cb_mail_queue") != 0 {
		t.Error("a rate-limited mail touched its queue row")
	}
}

func TestDrainBackoff(t *testing.T) {
	r := newMailRig(t)
	r.attempts = 2
	r.bh.mailErr = &sdk.HostError{Code: sdk.ErrInvalidArgument}
	mailCron(time.Minute)
	for _, c := range r.calls {
		if strings.HasPrefix(c.sql, "UPDATE cb_mail_queue SET attempts") {
			if c.args[0] != int64(5) && c.args[0] != 5 || c.args[1] != 1200 {
				t.Errorf("backoff args %#v, want id 5 and 1200 seconds", c.args)
			}
			return
		}
	}
	t.Error("no backoff update")
}

func TestMailBackoffValues(t *testing.T) {
	for attempts, want := range map[int]int{0: 300, 1: 600, 2: 1200, 5: 9600, 6: 19200, 7: 38400, 8: 76800, 9: 86400, 40: 86400} {
		if got := mailBackoff(attempts); got != want {
			t.Errorf("attempts %d: %d, want %d", attempts, got, want)
		}
	}
}

func TestDrainGivesUp(t *testing.T) {
	r := newMailRig(t)
	r.attempts = mailMaxAttempts - 1
	r.bh.mailErr = &sdk.HostError{Code: sdk.ErrInvalidArgument}
	mailCron(time.Minute)
	if r.count("DELETE FROM cb_mail_queue") == 0 || r.count("UPDATE cb_mail_queue SET attempts") != 0 {
		t.Error("the tenth failure must delete the row")
	}
}

func TestDrainSkipsNullFacts(t *testing.T) {
	r := newMailRig(t)
	r.facts = "null"
	mailCron(time.Minute)
	if len(r.bh.sent()) != 0 {
		t.Error("a mail was sent without facts")
	}
	if r.count("DELETE FROM cb_mail_queue") == 0 {
		t.Error("the row was kept")
	}
}

func TestDrainDeletesAfterSend(t *testing.T) {
	r := newMailRig(t)
	mailCron(time.Minute)
	sent := r.bh.sent()
	if len(sent) == 0 || sent[0].To[0] != "lea@example.test" {
		t.Fatalf("sent %+v", sent)
	}
	if r.count("DELETE FROM cb_mail_queue") == 0 {
		t.Error("the row was kept after a good send")
	}
	text := sent[0].Text
	for _, want := range []string{"Hi Lea,", "Class: Sample Class", "Room: Room A", "Add to calendar: " + testOrigin + "/p/class-booking/ics/9.", "My account: " + testOrigin + "/account", "Cancel free until: "} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
}

func TestMailBatchLimit(t *testing.T) {
	r := newMailRig(t)
	mailCron(time.Minute)
	if got := len(r.bh.sent()); got != mailBatch {
		t.Errorf("%d mails in one run, want the batch of %d", got, mailBatch)
	}
}

func TestMailNoOrigin(t *testing.T) {
	r := newMailRig(t)
	base := callHost
	callHost = func(fn string, args, out any) error {
		if a, _ := args.(map[string]any); fn == sdk.FnEntitiesGet && a["path"] == "/book" {
			return &sdk.HostError{Code: sdk.ErrNotFound}
		}
		return base(fn, args, out)
	}
	t.Cleanup(func() { callHost = base })
	mailCron(time.Minute)
	if len(r.bh.sent()) != 0 || r.count("WITH c AS (SELECT id FROM cb_mail_queue") != 0 || r.count("DELETE FROM cb_mail_queue") != 0 {
		t.Error("a run without a site address touched the queue")
	}
}

func TestMailLogsCarryNoAddress(t *testing.T) {
	r := newMailRig(t)
	r.bh.mailErr = &sdk.HostError{Code: sdk.ErrRateLimited, Message: "to lea@example.test"}
	mailCron(time.Minute)
	for _, l := range r.logs {
		if strings.Contains(l, "example.test") {
			t.Errorf("log %q", l)
		}
	}
}

func TestMailCronSkipsEverythingWhenSettingsFail(t *testing.T) {
	r := newMailRig(t)
	r.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable}
	mailCron(time.Minute)
	if len(r.calls) != 0 {
		t.Errorf("%d statements ran on default settings: %v", len(r.calls), r.calls)
	}
	if len(r.logs) != 1 || r.logs[0] != "class-booking mail settings failed: unavailable" {
		t.Errorf("logs %v", r.logs)
	}
}

// factsAt is the rig's facts for a class starting at the given moment.
func factsAt(start time.Time) string {
	return strings.Replace(rigFacts, "2030-01-07T07:00:00Z", start.UTC().Format(time.RFC3339), 1)
}

// mailAt runs the cron with the clock at 10:00 UTC on a fixed day and returns
// the first mail sent for a class starting after the given offset.
func mailAt(t *testing.T, kind, settings string, after time.Duration) sentMail {
	t.Helper()
	r := newMailRig(t)
	r.kind = kind
	r.settings = settings
	clock := time.Date(2030, 1, 7, 10, 0, 0, 0, time.UTC)
	r.facts = factsAt(clock.Add(after))
	was := now
	now = func() time.Time { return clock }
	t.Cleanup(func() { now = was })
	mailCron(time.Minute)
	sent := r.bh.sent()
	if len(sent) == 0 {
		t.Fatal("no mail sent")
	}
	return sent[0]
}

func TestMailCancelDeadline(t *testing.T) {
	cases := []struct {
		name, settings string
		after          time.Duration
		want           bool
	}{
		{"outside the window", `{}`, 48 * time.Hour, true},
		{"inside the window", `{}`, 3 * time.Hour, false},
		{"late cancels free", `{"late_cancel_rule":"free"}`, 48 * time.Hour, false},
	}
	for _, c := range cases {
		for _, kind := range []string{"booked", "waitlist_promoted", "reminder"} {
			m := mailAt(t, kind, c.settings, c.after)
			if got := strings.Contains(m.Text, "Cancel free until: "); got != c.want {
				t.Errorf("%s, %s: line present = %v, want %v:\n%s", c.name, kind, got, c.want, m.Text)
			}
		}
	}
}

func TestReminderTitleToday(t *testing.T) {
	if got := mailAt(t, "reminder", `{}`, 3*time.Hour).Subject; !strings.HasPrefix(got, "Today: ") {
		t.Errorf("same-day reminder subject %q", got)
	}
	if got := mailAt(t, "reminder", `{}`, 20*time.Hour).Subject; !strings.HasPrefix(got, "Tomorrow: ") {
		t.Errorf("next-day reminder subject %q", got)
	}
}
