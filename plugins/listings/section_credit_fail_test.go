package main

import (
	"strings"
	"testing"
)

const (
	fallbackLine = "Finance details are temporarily unavailable, please call us"
	statementTxt = "Credit is subject to status."
)

// assertFailClosed checks that a failed example shows no APR, no figure and no
// form, only the fallback line.
func assertFailClosed(t *testing.T, out string) {
	t.Helper()
	if strings.Contains(out, "9.9%") != strings.Contains(out, statementTxt) {
		t.Errorf("APR and statement must show together: %s", out)
	}
	for _, bad := range []string{"Representative APR", "9.9%", "Cash price", "lst-pay-form", statementTxt} {
		if strings.Contains(out, bad) {
			t.Errorf("output has %q: %s", bad, out)
		}
	}
	if strings.Count(out, fallbackLine) != 1 {
		t.Errorf("want one fallback line: %s", out)
	}
}

// The payment func fails: each gated field on its own.
func TestSectionCreditPaymentFailure(t *testing.T) {
	for _, f := range []string{"credit_state", "=credit_apr", "=credit_statement", "=credit_price", "=credit_deposit",
		"=credit_amount", "=credit_monthly", "=credit_months", "=credit_count", "=credit_fees", "=credit_total",
		"=credit_rate", "=credit_last", "=credit_final", "=credit_deposit_min", "=credit_deposit_max", "=credit_deposit_input"} {
		t.Run(f, func(t *testing.T) {
			withCreditStub(t, sampleCredit(), statementTxt)
			creditFail = map[string]bool{f: true}
			assertFailClosed(t, renderSection(t, "payment_estimate", map[string]any{"entry": "e1", "disclosure": "full"}))
		})
	}
	t.Run("=credit_price_input", func(t *testing.T) {
		withCreditStub(t, sampleCredit(), statementTxt)
		creditFail = map[string]bool{"=credit_price_input": true}
		assertFailClosed(t, renderSection(t, "payment_estimate", map[string]any{"price": "10000", "disclosure": "full"}))
	})
}

// The statement fails: the marked field, and the old func.
func TestSectionCreditStatementFailure(t *testing.T) {
	t.Run("marked field", func(t *testing.T) {
		withCreditStub(t, sampleCredit(), statementTxt)
		creditFail = map[string]bool{"=credit_statement": true}
		assertFailClosed(t, renderSection(t, "payment_estimate", map[string]any{"entry": "e1", "disclosure": "full"}))
	})
	t.Run("old func empty", func(t *testing.T) {
		withCreditStub(t, sampleCredit(), "")
		creditFail = map[string]bool{"=credit_statement": true}
		out := renderSection(t, "payment_estimate", map[string]any{"entry": "e1", "disclosure": "full"})
		if strings.Contains(out, "9.9%") || !strings.Contains(out, fallbackLine) {
			t.Errorf("no APR and the fallback line expected: %s", out)
		}
	})
	t.Run("never calls the statement func", func(t *testing.T) {
		withCreditStub(t, sampleCredit(), statementTxt)
		out := renderSection(t, "payment_estimate", map[string]any{"entry": "e1", "disclosure": "full"})
		if !strings.Contains(out, "9.9%") || !strings.Contains(out, statementTxt) {
			t.Errorf("a full render shows both: %s", out)
		}
		if statementCalls != 0 {
			t.Errorf("plugin_listings_credit_statement called %d times", statementCalls)
		}
	})
}

func TestSectionCreditFallbackLine(t *testing.T) {
	full := map[string]any{"entry": "e1", "disclosure": "full"}
	plain := map[string]any{"entry": "e1"}
	t.Run("empty state, full", func(t *testing.T) {
		withCreditStub(t, sampleCredit(), statementTxt)
		creditFail = map[string]bool{"credit_state": true}
		assertFailClosed(t, renderSection(t, "payment_estimate", full))
	})
	t.Run("empty state, no disclosure", func(t *testing.T) {
		withCreditStub(t, sampleCredit(), statementTxt)
		creditFail = map[string]bool{"credit_state": true}
		if out := renderSection(t, "payment_estimate", plain); strings.TrimSpace(out) != "" {
			t.Errorf("nothing expected: %s", out)
		}
	})
	t.Run("unavailable, no disclosure", func(t *testing.T) {
		withCreditStub(t, map[string]string{"credit_state": "unavailable"}, statementTxt)
		assertFailClosed(t, renderSection(t, "payment_estimate", plain))
	})
	t.Run("failed figure, no disclosure", func(t *testing.T) {
		withCreditStub(t, sampleCredit(), statementTxt)
		creditFail = map[string]bool{"=credit_apr": true}
		assertFailClosed(t, renderSection(t, "payment_estimate", plain))
	})
	t.Run("show on one instance, cold example on another", func(t *testing.T) {
		// credit_state answers show, the marked fields land on an instance
		// with no shown example and answer empty.
		withCreditStub(t, map[string]string{"credit_state": "show"}, "")
		assertFailClosed(t, renderSection(t, "payment_estimate", plain))
	})
	t.Run("none, full", func(t *testing.T) {
		withCreditStub(t, map[string]string{"credit_state": "none"}, "")
		if out := renderSection(t, "payment_estimate", full); strings.TrimSpace(out) != "" {
			t.Errorf("nothing expected: %s", out)
		}
	})
	t.Run("none, simple estimate", func(t *testing.T) {
		creditStub = nil
		if out := renderSection(t, "payment_estimate", plain); !strings.Contains(out, "About <strong>") {
			t.Errorf("simple estimate expected: %s", out)
		}
	})
}
