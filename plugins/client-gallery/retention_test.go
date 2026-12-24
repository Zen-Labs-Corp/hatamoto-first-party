package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func TestRetentionSQLGuardWords(t *testing.T) {
	for _, q := range []string{sqlRetainVisitors, sqlRetainDownloads, sqlRetainMailLog} {
		assertGuardWords(t, q)
	}
}

// retentionClock sets the fake clock to 2026-05-02 10:00 UTC.
func retentionClock(t *testing.T) {
	t.Helper()
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return time.Date(2026, 5, 2, 10, 0, 0, 0, time.UTC) }
}

// TestRetentionCutoff checks the cut-off is retention_months before the fake clock, the three steps run in order,
// and a short batch stops each step.
func TestRetentionCutoff(t *testing.T) {
	retentionClock(t)
	h := newFakeHost(t)
	h.settings = `{"retention_months":6}`
	h.execRows = 3
	if err := retentionJob(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range h.fnCalls(sdk.FnDBExec) {
		got = append(got, c.sql)
		if c.args[0] != "2025-11-02T10:00:00Z" || c.args[1] != float64(retainBatch) {
			t.Errorf("args = %v", c.args)
		}
	}
	if len(got) != 3 || got[0] != sqlRetainVisitors || got[1] != sqlRetainDownloads || got[2] != sqlRetainMailLog {
		t.Errorf("statements = %d, want the three steps in order", len(got))
	}
}

// TestRetentionBatches checks a full batch repeats its step.
func TestRetentionBatches(t *testing.T) {
	retentionClock(t)
	h := newFakeHost(t)
	rows := []int64{retainBatch, retainBatch, 5}
	h.answer = func(c call) (string, error) {
		if c.sql == sqlRetainVisitors {
			h.execRows, rows = rows[0], rows[1:]
		} else {
			h.execRows = 0
		}
		return "null", nil
	}
	_ = retentionJob(sdk.CronEvent{})
	if n := len(h.fnCalls(sdk.FnDBExec)); n != 5 {
		t.Errorf("%d statements, want 3 visitor batches + 2 steps", n)
	}
}

// TestRetentionBudget checks a spent budget stops the job before any statement.
func TestRetentionBudget(t *testing.T) {
	retentionClock(t)
	h := newFakeHost(t)
	clock := time.Date(2026, 5, 2, 10, 0, 0, 0, time.UTC)
	now = func() time.Time { t := clock; clock = clock.Add(retentionBudget); return t }
	if err := retentionJob(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if n := len(h.fnCalls(sdk.FnDBExec)); n != 0 {
		t.Errorf("%d statements after the budget", n)
	}
}

// TestRetentionErrorGoesOn checks a failing step is logged by code only and the next step still runs.
func TestRetentionErrorGoesOn(t *testing.T) {
	retentionClock(t)
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == sqlRetainVisitors {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret detail"}
		}
		return "null", nil
	}
	h.execRows = 0
	if err := retentionJob(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if n := len(h.fnCalls(sdk.FnDBExec)); n != 3 {
		t.Errorf("%d statements, want 3", n)
	}
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], "retention visitors failed") || strings.Contains(h.logs[0], "secret") {
		t.Errorf("logs = %q", h.logs)
	}
}
