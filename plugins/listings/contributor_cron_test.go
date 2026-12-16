package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestContributorSweepsPassTheGuard(t *testing.T) {
	if len(contributorSweeps) != 10 {
		t.Fatalf("%d sweeps, want 10", len(contributorSweeps))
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

func TestContributorSweepsOrder(t *testing.T) {
	at := func(prefix string) int {
		for i, q := range contributorSweeps {
			if strings.HasPrefix(q, prefix) {
				return i
			}
		}
		t.Fatalf("no sweep starts with %q", prefix)
		return -1
	}
	account := at("DELETE FROM lst_contributors")
	if at("DELETE FROM lst_suggestions") > account || at("DELETE FROM lst_submissions") > account {
		t.Error("the suggestion and submission rules must run before the account rule")
	}
	for _, q := range contributorSweeps {
		if strings.HasPrefix(q, "DELETE FROM lst_suggestions") || strings.HasPrefix(q, "DELETE FROM lst_submissions") {
			if strings.Contains(q, "'open'") || strings.Contains(q, "'sent'") {
				t.Errorf("an age rule touches rows the owner has not decided: %s", q)
			}
		}
	}
}
