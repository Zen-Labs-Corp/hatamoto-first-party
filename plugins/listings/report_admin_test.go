package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestAdminReportsOwnerOnlyAndBadInput(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"rows":[],"total":0,"counts":{}}`, nil }
	if code, _ := enqGet(t, "/admin/reports", editor, nil); code != http.StatusForbidden {
		t.Errorf("editor GET = %d, want 403", code)
	}
	if code, _ := enqGet(t, "/admin/reports", nil, nil); code != http.StatusForbidden {
		t.Errorf("no user GET = %d, want 403", code)
	}
	for _, action := range []string{"keep", "remove", "ask-proof"} {
		pv := map[string]string{"id": "4", "action": action}
		if code, _ := enqPost(t, "/admin/reports/{id}/{action}", pv, editor, `{"reasons":"a perfectly good reason"}`); code != http.StatusForbidden {
			t.Errorf("editor %s = %d, want 403", action, code)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Fatalf("a refused request reached the database: %d calls", len(h.dbCalls()))
	}
	if code, _ := enqGet(t, "/admin/reports", owner, map[string][]string{"status": {"all"}}); code != http.StatusBadRequest {
		t.Errorf("status all = %d, want 400", code)
	}
	for _, id := range []string{"0", "abc", "1; drop"} {
		if code, _ := enqPost(t, "/admin/reports/{id}/{action}", map[string]string{"id": id, "action": "keep"}, owner, ""); code != http.StatusNotFound {
			t.Errorf("id %q = %d, want 404", id, code)
		}
	}
	if code, _ := enqPost(t, "/admin/reports/{id}/{action}", map[string]string{"id": "4", "action": "hide"}, owner, ""); code != http.StatusNotFound {
		t.Errorf("action hide = %d, want 404", code)
	}
	for _, action := range []string{"keep", "remove"} {
		pv := map[string]string{"id": "4", "action": action}
		for name, body := range map[string]string{"missing": `{}`, "short": `{"reasons":"too short"}`, "empty": ""} {
			if code, _ := enqPost(t, "/admin/reports/{id}/{action}", pv, owner, body); code != http.StatusBadRequest {
				t.Errorf("%s %s = %d, want 400", action, name, code)
			}
		}
	}
	if code, _ := enqPost(t, "/admin/reports/{id}/{action}", map[string]string{"id": "4", "action": "ask-proof"}, owner, `{"message":"`+strings.Repeat("x", 2001)+`"}`); code != http.StatusBadRequest {
		t.Errorf("long message = %d, want 400", code)
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("a refused request reached the database: %d calls", len(h.dbCalls()))
	}
	for _, q := range []string{reportsAdminSQL, reportInfoSQL, decideReportSQL, askProofSQL, removeReviewReportSQL, removeReplyReportSQL} {
		assertGuardWords(t, q)
	}
}

func TestAdminReportsListMasksTheReporter(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return `{"rows":[{"id":4,"target":"review","reason":"fake","details":"Not a customer","from_manager":true,"reporter":"pat@example.com","status":"open","stars":1,"name":"Sam","entry":"Cedar Hall","text":"Bad."}],"total":1,"counts":{"open":1,"decided":0}}`, nil
	}
	code, body := enqGet(t, "/admin/reports", owner, nil)
	if code != http.StatusOK || strings.Contains(jsonText(body), "pat@example.com") {
		t.Fatalf("list = %d %v", code, body)
	}
	if row, _ := body["rows"].([]any)[0].(map[string]any); row["reporter"] != "p***@example.com" || row["from_manager"] != true {
		t.Errorf("row = %v", row)
	}
}

func TestReportMailsCarryTheReasonsAndNoAddress(t *testing.T) {
	m := reportDecisionMail("pat@example.com", "Cedar Hall", "removed", "The text is about another place <b>.", "review")
	if !strings.Contains(m.Text, "The reasons: The text is about another place <b>.") || !strings.Contains(m.HTML, "&lt;b&gt;") || !strings.Contains(m.Text, "it was removed") {
		t.Errorf("mail = %+v", m)
	}
	if k := reportDecisionMail("a@example.com", "Cedar Hall", "kept", "The visit is documented.", "review"); !strings.Contains(k.Text, "it stays as it is") {
		t.Errorf("kept mail = %q", k.Text)
	}
	p := proofRequestMail("sam@example.com", "Cedar Hall", "", "owner@example.com", "review")
	if !strings.Contains(p.Text, "reply to this email with something that shows your visit") || !strings.Contains(p.Text, "owner@example.com") || len(p.Headers) != 0 {
		t.Errorf("proof mail = %+v", p)
	}
}
