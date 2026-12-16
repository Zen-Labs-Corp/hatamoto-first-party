package main

import (
	"encoding/csv"
	"strings"
	"testing"
	"time"
)

func TestExportCSV(t *testing.T) {
	until := time.Date(2031, 12, 24, 10, 0, 0, 0, time.UTC)
	issued := time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)
	rows := []giftRow{
		{ID: 1, Tail: "2XPD", To: "=HYPERLINK(\"http://x.example\")", Kind: "money", Amount: 5000, Left: 3250, Currency: "EUR", State: "active", ValidUntil: &until, Issued: &issued},
		{ID: 2, Tail: "9ABC", To: "+Grace", Kind: "experience", Experience: "Tasting", Party: 2, Amount: 9000, Uses: 1, Currency: "EUR", State: "scheduled"},
		{ID: 3, Tail: "0DEF", To: "-1", Kind: "money", Amount: 1000, Currency: "", State: "spent"},
		{ID: 4, Tail: "1GHJ", To: "@home", Kind: "experience", Experience: "Tasting", Party: 4, Amount: 1, State: "void"},
	}
	out := giftCSV(rows, "EUR")
	recs, err := csv.NewReader(strings.NewReader(string(out))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(recs[0], ","); got != "code,to,kind,value,left,valid_until,state,issued" {
		t.Errorf("header = %q", got)
	}
	if len(recs) != 5 {
		t.Fatalf("%d records, want header and 4", len(recs))
	}
	for i, want := range []string{"'=HYPERLINK(\"http://x.example\")", "'+Grace", "'-1", "'@home"} {
		if recs[i+1][1] != want {
			t.Errorf("row %d to = %q, want %q", i+1, recs[i+1][1], want)
		}
	}
	if recs[1][0] != "...2XPD" {
		t.Errorf("code cell = %q", recs[1][0])
	}
	if recs[1][3] != "50.00" || recs[1][4] != "32.50" || recs[1][5] != "2031-12-24T10:00:00Z" || recs[1][7] != "2026-12-24T08:00:00Z" {
		t.Errorf("money row = %v", recs[1])
	}
	if recs[2][3] != "Tasting for 2" || recs[2][4] != "1 use" {
		t.Errorf("experience row = %v", recs[2])
	}
	if recs[3][3] != "10.00" {
		t.Errorf("a row without a currency uses the venue's: %v", recs[3])
	}
	if recs[4][4] != "0 uses" {
		t.Errorf("void experience left = %q", recs[4][4])
	}
	if strings.Contains(strings.ToLower(recs[0][1]+strings.Join(recs[0], ",")), "mail") {
		t.Error("the export has an address column")
	}
}

func TestCSVCell(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "Ada": "Ada", "=1+1": "'=1+1", "+1": "'+1", "-1": "'-1", "@a": "'@a", "\tx": "'\tx", "\rx": "'\rx", "a=b": "a=b",
	} {
		if got := csvCell(in); got != want {
			t.Errorf("csvCell(%q) = %q, want %q", in, got, want)
		}
	}
}
