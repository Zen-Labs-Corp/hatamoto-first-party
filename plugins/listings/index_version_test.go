package main

import (
	"errors"
	"testing"

	sdk "hatamoto.dev/sdk"
)

func TestIndexVersionBumpsOnWrites(t *testing.T) {
	h := newFakeHost(t)
	rows := []entryRow{{EntityID: "e1"}, {EntityID: "e2"}}
	if err := upsertRows(rows); err != nil {
		t.Fatal(err)
	}
	if got := indexVersion(); got != 1 {
		t.Errorf("after one upsert = %d, want 1", got)
	}
	if err := upsertRows(rows); err != nil {
		t.Fatal(err)
	}
	if got := indexVersion(); got != 2 {
		t.Errorf("after two upserts = %d, want 2", got)
	}
	if err := deleteRow("e1"); err != nil {
		t.Fatal(err)
	}
	if got := indexVersion(); got != 3 {
		t.Errorf("after delete = %d, want 3", got)
	}
	if err := upsertRows(nil); err != nil || indexVersion() != 3 {
		t.Errorf("an empty upsert bumped: %d", indexVersion())
	}
	if len(h.logs) != 0 {
		t.Errorf("logs = %v", h.logs)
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
