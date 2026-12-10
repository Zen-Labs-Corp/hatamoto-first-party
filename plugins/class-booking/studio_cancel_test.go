package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestStudioCancelRoles(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `{"found":true,"cancelled":true,"bookings":3,"credits":2,"mails":2}`, nil
	}
	id := map[string]string{"id": "3"}
	code, out := adminPost(t, "/admin/sessions/{id}/cancel", id, asEditor, "")
	if code != http.StatusOK || out["bookings"] != float64(3) || out["credits"] != float64(2) || out["mails"] != float64(2) {
		t.Errorf("editor: %d %v", code, out)
	}
	if a := h.calls[0].args; len(a) != 3 || a[0] != int64(3) || a[1] != "editor" {
		t.Errorf("args %v", a)
	}
	if code, _ := adminPost(t, "/admin/sessions/{id}/cancel", id, asOwner, ""); code != http.StatusOK {
		t.Errorf("owner: %d", code)
	}
	if code, _ := adminPost(t, "/admin/sessions/{id}/cancel", id, asViewer, ""); code != http.StatusForbidden {
		t.Errorf("viewer: %d", code)
	}
	if code, _ := adminPost(t, "/admin/sessions/{id}/cancel", id, nil, ""); code != http.StatusForbidden {
		t.Errorf("no user: %d", code)
	}
	if code, _ := adminPost(t, "/admin/sessions/{id}/cancel", map[string]string{"id": "x"}, asEditor, ""); code != http.StatusBadRequest {
		t.Errorf("bad id: %d", code)
	}
}

func TestStudioCancelNotFound(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"found":false,"cancelled":false}`, nil }
	if code, _ := adminPost(t, "/admin/sessions/{id}/cancel", map[string]string{"id": "3"}, asEditor, ""); code != http.StatusNotFound {
		t.Errorf("%d, want 404", code)
	}
}

func TestStudioCancelAlready(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"found":true,"cancelled":false,"bookings":0}`, nil }
	code, out := adminPost(t, "/admin/sessions/{id}/cancel", map[string]string{"id": "3"}, asEditor, "")
	if code != http.StatusOK || out["cancelled"] != false || out["already"] != true {
		t.Errorf("%d %v", code, out)
	}
}

func TestStudioCancelSQLShape(t *testing.T) {
	assertGuardWords(t, studioCancelSQL)
	if strings.Contains(strings.ToLower(studioCancelSQL), "delete from cb_bookings") || strings.Contains(strings.ToLower(studioCancelSQL), "update cb_credits") {
		t.Error("deletes bookings or edits the ledger")
	}
	if !strings.Contains(studioCancelSQL, "claim_seq = claim_seq + 1") {
		t.Error("claim_seq is not bumped")
	}
}
