package main

import (
	"strings"
	"testing"
)

func freeCalls(h *rsvpHost, prefix string) int {
	n := 0
	for _, c := range h.writes {
		if strings.Contains(c.sql, prefix) {
			n++
		}
	}
	return n
}

// A free booking behind a full counter is refused with 429 and holds nothing.
func TestFreeBookingOverCapIsRefused(t *testing.T) {
	h := rsvpSlotHost(t)
	h.freeFull = true
	code, body := rsvpJSON(t, h, map[string]any{"slot": 3, "items": items(5, 2)})
	if code != 429 || body["error"] != "free_cap" {
		t.Fatalf("%d %v", code, body)
	}
	if len(h.wrote("INSERT INTO orders")) != 0 {
		t.Error("an order was written over the cap")
	}
}

// A booking that works counts once per counter; one that does not gives the count back.
func TestFreeBookingCountsOnlyWhenBooked(t *testing.T) {
	h := rsvpSlotHost(t)
	if code, body := rsvpJSON(t, h, map[string]any{"slot": 3, "items": items(5, 2)}); code != 200 {
		t.Fatalf("%d %v", code, body)
	}
	if n := freeCalls(h, "INSERT INTO free_clients"); n != 1 { // no client keys in the test request: the token only
		t.Errorf("counted %d times", n)
	}
	if n := freeCalls(h, "UPDATE free_clients"); n != 0 {
		t.Errorf("gave back %d on a booking that worked", n)
	}
	h = rsvpSlotHost(t)
	if code, _ := rsvpJSON(t, h, map[string]any{"slot": 3, "items": items(6, 1)}); code == 200 { // a priced line is no RSVP
		t.Fatal("a priced line was booked")
	}
	if n := freeCalls(h, "UPDATE free_clients"); n != 1 {
		t.Errorf("gave back %d times after a refusal, want 1", n)
	}
}
