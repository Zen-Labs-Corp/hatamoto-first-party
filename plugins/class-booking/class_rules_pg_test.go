package main

import (
	"net/http"
	"testing"
)

// TestPGClassRules saves, changes and clears a rule through the routes.
func TestPGClassRules(t *testing.T) {
	e := pgStudio(t)
	mustPost(t, "/admin/class-rules", nil, `{"class_id":"c1","booking":"none","who":"tiers","tiers":["gold","basic"],"included_tiers":["gold"]}`)
	var tiers, included string
	row := func() (string, string, string, string) {
		var booking, who string
		if err := e.pool.QueryRow(t.Context(), "SELECT booking, who, tiers::text, included_tiers::text FROM "+e.schema+".cb_class_rules WHERE class_id = 'c1'").Scan(&booking, &who, &tiers, &included); err != nil {
			t.Fatal(err)
		}
		return booking, who, tiers, included
	}
	if b, w, ti, in := row(); b != "none" || w != "tiers" || ti != "{basic,gold}" || in != "{gold}" {
		t.Errorf("stored %s %s %s %s", b, w, ti, in)
	}
	mustPost(t, "/admin/class-rules", nil, `{"class_id":"c1","booking":"open","who":"members","tiers":["basic"],"included_tiers":[]}`)
	if b, w, ti, in := row(); b != "open" || w != "members" || ti != "{}" || in != "{}" {
		t.Errorf("after update %s %s %s %s", b, w, ti, in)
	}
	code, out := adminGet(t, "/admin/class-rules", nil, asEditor, nil)
	if rules, _ := out["rules"].([]any); code != http.StatusOK || len(rules) != 1 {
		t.Errorf("get: %d %v", code, out)
	}
	mustPost(t, "/admin/class-rules", nil, `{"class_id":"c1","booking":"open","who":"everyone","min_age":6,"max_age":12}`)
	var lo, hi int
	if err := e.pool.QueryRow(t.Context(), "SELECT min_age, max_age FROM "+e.schema+".cb_class_rules WHERE class_id = 'c1'").Scan(&lo, &hi); err != nil || lo != 6 || hi != 12 {
		t.Errorf("stored ages %d..%d (%v), want 6..12", lo, hi, err)
	}
	if _, out := adminGet(t, "/admin/class-rules", nil, asEditor, nil); out["rules"].([]any)[0].(map[string]any)["min_age"] != 6.0 {
		t.Errorf("get lacks min_age: %v", out)
	}
	mustPost(t, "/admin/class-rules", nil, `{"class_id":"c1","booking":"open","who":"everyone"}`)
	if n := count(t, e, "SELECT count(*) FROM cb_class_rules"); n != 0 {
		t.Errorf("%d rules after saving the default, want 0", n)
	}
}
