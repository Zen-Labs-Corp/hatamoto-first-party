package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

var purgeSQLs = []string{purgeOpenSQL, purgeAcceptedSQL, purgeHookEventsSQL, purgeOrphansSQL}

func purgeHost(t *testing.T) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	h.settings = `{"retention_open_months":12,"retention_accepted_years":6}`
	fixedNow(t, time.Date(2027, 6, 15, 10, 0, 0, 0, time.UTC))
	return h
}

func TestPurgeStepsAndCutoffs(t *testing.T) {
	h := purgeHost(t)
	if err := onCronPurge(sdk.CronEvent{Name: "purge"}); err != nil {
		t.Fatal(err)
	}
	calls := h.dbCalls()
	if len(calls) != 4 {
		t.Fatalf("calls = %d, want 4", len(calls))
	}
	cuts := []time.Time{
		time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC),
		time.Date(2021, 6, 15, 10, 0, 0, 0, time.UTC),
		time.Date(2027, 5, 16, 10, 0, 0, 0, time.UTC),
		time.Date(2027, 6, 14, 10, 0, 0, 0, time.UTC),
	}
	for i, c := range calls {
		if c.sql != purgeSQLs[i] || c.args[0] != cuts[i] || c.args[1] != purgeBatch {
			t.Errorf("call %d = %.40q %v", i, c.sql, c.args)
		}
	}
	if len(h.other) != 1 || h.other[0] != sdk.FnSettingsGet {
		t.Errorf("host calls besides the database: %v", h.other)
	}
}

func TestPurgeBatchCap(t *testing.T) {
	h := purgeHost(t)
	h.affected = func(c call) int64 {
		if c.sql == purgeOpenSQL {
			return purgeBatch
		}
		return 0
	}
	if err := onCronPurge(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range h.dbCalls() {
		if c.sql == purgeOpenSQL {
			n++
		}
	}
	if n != purgeBatches || len(h.dbCalls()) != purgeBatches+3 {
		t.Errorf("open step ran %d times, %d calls in all", n, len(h.dbCalls()))
	}
}

func TestPurgeSettingsUnreadableAndStepFailure(t *testing.T) {
	h := purgeHost(t)
	h.settings = ""
	if err := onCronPurge(sdk.CronEvent{}); err != nil || len(h.dbCalls()) != 0 {
		t.Errorf("settings error: %v, %d calls", err, len(h.dbCalls()))
	}
	h.settings = `{}`
	h.answer = func(c call) (string, error) {
		if c.sql == purgeOpenSQL {
			return "", errors.New("db down")
		}
		return "null", nil
	}
	if err := onCronPurge(sdk.CronEvent{}); err != nil || len(h.dbCalls()) != 4 {
		t.Errorf("failing step: %v, %d calls, want 4", err, len(h.dbCalls()))
	}
	warned := false
	for _, l := range h.logs {
		warned = warned || strings.Contains(l, "purge step failed")
	}
	if !warned {
		t.Errorf("no warning: %v", h.logs)
	}
}

func TestPurgeSQLGuardWords(t *testing.T) {
	for _, q := range purgeSQLs {
		assertGuardWords(t, q)
	}
}

func TestPurgeOrphansKeepOptOuts(t *testing.T) {
	if !strings.Contains(purgeOrphansSQL, "opted_out_at IS NULL") {
		t.Error("the orphan purge does not spare opted-out customers")
	}
}
