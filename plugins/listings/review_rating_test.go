package main

import (
	"strings"
	"testing"
)

func TestRatingText(t *testing.T) {
	for avg, want := range map[float64]string{4.25: "4.3", 4.24: "4.2", 1: "1.0", 5.4: "5.0", -1: "0.0", 3.05: "3.1"} {
		if got := ratingText(avg); got != want {
			t.Errorf("ratingText(%v) = %q, want %q", avg, got, want)
		}
	}
	if ratingValue(4.25) != 4.3 {
		t.Errorf("ratingValue(4.25) = %v", ratingValue(4.25))
	}
	for avg, want := range map[float64]string{4.25: "★★★★☆", 1: "★☆☆☆☆", 5: "★★★★★", 2.5: "★★★☆☆"} {
		if got := starsText(avg); got != want {
			t.Errorf("starsText(%v) = %q, want %q", avg, got, want)
		}
	}
}

func TestSyncRatingSQLShape(t *testing.T) {
	assertGuardWords(t, syncRatingSQL)
	if strings.Contains(syncRatingSQL, ";") || !strings.Contains(syncRatingSQL, "status = 'published'") ||
		!strings.Contains(syncRatingSQL, "UPDATE lst_entries") {
		t.Errorf("syncRatingSQL = %s", syncRatingSQL)
	}
}

func TestSyncRatingRunsOneStatement(t *testing.T) {
	h := newFakeHost(t)
	syncRating("e1")
	calls := h.dbCalls()
	if len(calls) != 1 || calls[0].sql != syncRatingSQL {
		t.Fatalf("calls = %+v", calls)
	}
}
