package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const goodRule = `{"id":0,"class_id":"c1","instructor_id":"i1","room_id":1,"weekday":1,"start_local":"07:00","duration_minutes":60,"valid_from":"2026-01-05"}`

// ruleHost answers entities.get for the class c1 and the instructor i1 and
// the rule statements and the generator with fixed cells.
func ruleHost(t *testing.T) *fakeHost {
	h := newFakeHost(t)
	h.entities = func(fn string, a map[string]any) (string, error) {
		switch a["id"] {
		case "c1":
			return `{"id":"c1","name":"Vinyasa","schema_slug":"class","status":"published"}`, nil
		case "i1":
			return `{"id":"i1","name":"Ann","schema_slug":"instructor","status":"published"}`, nil
		case "other":
			return `{"id":"other","name":"A page","schema_slug":"page","status":"published"}`, nil
		}
		return "", &sdk.HostError{Code: sdk.ErrNotFound, Message: "not found"}
	}
	h.answer = func(c call) (string, error) {
		switch {
		case c.sql == activeRulesSQL:
			return `[]`, nil
		case strings.Contains(c.sql, "cb_rules"):
			return `{"id":5,"kept":[{"id":9,"starts_at":"2027-01-04T07:00:00Z"}]}`, nil
		}
		return `{"inserted":0}`, nil
	}
	return h
}

func TestRuleSave(t *testing.T) {
	h := ruleHost(t)
	code, body := adminPost(t, "/admin/rules", nil, asEditor, goodRule)
	if code != http.StatusOK || body["id"] != 5.0 {
		t.Fatalf("%d %v", code, body)
	}
	if kept, _ := body["kept"].([]any); len(kept) != 1 {
		t.Errorf("kept = %v", body["kept"])
	}
	// The rule write, then the generator for that rule.
	if len(h.calls) != 2 || !strings.Contains(h.calls[0].sql, "INSERT INTO cb_rules") || h.calls[1].sql != activeRulesSQL || h.calls[1].args[0] != int64(5) {
		t.Fatalf("calls = %+v", h.calls)
	}
	// Names are cached from the entries; the actor is audited.
	a := h.calls[0].args
	if a[1] != "Vinyasa" || a[3] != "Ann" || a[len(a)-2] != "editor" || a[len(a)-1] != "u-editor" {
		t.Errorf("args = %v", a)
	}
	// An update uses the update statement with the id first.
	h.calls = nil
	adminPost(t, "/admin/rules", nil, asOwner, strings.Replace(goodRule, `"id":0`, `"id":5`, 1))
	if !strings.Contains(h.calls[0].sql, "UPDATE cb_rules") || h.calls[0].args[0] != int64(5) {
		t.Errorf("update call = %+v", h.calls[0])
	}
}

func TestRuleSaveRefusals(t *testing.T) {
	ruleHost(t)
	rule := func(from, to string) string { return strings.Replace(goodRule, from, to, 1) }
	if code, _ := adminPost(t, "/admin/rules", nil, asViewer, goodRule); code != http.StatusForbidden {
		t.Errorf("viewer: %d, want 403", code)
	}
	for name, body := range map[string]string{
		"unknown key":      rule(`"id":0`, `"id":0,"x":1`),
		"weekday 0":        rule(`"weekday":1`, `"weekday":0`),
		"weekday 8":        rule(`"weekday":1`, `"weekday":8`),
		"bad time":         rule(`07:00`, `7:00`),
		"hour 24":          rule(`07:00`, `24:00`),
		"short class":      rule(`"duration_minutes":60`, `"duration_minutes":4`),
		"long class":       rule(`"duration_minutes":60`, `"duration_minutes":481`),
		"no room":          rule(`"room_id":1`, `"room_id":0`),
		"capacity 0":       rule(`"room_id":1`, `"room_id":1,"capacity":0`),
		"bad date":         rule(`2026-01-05`, `05.01.2026`),
		"until before":     rule(`"valid_from"`, `"valid_until":"2025-01-01","valid_from"`),
		"unknown class":    rule(`"c1"`, `"nope"`),
		"class wrong type": rule(`"c1"`, `"other"`),
		"unknown teacher":  rule(`"i1"`, `"nope"`),
		"teacher is class": rule(`"i1"`, `"c1"`),
		"no class":         rule(`"class_id":"c1"`, `"class_id":""`),
	} {
		if code, _ := adminPost(t, "/admin/rules", nil, asEditor, body); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
}

// TestRuleSaveOptionalInstructor: no instructor is fine.
func TestRuleSaveOptionalInstructor(t *testing.T) {
	ruleHost(t)
	body := strings.Replace(goodRule, `"instructor_id":"i1",`, "", 1)
	if code, _ := adminPost(t, "/admin/rules", nil, asEditor, body); code != http.StatusOK {
		t.Errorf("%d, want 200", code)
	}
}

// TestRuleSaveHostDown: a host that cannot read entries answers 503 without
// its text, and a generator failure does not fail the save.
func TestRuleSaveHostDown(t *testing.T) {
	h := ruleHost(t)
	h.entities = nil
	res, _ := serve(sdk.HTTPRequest{Method: "POST", Pattern: "/admin/rules", User: asEditor, Body: goodRule})
	if res.Status != http.StatusServiceUnavailable || strings.Contains(res.Body, "host unavailable") {
		t.Errorf("%d %s", res.Status, res.Body)
	}
	h = ruleHost(t)
	good := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == activeRulesSQL {
			return "", &sdk.HostError{Code: sdk.ErrTimeout, Message: "slow"}
		}
		return good(c)
	}
	if code, _ := adminPost(t, "/admin/rules", nil, asEditor, goodRule); code != http.StatusOK {
		t.Errorf("generator failure: %d, want 200", code)
	}
}

func TestRuleDelete(t *testing.T) {
	h := ruleHost(t)
	code, body := adminPost(t, "/admin/rules/{id}/delete", map[string]string{"id": "5"}, asEditor, "")
	if code != http.StatusOK || body["id"] != 5.0 {
		t.Errorf("%d %v", code, body)
	}
	if len(h.calls) != 1 || !strings.Contains(h.calls[0].sql, "SET active = false") || strings.Contains(strings.ToUpper(h.calls[0].sql), "DELETE FROM CB_RULES") {
		t.Errorf("calls = %+v", h.calls)
	}
	for _, id := range []string{"x", "0"} {
		if code, _ := adminPost(t, "/admin/rules/{id}/delete", map[string]string{"id": id}, asEditor, ""); code != http.StatusBadRequest {
			t.Errorf("id %q: %d, want 400", id, code)
		}
	}
	h.answer = func(c call) (string, error) { return `{"id":null,"kept":[]}`, nil }
	if code, _ := adminPost(t, "/admin/rules/{id}/delete", map[string]string{"id": "5"}, asEditor, ""); code != http.StatusNotFound {
		t.Errorf("unknown rule: %d, want 404", code)
	}
}

// TestKeptAndAttentionInLocalTime: the kept and attention lists carry the
// studio-zone day and time, so the page does not print an instant as local.
func TestKeptAndAttentionInLocalTime(t *testing.T) {
	h := ruleHost(t)
	h.settings = `{"timezone":"Europe/Berlin"}`
	// 23:30 UTC on 4 January is 00:30 on the 5th in Berlin.
	h.answer = func(c call) (string, error) {
		switch {
		case c.sql == activeRulesSQL:
			return `[]`, nil
		case strings.HasPrefix(c.sql, "WITH"):
			return `{"id":5,"kept":[{"id":9,"starts_at":"2027-01-04T23:30:00Z"}]}`, nil
		}
		return `{"rooms":[],"rules":[],"sessions":[],"attention":{"rules":[],"sessions":[{"id":9,"starts_at":"2027-01-04T23:30:00Z","rule_changed":true}]}}`, nil
	}
	_, body := adminPost(t, "/admin/rules", nil, asEditor, goodRule)
	kept := body["kept"].([]any)[0].(map[string]any)
	if kept["date"] != "2027-01-05" || kept["start"] != "00:30" {
		t.Errorf("kept = %v", kept)
	}
	_, body = adminGet(t, "/admin/timetable", nil, asEditor, nil)
	att := body["attention"].(map[string]any)["sessions"].([]any)[0].(map[string]any)
	if att["date"] != "2027-01-05" || att["start"] != "00:30" {
		t.Errorf("attention = %v", att)
	}
}
