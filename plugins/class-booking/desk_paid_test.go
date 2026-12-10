package main

import (
	"net/http"
	"testing"
)

func TestDeskPaidBadMethod(t *testing.T) {
	h := newFakeHost(t)
	for _, b := range []string{``, `{}`, `{"method":"stripe"}`, `{"method":"cash","amount":1}`, `{"method":"CASH"}`} {
		if code, _ := adminPost(t, "/admin/bookings/{id}/paid", map[string]string{"id": "1"}, asEditor, b); code != http.StatusBadRequest {
			t.Errorf("body %q: %d, want 400", b, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d database calls for a bad body", len(h.calls))
	}
}

func TestDeskPaidSQLGuardWords(t *testing.T) { assertGuardWords(t, deskPaidSQL) }
