package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestEnquiriesKindFilter(t *testing.T) {
	h := listHostWith(t)
	if code, _ := enqGet(t, "/admin/enquiries", owner, map[string][]string{"kind": {"finance"}}); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	c := h.dbCalls()[0]
	assertGuardWords(t, c.sql)
	if len(c.args) != 4 || c.args[3] != "finance" || !strings.Contains(c.sql, "e.kind = $4") {
		t.Errorf("args = %v", c.args)
	}
	if strings.Contains(c.sql, "finance") {
		t.Error("kind is interpolated into the SQL")
	}

	h = listHostWith(t)
	code, _ := enqGet(t, "/admin/enquiries", owner, nil)
	c = h.dbCalls()[0]
	assertGuardWords(t, c.sql)
	if code != http.StatusOK || len(c.args) != 3 || strings.Contains(c.sql, "$4") || !strings.Contains(c.sql, "'kinds'") {
		t.Errorf("unfiltered: %d args = %v", code, c.args)
	}
}

func TestEnquiriesKindRefused(t *testing.T) {
	listHostWith(t)
	if code, _ := enqGet(t, "/admin/enquiries", owner, map[string][]string{"kind": {"Bad Kind"}}); code != http.StatusBadRequest {
		t.Errorf("status %d", code)
	}
}

func TestEnquiriesCSVKindFilter(t *testing.T) {
	h := csvHostWith(t, map[string]any{"name": "Ada"})
	res, _ := serve(enqCSVRequest(owner, "kind", "finance"))
	c := h.dbCalls()[0]
	assertGuardWords(t, c.sql)
	if res.Status != http.StatusOK || len(c.args) != 4 || c.args[3] != "finance" || !strings.Contains(c.sql, "e.kind = $4") {
		t.Errorf("%d args = %v", res.Status, c.args)
	}
}
