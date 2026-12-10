package main

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const oneRule = `[{"id":1,"weekday":1,"start_local":"07:00","duration_minutes":60,"valid_from":"2000-01-01","valid_until":""}]`

// TestMaintainSwallowsHostErrors: a failing database ends the run quietly and
// the log names the step and the code only (ISC-A-3).
func TestMaintainSwallowsHostErrors(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "boom ann@example.com"}
	}
	maintain(time.Second)
	if len(h.logs) != 1 || h.logs[0] != "class-booking generate failed: unavailable" {
		t.Errorf("logs = %v", h.logs)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "boom") || strings.Contains(l, "example.com") {
			t.Errorf("log %q holds host text", l)
		}
	}
}

// TestMaintainBudget: with the budget spent no batch is written.
func TestMaintainBudget(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == activeRulesSQL {
			return oneRule, nil
		}
		return `{"inserted":1}`, nil
	}
	maintain(-time.Second)
	for _, c := range h.calls {
		if c.sql == insertOccurrencesSQL {
			t.Error("a batch was written after the budget was spent")
		}
	}
	h.calls = nil
	maintain(time.Minute)
	inserts := 0
	for _, c := range h.calls {
		if c.sql == insertOccurrencesSQL {
			inserts++
		}
	}
	if inserts != 1 {
		t.Errorf("%d batches with an open budget, want 1", inserts)
	}
	if len(h.logs) != 0 {
		t.Errorf("logs = %v", h.logs)
	}
}

// TestMaintainBatches: more than one batch of occurrences is split.
func TestMaintainBatches(t *testing.T) {
	h := newFakeHost(t)
	var rules strings.Builder
	rules.WriteString("[")
	for i := 1; i <= 250; i++ {
		if i > 1 {
			rules.WriteString(",")
		}
		rules.WriteString(`{"id":` + strconv.Itoa(i) + `,"weekday":1,"start_local":"07:00","duration_minutes":60,"valid_from":"2000-01-01","valid_until":""}`)
	}
	rules.WriteString("]")
	h.answer = func(c call) (string, error) {
		if c.sql == activeRulesSQL {
			return rules.String(), nil
		}
		return `{"inserted":0}`, nil
	}
	if _, err := generateSessions(0, nil); err != nil {
		t.Fatal(err)
	}
	inserts := 0
	for _, c := range h.calls {
		if c.sql == insertOccurrencesSQL {
			inserts++
		}
	}
	// 250 rules x 3 Mondays in a 21-day horizon = 750 occurrences, 200 a batch.
	if inserts != 4 {
		t.Errorf("%d batches, want 4", inserts)
	}
}

// TestMaintainBudgetLeavesRoomForLastStatement: the budget is checked between
// statements, so it must stay within half the hook limit or a slow last
// statement overruns the limit.
func TestMaintainBudgetLeavesRoomForLastStatement(t *testing.T) {
	limit := time.Duration(loadManifest(t).Limits.HookTimeouts["on_cron_maintain"]) * time.Millisecond
	if limit == 0 || maintainBudget > limit/2 {
		t.Errorf("budget %v against a hook limit of %v", maintainBudget, limit)
	}
}
