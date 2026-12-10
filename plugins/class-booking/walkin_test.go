package main

import (
	"net/http"
	"testing"
)

func TestWalkinAddAnywayOwnerOnly(t *testing.T) {
	h := newFakeHost(t)
	code, body := adminPost(t, "/admin/sessions/{id}/walkin", map[string]string{"id": "1"}, asEditor, `{"customer_id":1,"add_anyway":true}`)
	if code != http.StatusForbidden {
		t.Errorf("editor add_anyway: %d %v, want 403", code, body)
	}
	if len(h.calls) != 0 {
		t.Errorf("%d database calls before the refusal", len(h.calls))
	}
}

func TestWalkinBadBody(t *testing.T) {
	newFakeHost(t)
	for _, b := range []string{``, `{}`, `{"customer_id":0}`, `{"customer_id":"1"}`, `{"customer_id":1,"x":2}`, `{"customer_id":9007199254740993}`} {
		if code, _ := adminPost(t, "/admin/sessions/{id}/walkin", map[string]string{"id": "1"}, asEditor, b); code != http.StatusBadRequest {
			t.Errorf("body %q: %d, want 400", b, code)
		}
	}
	if code, _ := adminPost(t, "/admin/sessions/{id}/walkin", map[string]string{"id": "0"}, asEditor, `{"customer_id":1}`); code != http.StatusBadRequest {
		t.Errorf("session 0: %d, want 400", code)
	}
}

func TestBookSQLDeskGuardWords(t *testing.T) { assertGuardWords(t, bookSQL) }
