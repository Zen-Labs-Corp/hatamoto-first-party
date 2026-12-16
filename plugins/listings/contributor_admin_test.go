package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestAdminClaimsOwnerOnly(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"rows":[],"total":0,"counts":{}}`, nil }
	for _, p := range []string{"/admin/claims", "/admin/contributors"} {
		if code, _ := enqGet(t, p, editor, nil); code != http.StatusForbidden {
			t.Errorf("editor GET %s = %d, want 403", p, code)
		}
		if code, _ := enqGet(t, p, nil, nil); code != http.StatusForbidden {
			t.Errorf("no user GET %s = %d, want 403", p, code)
		}
	}
	pv := map[string]string{"id": "4", "action": "approve"}
	if code, _ := enqPost(t, "/admin/claims/{id}/{action}", pv, editor, ""); code != http.StatusForbidden {
		t.Errorf("editor approve = %d, want 403", code)
	}
	pv["action"] = "delete"
	if code, _ := enqPost(t, "/admin/contributors/{id}/{action}", pv, editor, ""); code != http.StatusForbidden {
		t.Errorf("editor delete = %d, want 403", code)
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("a refused request reached the database: %d calls", len(h.dbCalls()))
	}
	if code, _ := enqGet(t, "/admin/claims", owner, map[string][]string{"status": {"all"}}); code != http.StatusBadRequest {
		t.Errorf("status all = %d, want 400", code)
	}
	if code, _ := enqGet(t, "/admin/claims", owner, map[string][]string{"page": {"0"}}); code != http.StatusBadRequest {
		t.Errorf("page 0 = %d, want 400", code)
	}
	assertGuardWords(t, claimsAdminSQL)
	assertGuardWords(t, contributorsAdminSQL)
	assertGuardWords(t, claimInfoSQL)
	assertGuardWords(t, rejectSQL)
	assertGuardWords(t, revokeOneSQL)
}

func TestAdminClaimsListMasksEmail(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return `{"rows":[{"id":4,"email":"jo@example.com","method":"manual","status":"waiting","note":"<b>x</b>","auto":false}],"total":1,"counts":{"waiting":1,"approved":0,"rejected":0}}`, nil
	}
	code, body := enqGet(t, "/admin/claims", owner, nil)
	if code != http.StatusOK {
		t.Fatalf("list = %d", code)
	}
	if strings.Contains(jsonText(body), "jo@example.com") {
		t.Errorf("list leaks the address: %v", body)
	}
	rows, _ := body["rows"].([]any)
	row, _ := rows[0].(map[string]any)
	if row["email"] != "j••••@example.com" || row["note"] != "<b>x</b>" {
		t.Errorf("row = %v", row)
	}
}

func TestAdminClaimActionBadIDAndAction(t *testing.T) {
	newFakeHost(t)
	for _, id := range []string{"0", "abc", "1; drop", "-1", ""} {
		pv := map[string]string{"id": id, "action": "approve"}
		if code, _ := enqPost(t, "/admin/claims/{id}/{action}", pv, owner, ""); code != http.StatusNotFound {
			t.Errorf("claim id %q = %d, want 404", id, code)
		}
		pv["action"] = "delete"
		if code, _ := enqPost(t, "/admin/contributors/{id}/{action}", pv, owner, ""); code != http.StatusNotFound {
			t.Errorf("contributor id %q = %d, want 404", id, code)
		}
	}
	for _, a := range []string{"", "delete", "Approve", "approve/x"} {
		if code, _ := enqPost(t, "/admin/claims/{id}/{action}", map[string]string{"id": "4", "action": a}, owner, ""); code != http.StatusNotFound {
			t.Errorf("claim action %q = %d, want 404", a, code)
		}
	}
	for _, a := range []string{"", "approve", "Delete"} {
		if code, _ := enqPost(t, "/admin/contributors/{id}/{action}", map[string]string{"id": "4", "action": a}, owner, ""); code != http.StatusNotFound {
			t.Errorf("contributor action %q = %d, want 404", a, code)
		}
	}
}

func TestAdminClaimApproveFullAnswers409(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "generate_series") {
			return `{"ok":false,"claim":true,"free":false}`, nil
		}
		return `{"entity_id":"p1","status":"waiting","email":"jo@example.com","entry":"Entry"}`, nil
	}
	code, body := enqPost(t, "/admin/claims/{id}/{action}", map[string]string{"id": "4", "action": "approve"}, owner, "")
	if code != http.StatusConflict || body["error"] != "Every manager place of this entry is taken. Revoke one first." {
		t.Errorf("full approve = %d %v", code, body)
	}
}

func TestAdminClaimActionMissingClaimAnswers409(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return "", errNoRows }
	code, body := enqPost(t, "/admin/claims/{id}/{action}", map[string]string{"id": "9", "action": "reject"}, owner, "")
	if code != http.StatusConflict || body["error"] != "This claim changed; reload." {
		t.Errorf("missing claim = %d %v", code, body)
	}
}

func TestDecisionMailIsNeutral(t *testing.T) {
	m := decisionMail("jo@example.com", "A <b>Shop</b>", "rejected")
	if m.To != "jo@example.com" || !strings.Contains(m.Text, "was declined.") || strings.Contains(m.HTML, "<b>") {
		t.Errorf("mail = %+v", m)
	}
}
