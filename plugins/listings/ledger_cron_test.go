package main

import (
	"errors"
	"hatamoto.dev/sdk"
	"strings"
	"testing"
)

func TestLedgerMaintainRunsBothStepsWithTheClock(t *testing.T) {
	h := newMailHost(t)
	ledgerMaintain(stamp(now()), func() bool { return false }, func(int) { t.Error("a step failed") })
	calls := h.dbCalls()
	if len(calls) != 4 || calls[0].sql != ledgerExpireSQL || calls[1].sql != ledgerPurgeSQL || calls[2].sql != ledgerApplySQL || calls[3].sql != ledgerUnfeatureSQL {
		t.Fatalf("calls = %v", calls)
	}
	if calls[0].args[0] != stamp(now()) || calls[1].args[0] != stamp(now()) || toInt(calls[1].args[1]) != placementKeepYears {
		t.Errorf("args = %v %v", calls[0].args, calls[1].args)
	}
	for _, c := range calls {
		assertGuardWords(t, c.sql)
		if strings.Contains(strings.ToLower(c.sql), "now()") {
			t.Errorf("cron SQL reads the database clock: %.60q", c.sql)
		}
	}
}

func TestLedgerMaintainStepFailureDoesNotStopTheNext(t *testing.T) {
	h := newMailHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == ledgerExpireSQL {
			return "", errors.New("boom")
		}
		return "null", nil
	}
	var failed []int
	ledgerMaintain(stamp(now()), func() bool { return false }, func(n int) { failed = append(failed, n) })
	if len(failed) != 1 || failed[0] != 6 || len(h.dbCalls()) != 4 {
		t.Errorf("failed %v, calls %d", failed, len(h.dbCalls()))
	}
}

func TestLedgerMaintainOverBudgetSkips(t *testing.T) {
	h := newMailHost(t)
	ledgerMaintain(stamp(now()), func() bool { return true }, func(int) {})
	if len(h.dbCalls()) != 0 {
		t.Errorf("ran %d statements over budget", len(h.dbCalls()))
	}
}

func TestOnPlacementsRunsTheLedgerSteps(t *testing.T) {
	h := cronHost(t)
	if err := onPlacements(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	var last []string
	for _, c := range h.dbCalls() {
		last = append(last, c.sql)
	}
	n := len(last)
	if n < 4 || last[n-4] != ledgerExpireSQL || last[n-3] != ledgerPurgeSQL || last[n-2] != ledgerApplySQL || last[n-1] != ledgerUnfeatureSQL {
		t.Errorf("last statements = %.60q", last[max(n-4, 0):])
	}
}
