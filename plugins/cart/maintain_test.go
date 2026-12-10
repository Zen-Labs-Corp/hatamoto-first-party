package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func TestMaintainPrunes(t *testing.T) {
	h := newFakeHost(t)
	n := 0
	h.answer = func(c call) (string, error) {
		if n++; n > 12 {
			return `{"rows_affected":3}`, nil
		}
		return `{"rows_affected":200}`, nil
	}
	maintain(maintainBudget)
	if len(h.calls) != 13 {
		t.Fatalf("%d batches, want 13: full batches go on past any fixed count", len(h.calls))
	}
	for _, c := range h.calls {
		if c.sql != sqlPruneCarts || len(c.args) != 1 || c.args[0] != stamp(now().Add(-720*time.Hour)) {
			t.Errorf("call = %+v", c)
		}
	}
	if h.calls[0].args[0] != "2026-12-02T12:00:00Z" {
		t.Errorf("cutoff = %v", h.calls[0].args[0])
	}
}

func TestMaintainStopsOnShortBatch(t *testing.T) {
	h := newFakeHost(t)
	rows := []string{`{"rows_affected":200}`, `{"rows_affected":7}`}
	h.answer = func(c call) (string, error) {
		r := rows[0]
		rows = rows[1:]
		return r, nil
	}
	maintain(maintainBudget)
	if len(h.calls) != 2 {
		t.Errorf("%d batches, want 2", len(h.calls))
	}
}

func TestPruneStopsWhenOver(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"rows_affected":200}`, nil }
	checks := 0
	err := pruneCarts(func() bool { checks++; return checks > 2 })
	if err != nil || len(h.calls) != 2 {
		t.Errorf("%d batches, err %v; want 2 batches", len(h.calls), err)
	}
}

func TestMaintainFailOpen(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret detail"}
	}
	maintain(maintainBudget) // must not panic or fail
	if len(h.calls) != 1 {
		t.Errorf("%d calls after an error", len(h.calls))
	}
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], sdk.ErrUnavailable) || strings.Contains(h.logs[0], "secret") {
		t.Errorf("logs = %v", h.logs)
	}
	h.answer = func(c call) (string, error) { return "", errors.New("plain") }
	h.logs = nil
	maintain(maintainBudget)
	if len(h.logs) != 1 || !strings.HasSuffix(h.logs[0], ": error") {
		t.Errorf("logs = %v", h.logs)
	}
}
