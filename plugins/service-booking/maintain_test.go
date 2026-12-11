package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// clock moves the fake clock by step on every read.
func clock(t *testing.T, step time.Duration) {
	t.Helper()
	orig := now
	t.Cleanup(func() { now = orig })
	cur := orig()
	now = func() time.Time { cur = cur.Add(step); return cur }
}

func TestMaintainReleasesThenExpiresThenSyncs(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"released":0,"cells":0}`, nil }
	h.entities = func(string, map[string]any) (string, error) { return `{"items":[],"next_cursor":null}`, nil }
	maintain(time.Minute)
	c := h.dbCalls()
	if len(c) != 13 || !strings.Contains(c[5].sql, "DELETE FROM sbk_clients") || !strings.Contains(c[7].sql, "DELETE FROM sbk_audit") || !strings.Contains(c[4].sql, "DELETE FROM sbk_webhook_events") || !strings.Contains(c[8].sql, "'expire'") ||
		!strings.Contains(c[9].sql, "SET status = 'void'") || !strings.Contains(c[10].sql, "DELETE FROM sbk_voucher_fails") || !strings.Contains(c[11].sql, "DELETE FROM sbk_vouchers") || !strings.Contains(c[12].sql, "DELETE FROM sbk_vouchers") || !strings.Contains(c[1].sql, "SET status = 'expired'") || !strings.Contains(c[0].sql, "DELETE FROM sbk_holds") || !strings.Contains(c[0].sql, "SKIP LOCKED") ||
		!strings.Contains(c[0].sql, "booking_id IS NULL AND block_id IS NULL") {
		t.Fatalf("calls = %+v", c)
	}
	assertGuardWords(t, c[0].sql)
	assertGuardWords(t, c[1].sql)
	for _, q := range c[4:] {
		assertGuardWords(t, q.sql)
	}
	if len(h.entityCalls) != 2 {
		t.Errorf("entity calls = %d, want 2", len(h.entityCalls))
	}
}

func TestMaintainStopsWhenBudgetIsUsed(t *testing.T) {
	h := newFakeHost(t)
	clock(t, time.Hour)
	maintain(time.Second)
	if len(h.calls) != 0 || len(h.entityCalls) != 0 {
		t.Errorf("calls %+v entities %+v", h.calls, h.entityCalls)
	}
}

func TestMaintainBatchesFullPages(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"released":50,"cells":100}`, nil }
	h.entities = func(string, map[string]any) (string, error) { return `{"items":[],"next_cursor":null}`, nil }
	maintain(time.Minute)
	n := 0
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "DELETE FROM sbk_holds") {
			n++
		}
	}
	if n != expireBatches {
		t.Errorf("%d release batches, want %d", n, expireBatches)
	}
}

func TestMaintainOnlyLogsErrors(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrTimeout, Message: "private detail"}
	}
	h.entities = func(string, map[string]any) (string, error) { return "", errors.New("down") }
	if _, err := guest.Handle(guest.CronExport("maintain"), []byte(`{}`)); err != nil {
		t.Fatalf("cron returned %v", err)
	}
	want := []string{"service-booking maintain expire failed: timeout", "service-booking maintain held failed: timeout",
		"service-booking maintain entries failed: error", "service-booking maintain events failed: timeout",
		"service-booking maintain retention failed: timeout", "service-booking maintain vouchers failed: timeout"}
	if len(h.logs) != len(want) || h.logs[0] != want[0] || h.logs[1] != want[1] || h.logs[2] != want[2] || h.logs[3] != want[3] || h.logs[4] != want[4] || h.logs[5] != want[5] {
		t.Errorf("logs = %v, want %v", h.logs, want)
	}
}
