package main

import (
	"net/http"
	"testing"
)

func TestCustomerDeleteEditorForbidden(t *testing.T) {
	h := newFakeHost(t)
	code, _ := adminPost(t, "/admin/customers/{id}/delete", map[string]string{"id": "1"}, asEditor, `{"confirm":"delete"}`)
	if code != http.StatusForbidden {
		t.Errorf("editor: %d, want 403", code)
	}
	if len(h.calls) != 0 {
		t.Errorf("%d database calls before the refusal", len(h.calls))
	}
}

func TestCustomerDeleteNeedsConfirm(t *testing.T) {
	h := newFakeHost(t)
	for _, b := range []string{``, `{}`, `{"confirm":"yes"}`, `{"confirm":"delete","x":1}`} {
		if code, _ := adminPost(t, "/admin/customers/{id}/delete", map[string]string{"id": "1"}, asOwner, b); code != http.StatusBadRequest {
			t.Errorf("body %q: %d, want 400", b, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d database calls for refused bodies", len(h.calls))
	}
}
