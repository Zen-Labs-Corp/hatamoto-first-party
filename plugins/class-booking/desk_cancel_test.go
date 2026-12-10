package main

import (
	"net/http"
	"testing"
)

func TestDeskCancelBadBody(t *testing.T) {
	h := newFakeHost(t)
	for _, b := range []string{`{"waive":"yes"}`, `{"x":1}`, `[]`} {
		if code, _ := adminPost(t, "/admin/bookings/{id}/cancel", map[string]string{"id": "1"}, asEditor, b); code != http.StatusBadRequest {
			t.Errorf("body %q: %d, want 400", b, code)
		}
	}
	if code, _ := adminPost(t, "/admin/bookings/{id}/cancel", map[string]string{"id": "0"}, asEditor, `{}`); code != http.StatusBadRequest {
		t.Errorf("id 0: %d, want 400", code)
	}
	if len(h.calls) != 0 {
		t.Errorf("%d database calls for a bad request", len(h.calls))
	}
}

func TestCancelSQLGuardWords(t *testing.T) {
	assertGuardWords(t, cancelSQL)
	assertGuardWords(t, deskBookingSQL)
}
