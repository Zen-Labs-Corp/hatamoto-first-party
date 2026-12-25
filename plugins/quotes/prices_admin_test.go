package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func pricesSettings() settings {
	return settings{Dates: cleanDates(rawDates{ResourceType: "room"})}
}

func pricesRes() []resource {
	return []resource{{Slug: "hall", Name: "Hall"}, {Slug: "lawn", Name: "Lawn"}}
}

func decodeSave(t *testing.T, body string) priceSaveIn {
	t.Helper()
	var in priceSaveIn
	if err := json.Unmarshal([]byte(body), &in); err != nil {
		t.Fatal(err)
	}
	return in
}

func TestCheckPriceSaveAccepts(t *testing.T) {
	in := decodeSave(t, `{"year":2030,
		"seasons":[{"name":"Summer","from":"2030-06-01","to":"2030-08-31"},{"id":7,"name":"Winter","from":"2030-11-01","to":"2030-12-31"}],
		"prices":[{"resource":"hall","season_index":0,"day_group":"sat","amount_minor":250000},{"resource":"lawn","season_id":7,"day_group":"fri","amount_minor":0}],
		"specials":[{"date":"2030-12-25","closed":true,"label":"Closed"},{"date":"2030-12-31","resource":"hall","amount_minor":500000}]}`)
	seasons, prices, specials, msg := checkPriceSave(pricesSettings(), pricesRes(), in)
	if msg != "" || len(seasons) != 2 || len(prices) != 2 || len(specials) != 2 {
		t.Fatalf("msg %q seasons %d prices %d specials %d", msg, len(seasons), len(prices), len(specials))
	}
	if prices[1]["season_index"] != 1 || seasons[1]["id"] != int64(7) {
		t.Errorf("season id 7 not resolved to its index: %v %v", prices[1], seasons[1])
	}
}

func TestCheckPriceSaveRefuses(t *testing.T) {
	season := `"seasons":[{"name":"S","from":"2030-06-01","to":"2030-08-31"}]`
	for name, body := range map[string]string{
		"year":              `{"year":1999}`,
		"season dates":      `{"year":2030,"seasons":[{"name":"S","from":"2030-09-01","to":"2030-08-31"}]}`,
		"season name":       `{"year":2030,"seasons":[{"name":"","from":"2030-06-01","to":"2030-08-31"}]}`,
		"season year":       `{"year":2030,"seasons":[{"name":"S","year":2031,"from":"2030-06-01","to":"2030-08-31"}]}`,
		"season twice":      `{"year":2030,"seasons":[{"id":3,"name":"S","from":"2030-06-01","to":"2030-08-31"},{"id":3,"name":"T","from":"2030-09-01","to":"2030-09-30"}]}`,
		"unknown resource":  `{"year":2030,` + season + `,"prices":[{"resource":"ghost","season_index":0,"day_group":"sat","amount_minor":1}]}`,
		"unknown group":     `{"year":2030,` + season + `,"prices":[{"resource":"hall","season_index":0,"day_group":"xyz","amount_minor":1}]}`,
		"negative price":    `{"year":2030,` + season + `,"prices":[{"resource":"hall","season_index":0,"day_group":"sat","amount_minor":-1}]}`,
		"unknown season":    `{"year":2030,` + season + `,"prices":[{"resource":"hall","season_index":4,"day_group":"sat","amount_minor":1}]}`,
		"price twice":       `{"year":2030,` + season + `,"prices":[{"resource":"hall","season_index":0,"day_group":"sat","amount_minor":1},{"resource":"hall","season_index":0,"day_group":"sat","amount_minor":2}]}`,
		"special no kind":   `{"year":2030,"specials":[{"date":"2030-05-05"}]}`,
		"special two kinds": `{"year":2030,"specials":[{"date":"2030-05-05","closed":true,"amount_minor":5}]}`,
		"special wrong yr":  `{"year":2030,"specials":[{"date":"2031-05-05","closed":true}]}`,
		"special resource":  `{"year":2030,"specials":[{"date":"2030-05-05","resource":"ghost","closed":true}]}`,
		"special twice":     `{"year":2030,"specials":[{"date":"2030-05-05","closed":true},{"date":"2030-05-05","amount_minor":3}]}`,
		"special group":     `{"year":2030,"specials":[{"date":"2030-05-05","day_group":"nope"}]}`,
	} {
		in := decodeSave(t, body)
		if _, _, _, msg := checkPriceSave(pricesSettings(), pricesRes(), in); msg == "" {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestPricesRoutesDatesOff(t *testing.T) {
	h := newFakeHost(t)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		r := req(owner, "", `{"year":2030}`)
		r.Method, r.Pattern = method, "/admin/prices"
		resp, err := serve(r)
		if err != nil || resp.Status != http.StatusNotFound {
			t.Errorf("%s with dates off: %d, %v", method, resp.Status, err)
		}
	}
	if len(h.dbCalls()) != 0 || len(h.lists) != 0 {
		t.Errorf("dates off made db or entity calls: %d %d", len(h.dbCalls()), len(h.lists))
	}
}

func TestPricesPostRefusesBadBody(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"resource_type":"room"}`
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "resources_cache") {
			return `[{"slug":"hall","name":"Hall","covers":[]}]`, nil
		}
		return "null", nil
	}
	for _, body := range []string{`{"year":2030,"bogus":1}`, `{"year":2030,"seasons":[{"name":"S","from":"x","to":"y"}]}`, `not json`} {
		r := req(owner, "", body)
		r.Method, r.Pattern = http.MethodPost, "/admin/prices"
		if resp, _ := serve(r); resp.Status != http.StatusBadRequest {
			t.Errorf("body %q: status %d, want 400", body, resp.Status)
		}
	}
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "INSERT INTO seasons") {
			t.Error("a refused save reached the write")
		}
	}
}

func TestPriceSaveSQLShape(t *testing.T) {
	if strings.Contains(priceSaveSQL, ";") || !strings.HasPrefix(priceSaveSQL, "WITH") {
		t.Error("priceSaveSQL must be one WITH statement")
	}
	for _, w := range migrationWord.FindAllString(strings.ToLower(priceSaveSQL), -1) {
		if migrationGuardWords[w] || strings.HasPrefix(w, "pg_") {
			t.Errorf("priceSaveSQL holds the refused word %q", w)
		}
	}
}
