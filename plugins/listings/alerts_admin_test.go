package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestAlertsAdminOwnerOnly(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return `{"rows":[{"id":4,"email":"jo@example.com","title":"2+ bed","frequency":"daily","status":"active"}],"total":1,"counts":{"pending":0,"active":1}}`, nil
	}
	if code, _ := enqGet(t, "/admin/alerts", editor, nil); code != http.StatusForbidden {
		t.Errorf("editor list = %d, want 403", code)
	}
	if code, _ := enqGet(t, "/admin/alerts", nil, nil); code != http.StatusForbidden {
		t.Errorf("no user list = %d, want 403", code)
	}
	if code, _ := enqPost(t, "/admin/alerts/{id}/delete", map[string]string{"id": "4"}, editor, ""); code != http.StatusForbidden {
		t.Errorf("editor delete = %d, want 403", code)
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("a refused request reached the database: %d calls", len(h.dbCalls()))
	}
	code, body := enqGet(t, "/admin/alerts", owner, nil)
	if code != http.StatusOK {
		t.Fatalf("owner list = %d", code)
	}
	rows, _ := body["rows"].([]any)
	row, _ := rows[0].(map[string]any)
	if row["email"] != "j***@example.com" {
		t.Errorf("email = %v, want masked", row["email"])
	}
	for k := range row {
		if strings.Contains(k, "token") || strings.Contains(k, "hash") {
			t.Errorf("row carries %q", k)
		}
	}
	assertGuardWords(t, alertsAdminSQL)
}

func TestAlertsAdminBadPageAndID(t *testing.T) {
	newFakeHost(t)
	if code, _ := enqGet(t, "/admin/alerts", owner, map[string][]string{"page": {"0"}}); code != http.StatusBadRequest {
		t.Errorf("page 0 = %d", code)
	}
	for _, id := range []string{"0", "abc", "1; drop", "-1"} {
		if code, _ := enqPost(t, "/admin/alerts/{id}/delete", map[string]string{"id": id}, owner, ""); code != http.StatusNotFound {
			t.Errorf("id %q = %d, want 404", id, code)
		}
	}
}

func TestPGAlertsAdminListAndDelete(t *testing.T) {
	e, _ := cronPG(t, 360)
	tok := seedAlert(t, e, alertSeed{email: "jo@example.com", status: "pending", filters: `{"v":1,"path":"","title":"2+ bed","filters":[],"fixed":{},"q":{},"iat":0}`})
	seedAlert(t, e, alertSeed{})
	seed(t, e, `INSERT INTO lst_alert_sends (alert_id, entity_id) SELECT id, 'x' FROM lst_alerts WHERE token = $1`, tok)
	code, body := enqGet(t, "/admin/alerts", owner, nil)
	if code != http.StatusOK || body["total"] != float64(2) {
		t.Fatalf("list = %d %v", code, body)
	}
	counts, _ := body["counts"].(map[string]any)
	if counts["pending"] != float64(1) || counts["active"] != float64(1) {
		t.Errorf("counts = %v", counts)
	}
	if strings.Contains(jsonText(body), "jo@example.com") || strings.Contains(jsonText(body), tok) {
		t.Errorf("list leaks the email or token: %v", body)
	}
	var id string
	if err := dbJSON(`SELECT to_jsonb(id::text) FROM lst_alerts WHERE token = $1`, &id, tok); err != nil {
		t.Fatal(err)
	}
	if code, _ := enqPost(t, "/admin/alerts/{id}/delete", map[string]string{"id": id}, owner, ""); code != http.StatusNoContent {
		t.Fatalf("delete = %d, want 204", code)
	}
	if code, _ := enqPost(t, "/admin/alerts/{id}/delete", map[string]string{"id": id}, owner, ""); code != http.StatusNotFound {
		t.Errorf("second delete = %d, want 404", code)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts`); n != 1 {
		t.Errorf("alerts left = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alert_sends`); n != 0 {
		t.Errorf("sends left = %d", n)
	}
}

func TestPGInventoryCountsAlertMatches(t *testing.T) {
	e, _ := cronPG(t, 360)
	seedEntry(t, e, entrySeed{id: "a1"})
	seedEntry(t, e, entrySeed{id: "a2"})
	seedAlert(t, e, alertSeed{})
	seedAlert(t, e, alertSeed{})
	seed(t, e, `INSERT INTO lst_alert_sends (alert_id, entity_id) SELECT id, 'a1' FROM lst_alerts`)
	code, body := enqGet(t, "/admin/inventory", editor, nil)
	if code != http.StatusOK {
		t.Fatalf("inventory = %d", code)
	}
	got := map[string]float64{}
	for _, it := range body["items"].([]any) {
		m := it.(map[string]any)
		got[m["id"].(string)] = m["alert_matches"].(float64)
	}
	if got["a1"] != 2 || got["a2"] != 0 {
		t.Errorf("alert_matches = %v", got)
	}
	if body["role"] != "editor" {
		t.Errorf("role = %v", body["role"])
	}
}
