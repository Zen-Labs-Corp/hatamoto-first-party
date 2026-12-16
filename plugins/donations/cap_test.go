package main

import (
	"errors"
	"strconv"
	"testing"
	"time"
)

func TestSessionCap(t *testing.T) {
	h := newFakeHost(t)
	for i, want := range []bool{false, false, true, true} {
		got, err := sessionCapReached(2)
		if err != nil || got != want {
			t.Fatalf("call %d: %v, %v; want %v", i+1, got, err, want)
		}
	}
	key := "cap:" + strconv.FormatInt(now().Unix()/60, 10)
	if string(h.kv[key]) != `"2"` || h.kvTTL[key] != 120 {
		t.Errorf("kv %v ttl %v", h.kv, h.kvTTL)
	}
}

func TestSessionCapNewMinuteResets(t *testing.T) {
	newFakeHost(t)
	orig := now
	t.Cleanup(func() { now = orig })
	for range 2 {
		if capped, _ := sessionCapReached(2); capped {
			t.Fatal("capped too early")
		}
	}
	if capped, _ := sessionCapReached(2); !capped {
		t.Fatal("third call in the minute is not capped")
	}
	now = func() time.Time { return orig().Add(61 * time.Second) }
	if capped, err := sessionCapReached(2); capped || err != nil {
		t.Fatalf("next minute: %v, %v", capped, err)
	}
}

func TestSessionCapKVError(t *testing.T) {
	newFakeHost(t)
	inner := callHost
	t.Cleanup(func() { callHost = inner })
	callHost = func(string, any, any) error { return errors.New("kv down") }
	if capped, err := sessionCapReached(1); capped || err == nil {
		t.Fatalf("got %v, %v; want false and an error", capped, err)
	}
}
