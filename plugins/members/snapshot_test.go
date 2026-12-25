package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// snapFake answers the snapshot statements and records their arguments.
type snapFake struct {
	mrr      string
	upserts  [][]any
	finalise [][]any
}

func (h *fakeHost) useSnapshot() *snapFake {
	f := &snapFake{mrr: `[]`}
	h.db[sqlMRR] = func([]any) (string, int64, error) { return f.mrr, 0, nil }
	h.db[sqlSnapshotUpsert] = func(a []any) (string, int64, error) { f.upserts = append(f.upserts, a); return "null", 1, nil }
	h.db[sqlFinaliseYesterday] = func(a []any) (string, int64, error) { f.finalise = append(f.finalise, a); return "null", 1, nil }
	return f
}

func TestSnapshotCron(t *testing.T) {
	h := newFakeHost(t)
	f := h.useSnapshot()
	f.mrr = `[{"currency":"EUR","minor":2600,"estimated":true,"n":3},{"currency":"USD","minor":500,"estimated":false,"n":1}]`
	clock := useClock(t, time.Date(2027, 3, 9, 23, 59, 59, 0, time.UTC))
	if err := onSnapshot(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	*clock = clock.Add(-30 * time.Minute)
	_ = onSnapshot(sdk.CronEvent{})
	if len(f.upserts) != 2 || f.upserts[0][3] != "2027-03-09" || f.upserts[1][3] != "2027-03-09" {
		t.Fatalf("upserts %v", f.upserts)
	}
	// Headline = the currency with most members, estimated flag stored.
	if a := f.upserts[0]; a[4] != "EUR" || a[5] != float64(2600) || a[6] != true {
		t.Fatalf("headline %v", a)
	}
	// Day bounds are [00:00 UTC, next 00:00 UTC), the finalised day is yesterday.
	if a := f.upserts[0]; a[1] != "2027-03-09T00:00:00Z" || a[2] != "2027-03-10T00:00:00Z" {
		t.Fatalf("bounds %v", a)
	}
	if a := f.finalise[0]; a[1] != "2027-03-08T00:00:00Z" || a[2] != "2027-03-09T00:00:00Z" || a[3] != "2027-03-08" {
		t.Fatalf("finalise %v", a)
	}
	// 00:00:01 UTC the next day is a new row and finalises the day just ended.
	*clock = time.Date(2027, 3, 10, 0, 0, 1, 0, time.UTC)
	_ = onSnapshot(sdk.CronEvent{})
	if a := f.upserts[2]; a[3] != "2027-03-10" {
		t.Fatalf("next day %v", a)
	}
	if a := f.finalise[2]; a[3] != "2027-03-09" || a[1] != "2027-03-09T00:00:00Z" || a[2] != "2027-03-10T00:00:00Z" {
		t.Fatalf("finalise %v", a)
	}
	for _, c := range h.callsOf(sdk.FnDBExec) {
		if c.sql == sqlSnapshotUpsert && !strings.Contains(c.sql, "ON CONFLICT (day) DO UPDATE") {
			t.Fatal("plain insert")
		}
	}
	if len(h.logs) != 0 {
		t.Fatalf("logs %v", h.logs)
	}
}

func TestSnapshotCronNoPaid(t *testing.T) {
	h := newFakeHost(t)
	f := h.useSnapshot()
	useClock(t, t0)
	_ = onSnapshot(sdk.CronEvent{})
	if a := f.upserts[0]; a[4] != "" || a[5] != float64(0) || a[6] != false {
		t.Fatalf("empty MRR %v", a)
	}
}

func TestSnapshotCronFailsOpen(t *testing.T) {
	h := newFakeHost(t)
	f := h.useSnapshot()
	useClock(t, t0)
	h.hostErr[sdk.FnDBQuery] = &sdk.HostError{Code: sdk.ErrInternal, Message: "row ada@example.com"}
	if err := onSnapshot(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	// No MRR: today's row is left alone, yesterday is still finalised.
	if len(f.upserts) != 0 || len(f.finalise) != 1 {
		t.Fatalf("upserts %d finalise %d", len(f.upserts), len(f.finalise))
	}
	h.hostErr[sdk.FnDBQuery] = nil
	h.hostErr[sdk.FnDBExec] = &sdk.HostError{Code: sdk.ErrInternal, Message: "row ada@example.com"}
	if err := onSnapshot(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if len(h.logs) != 3 || h.logs[0] != "snapshot: mrr internal" {
		t.Fatalf("logs %v", h.logs)
	}
	assertNoSecrets(t, h.logs)
}

func TestSnapshotMRRCountsQuarter(t *testing.T) {
	for _, want := range []string{
		"WHEN 'quarter' THEN round(coalesce(t.quarterly_price_amount, t.quarterly_amount) / 3.0)",
		"round(t.quarterly_amount / 3.0), round(t.annual_amount / 12.0)",
	} {
		if !strings.Contains(sqlMRR, want) {
			t.Errorf("sqlMRR lacks %q", want)
		}
	}
}
