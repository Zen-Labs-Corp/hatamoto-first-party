package main

import (
	"strings"
	"testing"
)

func TestSpacesSQL(t *testing.T) {
	for _, want := range []string{"'booked'", "'attended'", "'no_show'", "status = 'held'", "hold_expires_at > now()", "sum(b.attendee_count)"} {
		if !strings.Contains(takenExpr, want) {
			t.Errorf("takenExpr lacks %s", want)
		}
	}
	for _, bad := range []string{"'cancelled'", "'late_cancelled'", "'cancelled_by_studio'"} {
		if strings.Contains(takenExpr, bad) {
			t.Errorf("takenExpr counts %s", bad)
		}
	}
	if strings.Contains(takenExpr, "count(*)") {
		t.Error("takenExpr counts bookings, not attendees")
	}
	if !strings.Contains(spacesLeftExpr, "GREATEST(") {
		t.Error("spacesLeftExpr can go below zero")
	}
	assertGuardWords(t, spacesLeftExpr)
}

func TestSpacesText(t *testing.T) {
	for left, want := range map[int]string{0: "Full", 1: "1 left", 3: "3 left", -1: "Full"} {
		if got := spacesText(left); got != want {
			t.Errorf("spacesText(%d) = %q, want %q", left, got, want)
		}
	}
}
