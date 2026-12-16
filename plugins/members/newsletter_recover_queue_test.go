package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func rowCode(id int) string { return fmt.Sprintf("%032x", id) }

// recoverFixture is n rows through the real Postmark adapter and a fake Postmark.
func recoverFixture(t *testing.T, n int) (*qmodel, *pmFake, *time.Time) {
	t.Helper()
	p := &qprov{claim: 1, batch: 1}
	h, m := queueFixture(t, n, p)
	providerFn = pickProvider
	h.settings = pmQueueSettings
	m.provider = "postmark"
	f := newPMFake(p.clock)
	h.answer = f.answer
	return m, f, p.clock
}

// TestQueueRecoversUnknownWithoutDuplicates: rows left sending by a killed call
// are looked up at Postmark. Those it took are sent; the others are re-queued
// after two misses and sent once, and the issue closes when all are settled.
func TestQueueRecoversUnknownWithoutDuplicates(t *testing.T) {
	m, f, clock := recoverFixture(t, 10)
	for i := 0; i < 4; i++ {
		m.rows[i].state, m.rows[i].lease = "sending", clock0.Add(-time.Minute)
	}
	for _, id := range []int{1, 2} {
		f.accepted[rowCode(id)], f.recipients[rowCode(id)] = "pm-"+rowCode(id), fmt.Sprintf("m%d@example.com", id)
	}

	sendTick(newBudget())
	if got := m.states(); got != "sent=6 unknown=4" || m.issueState != "sending" {
		t.Fatalf("tick 1: %s, issue %s", got, m.issueState)
	}
	for _, r := range m.rows[:4] {
		if r.check.IsZero() {
			t.Fatalf("row %d is not armed", r.id)
		}
	}

	*clock = clock.Add(6 * time.Minute)
	sendTick(newBudget())
	if got := m.states(); got != "sent=8 unknown=2" {
		t.Fatalf("tick 2: %s", got)
	}
	for _, id := range []int{1, 2} {
		if r := m.rows[id-1]; r.reason != "recovered" || r.msg != "pm-"+rowCode(id) {
			t.Fatalf("row %d: %s %q", id, r.reason, r.msg)
		}
	}
	for _, id := range []int{3, 4} {
		if r := m.rows[id-1]; r.reason != "not_found" || r.check.IsZero() {
			t.Fatalf("row %d: %s", id, r.reason)
		}
	}

	*clock = clock.Add(11 * time.Minute)
	sendTick(newBudget())
	if got := m.states(); got != "sent=10" || m.issueState != "done" {
		t.Fatalf("tick 3: %s, issue %s", got, m.issueState)
	}
	for id := 1; id <= 10; id++ {
		want := 1
		if id <= 2 {
			want = 0
		}
		if got := f.posted[rowCode(id)]; got != want {
			t.Fatalf("row %d posted %d times, want %d", id, got, want)
		}
	}
}

// TestQueueUncheckableUnknownCloses: when Postmark cannot be asked, the rows are
// given up as unchecked after six look-ups, never re-queued, and the issue closes.
func TestQueueUncheckableUnknownCloses(t *testing.T) {
	m, f, clock := recoverFixture(t, 3)
	f.searchErr = 503
	for i := 0; i < 2; i++ {
		m.rows[i].state, m.rows[i].lease = "sending", clock0.Add(-time.Minute)
	}
	sendTick(newBudget())
	if got := m.states(); got != "sent=1 unknown=2" || m.issueState != "sending" {
		t.Fatalf("tick 1: %s, issue %s", got, m.issueState)
	}
	*clock = clock.Add(6 * time.Minute)
	for i := 1; i <= maxChecks; i++ {
		if m.issueState != "sending" {
			t.Fatalf("issue closed before look-up %d", i)
		}
		sendTick(newBudget())
		*clock = clock.Add(3 * time.Minute)
	}
	if got := m.states(); got != "sent=1 unknown=2" || m.issueState != "done" {
		t.Fatalf("after %d look-ups: %s, issue %s", maxChecks, got, m.issueState)
	}
	for _, r := range m.rows[:2] {
		if r.reason != "unchecked" || !r.check.IsZero() || r.checks != maxChecks {
			t.Fatalf("row %d: %s checks %d", r.id, r.reason, r.checks)
		}
		if f.posted[rowCode(int(r.id))] != 0 {
			t.Fatalf("row %d was sent", r.id)
		}
	}
}

// TestQueueUnknownNonPostmarkUnchanged: with another provider an unknown row is
// never armed or looked up, and the issue closes as before.
func TestQueueUnknownNonPostmarkUnchanged(t *testing.T) {
	p := &qprov{claim: 10, batch: 10}
	_, m := queueFixture(t, 4, p)
	m.rows[0].state, m.rows[0].lease = "sending", clock0.Add(-time.Minute)
	sendTick(newBudget())
	*p.clock = p.clock.Add(time.Hour)
	sendTick(newBudget())
	if got := m.states(); got != "sent=3 unknown=1" || m.issueState != "done" {
		t.Fatalf("%s, issue %s", got, m.issueState)
	}
	if r := m.rows[0]; !r.check.IsZero() || r.reason != "lease_expired" {
		t.Fatalf("row 1: %s, armed %v", r.reason, !r.check.IsZero())
	}
}

// TestQueueOldUnknownIsNotLookedUp: an unknown row older than maxCheckAge is
// beyond what Postmark can answer for. It is never armed, never looked up and
// never re-queued; a younger one is armed as usual.
func TestQueueOldUnknownIsNotLookedUp(t *testing.T) {
	if !strings.Contains(sqlArmChecks, "s.created_at > $2::timestamptz") {
		t.Fatal("the arming statement does not bound the row's age")
	}
	m, f, clock := recoverFixture(t, 4)
	for i := 0; i < 2; i++ {
		m.rows[i].state, m.rows[i].lease = "sending", clock0.Add(-time.Minute)
	}
	m.rows[0].created = clock0.Add(-maxCheckAge - time.Hour)
	sendTick(newBudget())
	for i := 0; i < 3; i++ {
		*clock = clock.Add(15 * time.Minute)
		sendTick(newBudget())
	}
	if r := m.rows[0]; r.state != "unknown" || !r.check.IsZero() || r.reason == "not_found" {
		t.Fatalf("old row: %s %s armed %v", r.state, r.reason, !r.check.IsZero())
	}
	if f.posted[rowCode(1)] != 0 {
		t.Fatal("old row was sent again")
	}
	if r := m.rows[1]; r.state != "sent" && r.state != "queued" {
		t.Fatalf("recent row: %s", r.state)
	}
}
