package main

import (
	"testing"

	"hatamoto.dev/sdk"
)

func TestContributorSweepsPassTheGuard(t *testing.T) {
	if len(contributorSweeps) != 8 {
		t.Fatalf("%d sweeps, want 8", len(contributorSweeps))
	}
	for _, q := range contributorSweeps {
		assertGuardWords(t, q)
	}
}

func TestOnContributorsLogsOnlyTheStep(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return "", errNoRows }
	if err := onContributors(sdk.CronEvent{}); err != nil {
		t.Fatalf("the job failed: %v", err)
	}
	if len(h.dbCalls()) != len(contributorSweeps) {
		t.Errorf("%d statements ran, want %d", len(h.dbCalls()), len(contributorSweeps))
	}
	if len(h.logs) != len(contributorSweeps) || h.logs[0] != "listings contributors sweep failed: 0" {
		t.Errorf("logs = %v", h.logs)
	}
}
