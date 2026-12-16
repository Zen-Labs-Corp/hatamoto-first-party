package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func query(kv ...string) sdk.HTTPRequest {
	q := map[string][]string{}
	for i := 0; i < len(kv); i += 2 {
		q[kv[i]] = append(q[kv[i]], kv[i+1])
	}
	return sdk.HTTPRequest{Method: http.MethodGet, Pattern: "/admin/inventory", Query: q, User: &sdk.HTTPUser{Role: "owner"}}
}

func TestParseFilter(t *testing.T) {
	long := strings.Repeat("x", 101)
	cases := []struct {
		name string
		r    sdk.HTTPRequest
		want invFilter
		bad  bool
	}{
		{"empty", query(), invFilter{page: 1}, false},
		{"all", query("q", " Orchard ", "status", "for_sale", "market", "sale", "page", "3"),
			invFilter{pattern: "%Orchard%", status: "for_sale", market: "sale", page: 3}, false},
		{"unknown keys ignored", query("zzz", "1", "cursor", "no"), invFilter{page: 1}, false},
		{"first value wins", query("status", "a", "status", "b"), invFilter{status: "a", page: 1}, false},
		{"page 1000", query("page", "1000"), invFilter{page: 1000}, false},
		{"page 0", query("page", "0"), invFilter{}, true},
		{"page 1001", query("page", "1001"), invFilter{}, true},
		{"page text", query("page", "x"), invFilter{}, true},
		{"search too long", query("q", long), invFilter{}, true},
		{"status too long", query("status", strings.Repeat("s", 65)), invFilter{}, true},
		{"market too long", query("market", strings.Repeat("m", 65)), invFilter{}, true},
		{"bad utf8", query("q", "\xff"), invFilter{}, true},
	}
	for _, c := range cases {
		got, msg := parseFilter(c.r)
		if (msg != "") != c.bad || (!c.bad && got != c.want) {
			t.Errorf("%s: got %+v %q", c.name, got, msg)
		}
	}
}

func TestParseFilterEscapesLike(t *testing.T) {
	f, _ := parseFilter(query("q", `50%_off\`))
	if f.pattern != `%50\%\_off\\%` {
		t.Errorf("pattern = %q", f.pattern)
	}
}

func TestInventoryBadFilterIs400(t *testing.T) {
	h := newFakeHost(t)
	res, _ := serve(query("page", "0"))
	if res.Status != http.StatusBadRequest || len(h.dbCalls()) != 0 {
		t.Fatalf("%d %s db %d", res.Status, res.Body, len(h.dbCalls()))
	}
	res, _ = serve(func() sdk.HTTPRequest { r := query("page", "0"); r.Pattern = "/admin/inventory.csv"; return r }())
	if res.Status != http.StatusBadRequest {
		t.Fatalf("csv: %d", res.Status)
	}
}

func TestInventoryAnswer(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `{"items":[],"total":0,"all":0,"statuses":[],"markets":[]}`, nil
	}
	h.settings = `{"currency":"EUR"}`
	res, err := serve(query("q", "row", "status", "sold", "page", "2"))
	if err != nil || res.Status != http.StatusOK || res.Headers["Cache-Control"] != "no-store" {
		t.Fatalf("%d %v", res.Status, err)
	}
	var got struct {
		Items          []any   `json:"items"`
		Page           int     `json:"page"`
		PerPage        int     `json:"per_page"`
		Currency       string  `json:"currency"`
		LastReconciled *string `json:"last_reconciled"`
	}
	if err := json.Unmarshal([]byte(res.Body), &got); err != nil {
		t.Fatal(err)
	}
	if got.Items == nil || got.Page != 2 || got.PerPage != 50 || got.Currency != "EUR" || got.LastReconciled != nil {
		t.Errorf("body = %s", res.Body)
	}
	if !strings.Contains(res.Body, `"items":[]`) {
		t.Errorf("items must be an array: %s", res.Body)
	}
	c := h.dbCalls()[0]
	if c.sql != inventorySQL || len(c.args) != 5 || c.args[0] != "%row%" || c.args[1] != "sold" || c.args[2] != "" || fmt.Sprint(c.args[3]) != "50" || fmt.Sprint(c.args[4]) != "50" {
		t.Errorf("args = %#v", c.args)
	}
}

func TestInventoryLastReconciledFromKV(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"items":[],"total":0,"all":0,"statuses":[],"markets":[]}`, nil }
	h.kv[keyCursor] = json.RawMessage(`{"last_complete_at":"2027-01-01T09:00:00Z"}`)
	res, _ := serve(query())
	if !strings.Contains(res.Body, `"last_reconciled":"2027-01-01T09:00:00Z"`) {
		t.Errorf("body = %s", res.Body)
	}
}

func TestInventorySQLPassesGuard(t *testing.T) {
	assertGuardWords(t, inventorySQL)
	assertGuardWords(t, inventoryCSVSQL)
	if strings.Count(inventorySQL, "$") < 5 {
		t.Error("filters must go through arguments")
	}
}

// TestPGInventory runs the list and CSV statements on a real database.
func TestPGInventory(t *testing.T) {
	openPG(t)
	get := func(r sdk.HTTPRequest) map[string]any {
		t.Helper()
		res, err := serve(r)
		if err != nil || res.Status != http.StatusOK {
			t.Fatalf("%d %v %s", res.Status, err, res.Body)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(res.Body), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	empty := get(query())
	if items, ok := empty["items"].([]any); !ok || len(items) != 0 || empty["total"] != float64(0) {
		t.Fatalf("empty index: %v", empty)
	}
	price := int64(42500000)
	rows := []entryRow{
		{EntityID: "e1", SchemaSlug: "listing", Name: "4 Orchard Row", Status: "for_sale", Market: "sale", PriceMinor: &price, Currency: "GBP", LocationPrecision: "area"},
		{EntityID: "e2", SchemaSlug: "listing", Name: "50%_off Quay", Status: "let", Market: "rent", Currency: "GBP", LocationPrecision: "area"},
		{EntityID: "e3", SchemaSlug: "listing", Name: "7 Quay Street", Status: "for_sale", Market: "sale", Currency: "GBP", LocationPrecision: "area"},
	}
	if err := upsertRows(rows); err != nil {
		t.Fatal(err)
	}
	all := get(query())
	if n := len(all["items"].([]any)); n != 3 || all["total"] != float64(3) || all["all"] != float64(3) {
		t.Fatalf("all: %v", all)
	}
	if s := all["statuses"].([]any); len(s) != 2 || s[0] != "for_sale" {
		t.Errorf("statuses = %v", s)
	}
	if got := get(query("status", "for_sale")); got["total"] != float64(2) || got["all"] != float64(3) {
		t.Errorf("status filter: %v", got)
	}
	if got := get(query("q", "quay", "market", "sale")); got["total"] != float64(1) {
		t.Errorf("q + market filter: %v", got)
	}
	if got := get(query("q", "%")); got["total"] != float64(1) {
		t.Errorf("a percent sign must be literal: %v", got)
	}
	if got := get(query("page", "2")); len(got["items"].([]any)) != 0 || got["total"] != float64(3) {
		t.Errorf("page 2: %v", got)
	}
	first := get(query("status", "for_sale"))["items"].([]any)[0].(map[string]any)
	if first["price_minor"] != float64(42500000) || first["previous_price_minor"] != nil || first["days_listed"] != float64(0) {
		t.Errorf("item = %v", first)
	}
	csvRes, err := serve(csvRequest("status", "for_sale"))
	if err != nil || csvRes.Status != http.StatusOK || !strings.Contains(csvRes.Body, "e1,4 Orchard Row,listing,for_sale,sale,425000,,GBP,") {
		t.Fatalf("csv: %d %v %q", csvRes.Status, err, csvRes.Body)
	}
	if n := strings.Count(csvRes.Body, "\n"); n != 3 {
		t.Errorf("csv lines = %d", n)
	}
}

func TestInventoryEnquiryCounts(t *testing.T) {
	if n := strings.Count(inventorySQL, "lst_enquiries"); n != 3 { // enquiries, booked, kinds
		t.Errorf("inventorySQL reads lst_enquiries %d times, want 3", n)
	}
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `{"items":[{"id":"e1","name":"4 Orchard Row","enquiries":3,"booked":1}],"total":1,"all":1,"statuses":[],"markets":[]}`, nil
	}
	res, _ := serve(query())
	var got struct {
		Items []struct {
			Enquiries int `json:"enquiries"`
			Booked    int `json:"booked"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(res.Body), &got); err != nil || len(got.Items) != 1 || got.Items[0].Enquiries != 3 || got.Items[0].Booked != 1 {
		t.Errorf("body = %s (%v)", res.Body, err)
	}
	assertGuardWords(t, inventorySQL)
}
