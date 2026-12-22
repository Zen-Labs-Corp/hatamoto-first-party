package main

import (
	"strings"
	"testing"
)

func TestJudgeMinimumStatementShape(t *testing.T) {
	h := newSlotCronHost(t)
	judgeMinimum("owner@example.org", neverOver)
	i := h.index("WITH due AS")
	if i < 0 {
		t.Fatal("no minimum statement")
	}
	for _, want := range []string{"s.alerted_at IS NULL", "FOR UPDATE OF s SKIP LOCKED", "'min_guests'", "$1::text <> ''", "due.taken < due.min_guests", "s.status = 'open'"} {
		if !strings.Contains(h.calls[i].sql, want) {
			t.Errorf("the statement lacks %q", want)
		}
	}
	if jsonText(h.calls[i].args) != `["owner@example.org",100]` {
		t.Errorf("args %s", jsonText(h.calls[i].args))
	}
	if h.count("WITH due AS") != 1 {
		t.Errorf("%d batches: the fake judged none, so the run stops after one", h.count("WITH due AS"))
	}
}

func TestSlotsStepJudgesAfterTheCleanUp(t *testing.T) {
	h := newSlotCronHost(t)
	slotsStep(loadSettings(), slotBudget)
	clean, judge := h.index("DELETE FROM slots"), h.index("WITH due AS")
	if clean < 0 || judge < 0 || judge < clean {
		t.Errorf("clean-up at %d, minimum at %d", clean, judge)
	}
	h = newSlotCronHost(t)
	h.tick = slotBudget
	slotsStep(loadSettings(), slotBudget)
	if h.count("WITH due AS") != 0 {
		t.Error("the minimum was judged after the budget was used")
	}
}

func TestComposeMinGuestsNeedsTheAlertAddress(t *testing.T) {
	newSlotCronHost(t) // settings.get answers {}: no alert_email
	_, ok, err := composeMinGuests(sendRow{Kind: "min_guests", RefID: 1, EventID: "e1", EmailHash: addrHash("owner@example.org")})
	if ok || err != nil {
		t.Errorf("ok %v err %v with no alert address", ok, err)
	}
}
