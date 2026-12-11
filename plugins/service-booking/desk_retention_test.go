package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestDeskRetentionCutOffsFromTheGoClock(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"retention_client_months":18,"retention_test_months":6}`
	h.answer = func(call) (string, error) { return `{"n":0}`, nil }
	if err := deskRetention(func() bool { return false }); err != nil {
		t.Fatal(err)
	}
	c := h.dbCalls()
	if len(c) != 3 {
		t.Fatalf("%d statements, want 3", len(c))
	}
	// The fixed clock is 2027-01-01 12:00 UTC.
	want := []string{"2025-07-01T12:00:00Z", "2026-07-01T12:00:00Z", "2025-07-01T12:00:00Z"}
	for i, w := range want {
		if c[i].args[0] != w || c[i].args[1] != deskRetainBatch {
			t.Errorf("statement %d args = %v, want cut %s", i, c[i].args, w)
		}
		assertGuardWords(t, c[i].sql)
		if strings.Contains(c[i].sql, "now() -") || strings.Contains(c[i].sql, "current_date") {
			t.Errorf("statement %d computes its cut-off in SQL", i)
		}
	}
}

func TestDeskRetentionDefaultsToTwoYears(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"n":0}`, nil }
	_ = deskRetention(func() bool { return false })
	if got := h.dbCalls()[0].args[0]; got != "2025-01-01T12:00:00Z" {
		t.Errorf("cut = %v, want 2025-01-01T12:00:00Z", got)
	}
}

func TestDeskRetentionStopsWhenOver(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"n":200}`, nil }
	calls := 0
	over := func() bool { calls++; return calls > 2 }
	if err := deskRetention(over); err != nil {
		t.Fatal(err)
	}
	if n := len(h.dbCalls()); n != 2 {
		t.Errorf("%d statements before the budget ended, want 2", n)
	}
}

func TestDeskRetentionBatchesAndShortBatchStops(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"n":200}`, nil }
	if err := deskRetention(func() bool { return false }); err != nil {
		t.Fatal(err)
	}
	if n := len(h.dbCalls()); n != 3*deskRetainBatches {
		t.Errorf("full batches ran %d statements, want %d", n, 3*deskRetainBatches)
	}
	h2 := newFakeHost(t)
	h2.answer = func(call) (string, error) { return `{"n":199}`, nil }
	_ = deskRetention(func() bool { return false })
	if n := len(h2.dbCalls()); n != 3 {
		t.Errorf("short batches ran %d statements, want 3 (one per step)", n)
	}
}

func TestDeskRetentionHostErrorEndsTheStep(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrTimeout, Message: "x"} }
	if err := deskRetention(func() bool { return false }); err == nil {
		t.Error("a host error must be returned")
	}
	if n := len(h.dbCalls()); n != 1 {
		t.Errorf("%d statements after an error, want 1", n)
	}
}

func TestDeskRetentionSettingsErrorMakesNoDBCall(t *testing.T) {
	h := newFakeHost(t)
	orig := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnSettingsGet {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return orig(fn, args, out)
	}
	defer func() { callHost = orig }()
	if err := deskRetention(func() bool { return false }); err == nil {
		t.Error("a settings error must skip the step with an error")
	}
	if len(h.dbCalls()) != 0 {
		t.Error("retention ran with settings it could not read")
	}
}

func TestDeskRetentionStatementsKeepPeople(t *testing.T) {
	for _, want := range []string{"b.starts_at >= $1", "client_id = NULL", "secret = NULL",
		"stripe_customer_id = NULL", "stripe_payment_method_id = NULL", "DELETE FROM sbk_test_records", "SKIP LOCKED"} {
		if !strings.Contains(retainClientsSQL, want) {
			t.Errorf("the client statement lacks %q", want)
		}
	}
	if strings.Contains(retainClientsSQL, "status") {
		t.Error("the client statement must keep a client by starts_at alone, whatever the booking status")
	}
	for _, bad := range []string{"total_cents", "paid_cents", "starts_at =", "status ="} {
		if strings.Contains(retainClientsSQL[strings.Index(retainClientsSQL, "UPDATE sbk_bookings"):strings.Index(retainClientsSQL, "t AS (")], bad) {
			t.Errorf("the anonymising update touches %q", bad)
		}
	}
}
