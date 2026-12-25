package main

import (
	"encoding/json"
	"net/http"
	"testing"
)

func pricesCall(t *testing.T, method, query, body string) map[string]any {
	t.Helper()
	r := req(owner, "", body)
	r.Method, r.Pattern = method, "/admin/prices"
	if query != "" {
		r.Query = map[string][]string{}
		for _, kv := range splitQuery(query) {
			r.Query[kv[0]] = []string{kv[1]}
		}
	}
	resp, err := serve(r)
	if err != nil || resp.Status != http.StatusOK {
		t.Fatalf("%s %s = %d %s, %v", method, query, resp.Status, resp.Body, err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(resp.Body), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func splitQuery(q string) [][2]string {
	var out [][2]string
	for _, p := range splitOn(q, '&') {
		kv := splitOn(p, '=')
		out = append(out, [2]string{kv[0], kv[1]})
	}
	return out
}

func splitOn(s string, sep byte) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == sep {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// ISC-9, path 4: the quote hire line is the price the resolver gives for the
// saved data; the save replaces one year and leaves the others.
func TestPGPricesSaveAndLookup(t *testing.T) {
	e := openPG(t)
	e.settings = `{"resource_type":"room"}`
	seedResources(t, e)
	seed(t, e, `INSERT INTO seasons (name, year, "from", "to") VALUES ('Next year', 2031, '2031-01-01', '2031-12-31')`)

	pricesCall(t, "POST", "", `{"year":2030,
		"seasons":[{"name":"Year","from":"2030-01-01","to":"2030-12-31"},{"name":"Peak","from":"2030-07-01","to":"2030-07-31"}],
		"prices":[{"resource":"hall","season_index":0,"day_group":"sat","amount_minor":250000},
		          {"resource":"hall","season_index":1,"day_group":"sat","amount_minor":300000},
		          {"resource":"lawn","season_index":0,"day_group":"sat","amount_minor":50000}],
		"specials":[{"date":"2030-12-25","closed":true,"label":"Closed"},{"date":"2030-12-31","resource":"hall","amount_minor":500000}]}`)
	if n := count(t, e, `SELECT count(*) FROM seasons WHERE year = 2030`); n != 2 {
		t.Fatalf("seasons = %d, want 2", n)
	}

	// The lookup equals the resolver on the loaded book (2030-07-06 is a Saturday).
	s := guardSettings()
	book, err := loadPriceBook(s, "2030-01-01", "2030-12-31")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		res, day string
		amount   float64
		has      bool
	}{{"hall", "2030-07-06", 300000, true}, {"hall", "2030-03-02", 250000, true}, {"lawn", "2030-03-02", 50000, true},
		{"hall", "2030-12-31", 500000, true}, {"hall", "2030-03-04", 0, false}} {
		got := pricesCall(t, "GET", "resource="+c.res+"&date="+c.day, "")
		want := priceFor(book, c.res, c.day)
		if got["amount_minor"] != c.amount || got["has"] != c.has || want.Amount != int64(c.amount) || want.Has != c.has {
			t.Errorf("%s %s: reply %v, resolver %+v, want %v/%v", c.res, c.day, got, want, c.amount, c.has)
		}
		if c.has && got["line"] == nil {
			t.Errorf("%s %s: no quote line", c.res, c.day)
		}
	}
	if got := pricesCall(t, "GET", "resource=hall&date=2030-12-25", ""); got["closed"] != true || got["line"] != nil {
		t.Errorf("closed day reply = %v", got)
	}

	// Save again with the ids from the view: drop Peak and the lawn price,
	// move the New Year price, and leave 2031 alone.
	view := pricesCall(t, "GET", "year=2030", "")
	if cur, _ := view["currency"].(string); len(cur) != 3 {
		t.Errorf("currency = %v, want the settings currency for the money fields", view["currency"])
	}
	seasons := view["seasons"].([]any)
	var yearID float64
	for _, sn := range seasons {
		if m := sn.(map[string]any); m["name"] == "Year" {
			yearID = m["id"].(float64)
		}
	}
	body, _ := json.Marshal(map[string]any{"year": 2030,
		"seasons":  []map[string]any{{"id": yearID, "name": "Whole year", "from": "2030-01-01", "to": "2030-12-31"}},
		"prices":   []map[string]any{{"resource": "hall", "season_id": yearID, "day_group": "sat", "amount_minor": 260000}},
		"specials": []map[string]any{{"date": "2030-12-31", "resource": "hall", "amount_minor": 600000}}})
	pricesCall(t, "POST", "", string(body))
	if n := count(t, e, `SELECT count(*) FROM seasons WHERE year = 2030 AND id = $1 AND name = 'Whole year'`, int64(yearID)); n != 1 {
		t.Error("season was not kept under its id")
	}
	if n := count(t, e, `SELECT count(*) FROM seasons WHERE year = 2030`); n != 1 {
		t.Errorf("2030 seasons = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM date_prices`); n != 1 {
		t.Errorf("prices = %d, want 1 (hall sat updated, others gone)", n)
	}
	if n := count(t, e, `SELECT amount_minor FROM date_prices WHERE resource = 'hall'`); n != 260000 {
		t.Errorf("hall price = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM special_dates`); n != 1 {
		t.Errorf("specials = %d, want 1", n)
	}
	if n := count(t, e, `SELECT amount_minor FROM special_dates`); n != 600000 {
		t.Errorf("special amount = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM seasons WHERE year = 2031`); n != 1 {
		t.Error("another year's season was touched")
	}

	// A season id of another year is not taken over.
	other := count(t, e, `SELECT id FROM seasons WHERE year = 2031`)
	body, _ = json.Marshal(map[string]any{"year": 2030,
		"seasons": []map[string]any{{"id": other, "name": "Hijack", "from": "2030-01-01", "to": "2030-02-01"}},
		"prices":  []map[string]any{{"resource": "hall", "season_index": 0, "day_group": "sat", "amount_minor": 1}}})
	r := req(owner, "", string(body))
	r.Method, r.Pattern = "POST", "/admin/prices"
	if resp, _ := serve(r); resp.Status != http.StatusOK && resp.Status != http.StatusServiceUnavailable {
		t.Errorf("hijack status %d", resp.Status)
	}
	if n := count(t, e, `SELECT count(*) FROM seasons WHERE id = $1 AND name = 'Next year' AND year = 2031`, other); n != 1 {
		t.Error("a season of another year was changed")
	}
	if n := count(t, e, `SELECT count(*) FROM date_prices WHERE season_id = $1`, other); n != 0 {
		t.Error("a price was attached to a season of another year")
	}
}
