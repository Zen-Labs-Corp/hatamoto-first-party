package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func TestPaceFor(t *testing.T) {
	for _, c := range []struct{ late, want time.Duration }{
		{0, 8 * time.Second}, {999 * time.Millisecond, 8 * time.Second},
		{time.Second, 2500 * time.Millisecond}, {2900 * time.Millisecond, 2500 * time.Millisecond},
		{3 * time.Second, 0}, {10 * time.Second, 0},
	} {
		if got := paceFor(c.late); got != c.want {
			t.Errorf("paceFor(%v) = %v, want %v", c.late, got, c.want)
		}
	}
}

func TestLateness(t *testing.T) {
	useClock(t, clock0)
	for _, c := range []struct {
		in   string
		want time.Duration
	}{
		{"", 0}, {"bad", 0}, {clock0.Add(-5 * time.Second).Format(time.RFC3339), 4 * time.Second},
		// core drops the fraction: a tick that fired 0.9 s ago reads as 0.9 s late at most
		{clock0.Add(-900 * time.Millisecond).Truncate(time.Second).Format(time.RFC3339), 0},
		{clock0.Add(5 * time.Second).Format(time.RFC3339), 0},
	} {
		if got := lateness(c.in); got != c.want {
			t.Errorf("lateness(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func cronAt(late time.Duration) sdk.CronEvent {
	return sdk.CronEvent{Name: "send", ScheduledAt: clock0.Add(-late).Format(time.RFC3339)}
}

func TestCronSendSkipsWhenVeryLate(t *testing.T) {
	p := &qprov{claim: 10, batch: 10}
	_, m := queueFixture(t, 5, p)
	seen := interceptDB(t)
	if err := cronSend(cronAt(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if p.calls != 0 || m.count("queued") != 5 {
		t.Fatalf("calls %d, %s", p.calls, m.states())
	}
	for _, s := range *seen {
		if strings.Contains(s.sql, "FOR UPDATE SKIP LOCKED") {
			t.Fatal("claimed rows on a skipped tick")
		}
	}
}

func TestCronSendWorksLessWhenLate(t *testing.T) {
	run := func(late time.Duration) int {
		p := &qprov{claim: 1, batch: 1, step: time.Second}
		queueFixture(t, 50, p)
		if err := cronSend(cronAt(late)); err != nil {
			t.Fatal(err)
		}
		return p.calls
	}
	busy, onTime := run(2500*time.Millisecond), run(0)
	if busy == 0 || busy > 2 || onTime <= busy {
		t.Fatalf("calls: %d late, %d on time", busy, onTime)
	}
}
