package main

import (
	"encoding/csv"
	"strings"
	"testing"
)

func TestStockCSVStatementPassesGuard(t *testing.T) { assertGuardWords(t, sqlStockCosts) }

func TestStockCSVRoute(t *testing.T) {
	h := stockHost(t, `{"currency":"GBP"}`)
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlZones:
			return `[]`, nil
		case sqlStockCosts:
			return `[{"p":"p-tea","v":"small","cost":150},{"p":"p-pot","v":"","cost":725}]`, nil
		}
		return stockCells, nil
	}
	if resp := serveAdmin(adminRequest("GET", routeAdminStockCSV, "editor")); resp.Status != 403 {
		t.Errorf("editor = %d, want 403", resp.Status)
	}
	resp := serveAdmin(adminRequest("GET", routeAdminStockCSV, "owner"))
	if resp.Status != 200 || resp.Headers["Content-Disposition"] != `attachment; filename="stock.csv"` {
		t.Fatalf("owner = %d %v", resp.Status, resp.Headers)
	}
	if !strings.HasPrefix(resp.Body, csvBOM) {
		t.Error("no byte order mark")
	}
	recs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(resp.Body, csvBOM))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(recs[0], ",") != "product,variant,sku,on_hand,reserved,available,cost,value" {
		t.Errorf("header %v", recs[0])
	}
	got := map[string]string{}
	for _, r := range recs[1:] {
		got[r[0]+"/"+r[1]] = strings.Join(r[2:], ",")
	}
	for k, want := range map[string]string{
		"Tea/Small":  "TEA-S,10,2,8,1.50,15.00",
		"Tea/Large":  "TEA,3,0,3,,",
		"Pot/":       ",4,4,0,7.25,29.00",
		"Free/":      ",untracked,,,,",
		"(removed)/": ",1,0,1,,",
		"Draft mug/": ",0,0,0,,",
	} {
		if got[k] != want {
			t.Errorf("%s = %q, want %q", k, got[k], want)
		}
	}
}

func TestStockCSVNeutralisesFormulas(t *testing.T) {
	n := 1
	rows := []stockRow{{ProductID: "p", Product: "=cmd|' /C calc'!A0", Variant: "@SUM(A1)", SKU: "-2+3", Tracked: true, OnHand: &n}}
	out, err := stockCSV(rows, nil, "GBP")
	if err != nil {
		t.Fatal(err)
	}
	recs, _ := csv.NewReader(strings.NewReader(strings.TrimPrefix(out, csvBOM))).ReadAll()
	for _, cell := range recs[1] {
		if cell != "" && strings.ContainsRune("=+-@\t\r\n", rune(cell[0])) {
			t.Errorf("cell %q starts with a formula character", cell)
		}
	}
}
