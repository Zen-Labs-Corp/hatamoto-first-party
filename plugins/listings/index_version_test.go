package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	sdk "hatamoto.dev/sdk"
)

// tickClock makes now() move one second per call.
func tickClock(t *testing.T) {
	t.Helper()
	orig := now
	tick := time.Unix(1_700_000_000, 0)
	now = func() time.Time { tick = tick.Add(time.Second); return tick }
	t.Cleanup(func() { now = orig })
}

func TestIndexVersionChangesOnWrites(t *testing.T) {
	h := newFakeHost(t)
	tickClock(t)
	rows := []entryRow{{EntityID: "e1"}, {EntityID: "e2"}}
	if err := upsertRows(rows); err != nil {
		t.Fatal(err)
	}
	v1 := indexVersion()
	if v1 == 0 {
		t.Fatal("no version after an upsert")
	}
	if err := upsertRows(rows); err != nil {
		t.Fatal(err)
	}
	v2 := indexVersion()
	if v2 == v1 {
		t.Errorf("version did not change after a second upsert: %d", v2)
	}
	if err := deleteRow("e1"); err != nil {
		t.Fatal(err)
	}
	v3 := indexVersion()
	if v3 == v2 {
		t.Errorf("version did not change after a delete: %d", v3)
	}
	if err := upsertRows(nil); err != nil || indexVersion() != v3 {
		t.Errorf("an empty upsert bumped: %d", indexVersion())
	}
	if len(h.logs) != 0 {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestIndexVersionBumpedAfterPartialUpsert(t *testing.T) {
	h := newFakeHost(t)
	tickClock(t)
	n := 0
	h.answer = func(c call) (string, error) {
		if n++; n == 2 {
			return "", errors.New("db timeout")
		}
		return "null", nil
	}
	big := strings.Repeat("x", maxChunkBytes/2+1)
	rows := []entryRow{{EntityID: "e1", Name: big}, {EntityID: "e2", Name: big}}
	if err := upsertRows(rows); err == nil {
		t.Fatal("upsert error lost")
	}
	if n != 2 {
		t.Fatalf("db calls = %d, want 2 (two chunks)", n)
	}
	if indexVersion() == 0 {
		t.Error("version not bumped after a partly written upsert")
	}
}

func TestIndexVersionNotBumpedOnFailedWrite(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", errors.New("db down") }
	if err := upsertRows([]entryRow{{EntityID: "e1"}}); err == nil {
		t.Error("upsert error lost")
	}
	if err := deleteRow("e1"); err == nil {
		t.Error("delete error lost")
	}
	if got := indexVersion(); got != 0 {
		t.Errorf("version = %d after failed writes", got)
	}
}

func TestIndexVersionKVErrorsAreSilent(t *testing.T) {
	h := newFakeHost(t)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnKVGet || fn == sdk.FnKVSet {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "kv down"}
		}
		return inner(fn, args, out)
	}
	if err := upsertRows([]entryRow{{EntityID: "e1"}}); err != nil {
		t.Errorf("write failed on a kv error: %v", err)
	}
	if err := deleteRow("e1"); err != nil {
		t.Errorf("delete failed on a kv error: %v", err)
	}
	if len(h.logs) != 0 {
		t.Errorf("logs = %v", h.logs)
	}
}
