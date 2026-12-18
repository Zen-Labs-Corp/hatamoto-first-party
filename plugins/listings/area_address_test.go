package main

import (
	"strings"
	"testing"
)

// An entry at area precision never shows its street on a card, in the feed or
// in a digest.

func TestSearchCardHidesStreetOfAreaEntry(t *testing.T) {
	spec := viewSpec(t, nil)
	res := searchResult{Total: 2, Rows: []searchRow{
		{Name: "A", Address: "49 Orchard Lane", Town: "Westleigh", Precision: "area"},
		{Name: "B", Address: "1 Quay", Town: "Harbour", Precision: "exact"},
	}}
	c := cardsOf(searchView("/p", spec, readQuery(nil, spec, nil), res, nil, nil, false, defaultSettings(), false))
	if c[0]["place"] != "Westleigh" || c[1]["place"] != "1 Quay, Harbour" {
		t.Errorf("places = %q, %q", c[0]["place"], c[1]["place"])
	}
}

func TestDigestCardHidesStreetOfAreaEntry(t *testing.T) {
	area := digestCard(defaultSettings(), "https://site.example", searchRow{Name: "A", Address: "49 Orchard Lane", Town: "Westleigh", Precision: "area"})
	exact := digestCard(defaultSettings(), "https://site.example", searchRow{Name: "B", Address: "1 Quay", Town: "Harbour", Precision: "exact"})
	if area.Address != "Westleigh" || exact.Address != "1 Quay, Harbour" {
		t.Errorf("addresses = %q, %q", area.Address, exact.Address)
	}
}

func TestFeedDescriptionHidesStreetOfAreaEntry(t *testing.T) {
	rows := []feedRow{
		{Name: "A", Path: "/p/a", Address: "49 Orchard Lane", Town: "Westleigh", Precision: "area"},
		{Name: "B", Path: "/p/b", Address: "1 Quay", Town: "Harbour", Precision: "exact"},
	}
	out, err := feedXML("https://site.example", alertFilters{Path: "/p"}, "tok", rows)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "Orchard") || !strings.Contains(out, "<description>Westleigh</description>") || !strings.Contains(out, "1 Quay, Harbour") {
		t.Errorf("feed = %s", out)
	}
}

func TestPrecisionRowsAreSelected(t *testing.T) {
	s := defaultSettings()
	spec := parseSpec(nil, s)
	q := readQuery(nil, spec, nil)
	b := buildSearch(spec, q, s, false)
	page, _ := b.pageSQL(10, 0)
	feed, _ := feedSQL(b)
	for name, sql := range map[string]string{"page": page, "feed": feed} {
		if !strings.Contains(sql, "'precision'") {
			t.Errorf("%s statement does not select the precision", name)
		}
	}
}
