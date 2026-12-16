package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// With no payment row to act on, the payment upkeep never reaches Stripe: an
// install without rules makes no fetch call from cron, even with keys set.
func TestUpkeepNoRowsNoFetch(t *testing.T) {
	h := newFakeHost(t)
	f := withFakeStripeHost(t, h)
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case orphanPaidSQL:
			return `{"n":0,"mail":0}`, nil
		case refundRowsSQL:
			return `[]`, nil
		}
		return "null", nil
	}
	paymentsUpkeep(newDeadline(maintainBudget))
	if n := f.total(); n != 0 {
		t.Errorf("%d Stripe calls", n)
	}
	var ran []string
	for _, c := range h.calls {
		ran = append(ran, strings.Fields(c.sql)[0])
	}
	if len(ran) != 4 {
		t.Errorf("steps = %v, want the orphan sweep, the refund list, the fee links and the event prune", ran)
	}
	if len(h.logs) != 0 {
		t.Errorf("logs = %v", h.logs)
	}
}

// A step that fails is logged with its code and the next one still runs.
func TestUpkeepStepFailureLogsAndContinues(t *testing.T) {
	h := newFakeHost(t)
	withFakeStripeHost(t, h)
	h.answer = func(c call) (string, error) {
		if c.sql == orphanPaidSQL {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return "null", nil
	}
	paymentsUpkeep(newDeadline(maintainBudget))
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], "orphan_paid failed") {
		t.Errorf("logs = %v", h.logs)
	}
	if len(h.calls) != 4 {
		t.Errorf("%d calls, want all four steps", len(h.calls))
	}
}
