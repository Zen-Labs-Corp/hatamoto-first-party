package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestTakeSlotSQLPassesGuard(t *testing.T) {
	assertGuardWords(t, freeExpiredSQL)
	assertGuardWords(t, takeSlotSQL)
	for name, sql := range map[string]string{"free": freeExpiredSQL, "take": takeSlotSQL} {
		if strings.Contains(strings.ToLower(sql), "now()") {
			t.Errorf("%s SQL reads the SQL clock; the Go clock is passed in", name)
		}
	}
}

func TestTakeSlotArgs(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"id":7,"slot":2,"amount_minor":4900,"currency":"GBP"}`, nil }
	at := now()
	until := at.Add(40 * time.Minute)
	who := int64(9)
	got, err := takeSlot(3, "cafes", "p1", &who, false, until, at)
	if err != nil || got.ID != 7 || got.Slot != 2 || got.AmountMinor != 4900 || got.Currency != "GBP" {
		t.Fatalf("takeSlot = %+v, %v", got, err)
	}
	calls := h.dbCalls()
	if len(calls) != 2 {
		t.Fatalf("db calls = %d, want free then take", len(calls))
	}
	if calls[0].sql != freeExpiredSQL || len(calls[0].args) != 3 || calls[0].args[2] != stamp(at) {
		t.Errorf("free call = %+v", calls[0])
	}
	a := calls[1].args
	if len(a) != 9 || a[1] != "cafes" || a[2] != "p1" || a[3] != who || a[4] != "held" || a[5] != false ||
		a[6] != stamp(until) || a[7] != nil || a[8] != stamp(at) {
		t.Errorf("held take args = %#v", a)
	}

	h.calls = nil
	if _, err := takeSlot(3, "site", "p1", nil, true, time.Time{}, at); err != nil {
		t.Fatal(err)
	}
	a = h.dbCalls()[1].args
	if a[3] != nil || a[4] != "active" || a[5] != true || a[6] != nil || a[7] != stamp(at) {
		t.Errorf("comp take args = %#v", a)
	}
}

func TestTakeSlotFullAndAlreadyLive(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `null`, nil }
	if _, err := takeSlot(3, "cafes", "p1", nil, false, now(), now()); !errors.Is(err, errJustTaken) {
		t.Fatalf("full plan: %v, want errJustTaken", err)
	}
	if n := len(planSQLCalls(h, "WITH p AS")); n != 2 {
		t.Errorf("take tries = %d, want 2", n)
	}
}
