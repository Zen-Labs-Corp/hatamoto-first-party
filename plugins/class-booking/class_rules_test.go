package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestClassRuleSave(t *testing.T) {
	h := newFakeHost(t)
	for _, u := range []string{"editor", "owner"} {
		user := asEditor
		if u == "owner" {
			user = asOwner
		}
		code, body := adminPost(t, "/admin/class-rules", nil, user, `{"class_id":"c1","booking":"open","who":"tiers","tiers":["gold","basic","gold"],"included_tiers":["gold"]}`)
		if code != http.StatusOK || body["ok"] != true {
			t.Errorf("%s: %d %v", u, code, body)
		}
	}
	last := h.calls[len(h.calls)-1]
	if !strings.Contains(last.sql, "INSERT INTO cb_class_rules") || last.args[3].([]string)[0] != "basic" || len(last.args[3].([]string)) != 2 {
		t.Errorf("saved %q %v: want an upsert with sorted, unique tiers", last.sql, last.args)
	}
	assertGuardWords(t, last.sql)
	if code, _ := adminPost(t, "/admin/class-rules", nil, asViewer, `{"class_id":"c1","booking":"none","who":"everyone"}`); code != http.StatusForbidden {
		t.Errorf("viewer: %d, want 403", code)
	}
	if code, _ := adminGet(t, "/admin/class-rules", nil, asViewer, nil); code != http.StatusForbidden {
		t.Errorf("viewer get: %d, want 403", code)
	}
}

func TestClassRuleDefaultDeletes(t *testing.T) {
	h := newFakeHost(t)
	code, _ := adminPost(t, "/admin/class-rules", nil, asEditor, `{"class_id":"c1","booking":"open","who":"everyone","tiers":[],"included_tiers":[]}`)
	if code != http.StatusOK || len(h.calls) != 1 || !strings.HasPrefix(h.calls[0].sql, "DELETE FROM cb_class_rules") {
		t.Errorf("%d %v: want one delete", code, h.calls)
	}
}

func TestClassRuleValidation(t *testing.T) {
	h := newFakeHost(t)
	many := `"` + strings.Join(manyTiers(33), `","`) + `"`
	for name, body := range map[string]string{
		"unknown key":      `{"class_id":"c1","booking":"open","who":"everyone","x":1}`,
		"no class":         `{"class_id":"","booking":"open","who":"everyone"}`,
		"class too long":   `{"class_id":"` + strings.Repeat("a", 65) + `","booking":"open","who":"everyone"}`,
		"control char":     `{"class_id":"a\u0007","booking":"open","who":"everyone"}`,
		"bad booking":      `{"class_id":"c1","booking":"closed","who":"everyone"}`,
		"bad who":          `{"class_id":"c1","booking":"open","who":"nobody"}`,
		"tiers w/o tier":   `{"class_id":"c1","booking":"open","who":"tiers","tiers":[]}`,
		"bad slug":         `{"class_id":"c1","booking":"open","who":"tiers","tiers":["Gold"]}`,
		"bad included":     `{"class_id":"c1","booking":"open","who":"everyone","included_tiers":["a b"]}`,
		"too many tiers":   `{"class_id":"c1","booking":"open","who":"tiers","tiers":[` + many + `]}`,
		"too many include": `{"class_id":"c1","booking":"open","who":"everyone","included_tiers":[` + many + `]}`,
		"age below 0":      `{"class_id":"c1","booking":"open","who":"everyone","min_age":-1}`,
		"age above 120":    `{"class_id":"c1","booking":"open","who":"everyone","max_age":121}`,
		"min above max":    `{"class_id":"c1","booking":"open","who":"everyone","min_age":9,"max_age":8}`,
		"age not a number": `{"class_id":"c1","booking":"open","who":"everyone","min_age":"x"}`,
		"not json":         `nope`,
	} {
		if code, _ := adminPost(t, "/admin/class-rules", nil, asEditor, body); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("a refused rule reached the database: %v", h.calls)
	}
}

func manyTiers(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "t" + strings.Repeat("a", i%5) + string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	return out
}

func TestClassRulesGet(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return `[{"class_id":"c1","booking":"none","who":"members","tiers":[],"included_tiers":["gold"]}]`, nil
	}
	h.entities = func(string, map[string]any) (string, error) {
		return `{"items":[{"id":"c1","name":"Vinyasa","status":"published"}]}`, nil
	}
	code, body := adminGet(t, "/admin/class-rules", nil, asEditor, nil)
	rules, _ := body["rules"].([]any)
	classes, _ := body["classes"].([]any)
	if code != http.StatusOK || len(rules) != 1 || len(classes) != 1 || body["classes_unavailable"] != nil {
		t.Errorf("%d %v", code, body)
	}
	h.entities = nil
	_, body = adminGet(t, "/admin/class-rules", nil, asEditor, nil)
	if body["classes_unavailable"] != true || len(body["rules"].([]any)) != 1 {
		t.Errorf("classes down: %v", body)
	}
}

func TestClassRulesUIPinned(t *testing.T) {
	if html := uiFile(t, "index.html"); !strings.Contains(html, `src="classrules.js"`) {
		t.Error("index.html does not load classrules.js")
	}
	if app := uiFile(t, "app.js"); !strings.Contains(app, "openClassRules()") {
		t.Error("the Timetable tab does not open the booking rules panel")
	}
	if js := uiFile(t, "classrules.js"); !strings.Contains(js, "Sign-in mode: site") {
		t.Error("the panel does not say which rules need the site sign-in")
	}
}

func TestClassRuleAge(t *testing.T) {
	h := newFakeHost(t)
	code, body := adminPost(t, "/admin/class-rules", nil, asEditor, `{"class_id":"c1","booking":"open","who":"everyone","min_age":0,"max_age":120}`)
	if code != http.StatusOK || body["ok"] != true {
		t.Fatalf("ages 0..120: %d %v", code, body)
	}
	last := h.calls[len(h.calls)-1]
	lo, _ := last.args[5].(*int)
	hi, _ := last.args[6].(*int)
	if !strings.Contains(last.sql, "INSERT INTO cb_class_rules") || lo == nil || *lo != 0 || hi == nil || *hi != 120 {
		t.Errorf("saved %q %v: want the ages as args 6 and 7", last.sql, last.args)
	}
	if code, _ := adminPost(t, "/admin/class-rules", nil, asEditor, `{"class_id":"c1","booking":"open","who":"everyone","min_age":5}`); code != http.StatusOK {
		t.Errorf("only a lowest age: %d", code)
	}
	if h.calls[len(h.calls)-1].args[6].(*int) != nil {
		t.Error("an unset oldest age was not sent as null")
	}
	five := 5
	if (classRule{Booking: "open", Who: "everyone", MinAge: &five}).isDefault() {
		t.Error("a rule with an age is the default")
	}
	if !(classRule{Booking: "open", Who: "everyone"}).isDefault() {
		t.Error("a plain rule is not the default")
	}
}
