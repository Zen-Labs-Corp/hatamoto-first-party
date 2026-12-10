package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestMinorText(t *testing.T) {
	cases := map[int64]string{0: "0", 42500000: "425000", 115050: "1150.50", 5: "0.05", 12345: "123.45", 100: "1"}
	for in, want := range cases {
		if got := minorText(i64(in)); got != want {
			t.Errorf("minorText(%d) = %q, want %q", in, got, want)
		}
	}
	if minorText(nil) != "" {
		t.Error("nil must be an empty cell")
	}
}

func TestInventoryCSV(t *testing.T) {
	rows := []csvEntry{
		{ID: "e1", Name: "=SUM(1)", SchemaSlug: "listing", Status: "for_sale", Market: "sale", PriceMinor: i64(42500000), PreviousMinor: i64(115050),
			Currency: "GBP", PriceChangedAt: "2027-01-01T13:00:00+01:00", ListedAt: "2026-12-01T00:00:00+00:00", DaysListed: 31, UpdatedAt: "2027-01-01T12:00:00Z"},
		{ID: "e2", Name: "+1", SchemaSlug: "listing", Status: "let", Market: "rent", Currency: "GBP", ListedAt: "2026-12-01T00:00:00Z", UpdatedAt: "2027-01-01T12:00:00Z"},
		{ID: "e3", Name: `Flat 2, "The Maltings"`, ListedAt: "2026-12-01T00:00:00Z"},
	}
	body, fits, err := inventoryCSV(rows, maxCSVBytes)
	if err != nil || !fits {
		t.Fatalf("%v %v", fits, err)
	}
	if !strings.HasPrefix(body, "\xEF\xBB\xBFid,name,content_type,status,market,price,previous_price,currency,price_changed_at,listed_at,days_listed,updated_at\n") {
		t.Errorf("BOM or header: %q", body[:90])
	}
	lines := strings.Split(strings.TrimSpace(body), "\n")
	want := []string{
		`e1,'=SUM(1),listing,for_sale,sale,425000,1150.50,GBP,2027-01-01T12:00:00Z,2026-12-01T00:00:00Z,31,2027-01-01T12:00:00Z`,
		`e2,'+1,listing,let,rent,,,GBP,,2026-12-01T00:00:00Z,0,2027-01-01T12:00:00Z`,
		`e3,"Flat 2, ""The Maltings""",,,,,,,,2026-12-01T00:00:00Z,0,`,
	}
	for i, w := range want {
		if lines[i+1] != w {
			t.Errorf("row %d = %s\nwant    %s", i+1, lines[i+1], w)
		}
	}
	if _, fits, _ := inventoryCSV(rows, 200); fits {
		t.Error("a file over the cap must not be returned")
	}
}

func csvRequest(kv ...string) sdk.HTTPRequest {
	r := query(kv...)
	r.Pattern = "/admin/inventory.csv"
	return r
}

func batchJSON(n int, name string) string {
	items := make([]csvEntry, n)
	for i := range items {
		items[i] = csvEntry{ID: "e", Name: name, ListedAt: "2026-12-01T00:00:00Z"}
	}
	b, _ := json.Marshal(items)
	return string(b)
}

func TestInventoryCSVRoute(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return batchJSON(2, "Orchard Row"), nil }
	res, err := serve(csvRequest("status", "for_sale"))
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("%v %d %s", err, res.Status, res.Body)
	}
	if res.Headers["Content-Type"] != "text/csv; charset=utf-8" ||
		res.Headers["Content-Disposition"] != `attachment; filename="inventory-2027-01-01.csv"` || res.Headers["Cache-Control"] != "no-store" {
		t.Errorf("headers = %v", res.Headers)
	}
	if !strings.HasPrefix(res.Body, "\xEF\xBB\xBFid,name,") || strings.Count(res.Body, "Orchard Row") != 2 {
		t.Errorf("body = %q", res.Body)
	}
	c := h.dbCalls()
	if len(c) != 1 || c[0].args[1] != "for_sale" || c[0].args[3] != "" {
		t.Errorf("calls = %+v", c)
	}
	for _, x := range c {
		assertGuardWords(t, x.sql)
	}
}

func TestInventoryCSVBatchesByID(t *testing.T) {
	h := newFakeHost(t)
	full, last := batchJSON(csvBatch, "a"), `[{"id":"z","name":"b","listed_at":"2026-12-01T00:00:00Z"}]`
	h.answer = func(c call) (string, error) {
		if c.args[3] == "" {
			return full, nil
		}
		return last, nil
	}
	res, _ := serve(csvRequest())
	if res.Status != http.StatusOK || strings.Count(res.Body, "\n") != csvBatch+2 {
		t.Fatalf("%d lines %d", res.Status, strings.Count(res.Body, "\n"))
	}
	if c := h.dbCalls(); len(c) != 2 || c[1].args[3] != "e" {
		t.Errorf("second batch must start after the last id: %+v", c)
	}
}

func TestInventoryCSVTooManyRowsIs413(t *testing.T) {
	h := newFakeHost(t)
	full := batchJSON(csvBatch, "a")
	h.answer = func(call) (string, error) { return full, nil }
	res, _ := serve(csvRequest())
	if res.Status != http.StatusRequestEntityTooLarge || strings.Contains(res.Body, "id,name") {
		t.Fatalf("%d %.80s", res.Status, res.Body)
	}
	if n := len(h.dbCalls()); n > maxCSVRows/csvBatch+1 {
		t.Errorf("%d batches read", n)
	}
}

func TestInventoryCSVTooManyBytesIs413(t *testing.T) {
	h := newFakeHost(t)
	big := batchJSON(csvBatch-1, strings.Repeat("n", 1600))
	h.answer = func(call) (string, error) { return big, nil }
	res, _ := serve(csvRequest())
	if res.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("%d", res.Status)
	}
}
