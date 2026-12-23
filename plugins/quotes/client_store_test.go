package main

import (
	"slices"
	"testing"
	"time"
)

// briefVersion is the brief's fixture in minor units: 650 + 2950 + 1480 + 1720
// plus an optional 340 (ticked by the owner) and an optional 890 (not ticked).
func briefVersion() *quoteVersion {
	pct := 20
	return &quoteVersion{
		Version: 2, Currency: "GBP", TaxRateBP: 2000, DepositRule: "percent", DepositPercent: &pct,
		Lines: []quoteLine{
			{Position: 0, Description: "Survey", QtyH: 100, UnitPriceMinor: 65000},
			{Position: 1, Description: "Build", QtyH: 100, UnitPriceMinor: 295000},
			{Position: 2, Description: "Materials", QtyH: 100, UnitPriceMinor: 148000},
			{Position: 3, Description: "Fitting", QtyH: 100, UnitPriceMinor: 172000},
			{Position: 4, Description: "Paint", QtyH: 100, UnitPriceMinor: 34000, Optional: true, Ticked: true},
			{Position: 5, Description: "Extra", QtyH: 100, UnitPriceMinor: 89000, Optional: true},
		},
	}
}

func TestClientTotals(t *testing.T) {
	v := briefVersion()
	for _, tc := range []struct {
		name         string
		ticks        []int
		total, depos int64
	}{
		{"one extra", []int{4}, 856800, 171360},
		{"none", []int{}, 816000, 163200},
		{"both", []int{4, 5}, 963600, 192720},
		{"non-optional position is not an extra", []int{0}, 816000, 163200},
	} {
		got, err := clientTotals(v, tc.ticks)
		if err != nil || got.TotalMinor != tc.total || got.DepositMinor != tc.depos {
			t.Errorf("%s: total %d deposit %d err %v, want %d and %d", tc.name, got.TotalMinor, got.DepositMinor, err, tc.total, tc.depos)
		}
	}
	// The owner's tick on the frozen line is ignored: only the stored ticks count.
	got, _ := clientTotals(v, nil)
	if got.TotalMinor != 816000 {
		t.Errorf("total without ticks = %d, want 816000", got.TotalMinor)
	}
	v.DepositRule = ""
	if got, err := clientTotals(v, []int{4}); err != nil || got.DepositMinor != 0 {
		t.Errorf("no deposit rule: deposit %d, %v", got.DepositMinor, err)
	}
}

func TestCleanTicks(t *testing.T) {
	v := briefVersion()
	got := cleanTicks(v, []string{"5", "0", "99", "x", "-1", "4", "4", "", "05"})
	if want := []int{4, 5}; !slices.Equal(got, want) {
		t.Errorf("cleanTicks = %v, want %v", got, want)
	}
	if got := cleanTicks(v, nil); got == nil || len(got) != 0 {
		t.Errorf("cleanTicks(nil) = %#v, want an empty slice", got)
	}
}

func TestEffectiveTicks(t *testing.T) {
	v := briefVersion()
	if got := effectiveTicks(v, nil); !slices.Equal(got, []int{4}) {
		t.Errorf("owner defaults = %v, want [4]", got)
	}
	if got := effectiveTicks(v, &acceptanceRow{State: "draft", Ticked: []int{5}}); !slices.Equal(got, []int{5}) {
		t.Errorf("stored ticks = %v, want [5]", got)
	}
	if got := effectiveTicks(v, &acceptanceRow{State: "draft", Ticked: []int{}}); len(got) != 0 {
		t.Errorf("stored empty ticks = %v, want none", got)
	}
}

func TestClientSQLGuardWords(t *testing.T) {
	assertGuardWords(t, clientQuoteSQL)
	assertGuardWords(t, saveTicksSQL)
}

func TestLoadClientAndSaveTicks(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == quoteByTokenSQL {
			return `7`, nil
		}
		return `{"id":7,"ref":"Q-1042","request_status":"quoted","latest":{"version":2,"lines":[]},"acceptance":{"id":3,"state":"draft","ticked":[4]},"payment":null}`, nil
	}
	token := newToken()
	cq, err := loadClient(token)
	if err != nil || cq == nil || cq.Ref != "Q-1042" || cq.Latest.Version != 2 || cq.Acceptance.Ticked[0] != 4 || cq.Payment != nil {
		t.Fatalf("loadClient = %+v, %v", cq, err)
	}
	if c := h.dbCalls(); len(c) != 2 || c[0].args[0] != hashToken(token) || c[1].args[0] != int64(7) {
		t.Fatalf("calls = %+v", c)
	}
	if cq, err := loadClient("short"); cq != nil || err != nil {
		t.Errorf("malformed token = %v, %v", cq, err)
	}

	h.calls = nil
	at := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	if ok, err := saveTicks(7, 2, []int{4, 5}, at); err != nil || !ok {
		t.Fatalf("saveTicks = %v, %v", ok, err)
	}
	c := h.dbCalls()[0]
	if c.sql != saveTicksSQL || c.args[0] != int64(7) || c.args[1] != 2 || c.args[2] != "[4,5]" || c.args[3] != at {
		t.Errorf("saveTicks call = %+v", c)
	}
	h.affected = func(call) int64 { return 0 }
	if ok, _ := saveTicks(7, 2, nil, at); ok {
		t.Error("saveTicks on 0 rows = true")
	}
}

func TestLoadClientWithoutSentVersion(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == quoteByTokenSQL {
			return `7`, nil
		}
		return `{"id":7,"latest":null}`, nil
	}
	if cq, err := loadClient(newToken()); cq != nil || err != nil {
		t.Errorf("quote without a sent version = %v, %v", cq, err)
	}
}
