package main

import (
	"reflect"
	"strings"
	"testing"
)

func i64(n int64) *int64 { return &n }

// venueTemplate is a hire price on the date, a per-unit meal and drinks, two
// optional extras and a Saturday minimum spend.
func venueTemplate() quoteTemplate {
	return quoteTemplate{
		Name: "Day hire",
		Lines: []templateLine{
			{Kind: kindDatePrice, Label: "Hall hire"},
			{Kind: kindPerUnit, Label: "Feast", UnitPriceMinor: 6800},
			{Kind: kindPerUnit, Label: "Drinks", UnitPriceMinor: 2400},
			{Kind: kindFixed, Label: "Ceremony", UnitPriceMinor: 85000, Optional: true},
			{Kind: kindFixed, Label: "Late bar", UnitPriceMinor: 40000, Optional: true},
		},
		MinByDayGroup: map[string]dayMinimum{"sat": {MinTotalMinor: 1200000}},
	}
}

func totalOf(t *testing.T, lines []quoteLine, tickOptional bool) int64 {
	t.Helper()
	ml := make([]moneyLine, len(lines))
	for i, l := range lines {
		ml[i] = moneyLine{QtyH: l.QtyH, UnitPriceMinor: l.UnitPriceMinor, Optional: l.Optional, Ticked: l.Optional && tickOptional}
	}
	got, err := computeTotals(ml, 0, false, depositRule{Rule: "none"})
	if err != nil {
		t.Fatal(err)
	}
	return got.SubtotalMinor
}

func TestApplyTemplateBriefExample(t *testing.T) {
	got, err := applyTemplate(venueTemplate(), applyInput{Units: 110, UnitsLabel: "Guests", DayGroup: "sat", DatePrice: i64(790000)})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Lines) != 5 || got.Unpriced != 0 || got.MinTotalMinor != 1200000 {
		t.Fatalf("applied = %+v", got)
	}
	if l := got.Lines[0]; l.Description != "Hall hire" || l.QtyH != 100 || l.UnitPriceMinor != 790000 || l.Unit != "" {
		t.Errorf("hire = %+v", l)
	}
	if l := got.Lines[1]; l.QtyH != 11000 || l.UnitPriceMinor != 6800 || l.Unit != "Guests" {
		t.Errorf("feast = %+v", l)
	}
	if l := got.Lines[3]; !l.Optional || l.Ticked || l.QtyH != 100 {
		t.Errorf("ceremony = %+v", l)
	}
	for i, l := range got.Lines {
		if l.Position != i {
			t.Errorf("line %d has position %d", i, l.Position)
		}
	}
	if sum := totalOf(t, got.Lines, true); sum != 1927000 {
		t.Errorf("total with both extras = %d, want 1927000", sum)
	}
	if sum := totalOf(t, got.Lines, false); sum != 1802000 {
		t.Errorf("total without extras = %d, want 1802000", sum)
	}
}

func TestApplyTemplateUnits(t *testing.T) {
	tpl := quoteTemplate{
		Lines: []templateLine{
			{Kind: kindPerUnit, Label: "Feast", UnitPriceMinor: 6800, MinUnits: 80},
			{Kind: kindPerUnit, Label: "Staff", UnitPriceMinor: 1000},
		},
		MinByDayGroup: map[string]dayMinimum{"sat": {MinUnits: 100}, "sun": {MinUnits: 0}},
	}
	for _, c := range []struct {
		name         string
		in           applyInput
		feast, staff int64
	}{
		{"line minimum charged", applyInput{Units: 60, DayGroup: "mon"}, 8000, 6000},
		{"units above the minimum", applyInput{Units: 110, DayGroup: "mon"}, 11000, 11000},
		{"day group overrides the line minimum", applyInput{Units: 60, DayGroup: "sat"}, 10000, 10000},
		{"day group without a minimum keeps the line's", applyInput{Units: 60, DayGroup: "sun"}, 8000, 6000},
		{"unknown units use the minimum or 1", applyInput{}, 8000, 100},
		{"no date ignores the groups", applyInput{Units: 10}, 8000, 1000},
	} {
		got, err := applyTemplate(tpl, c.in)
		if err != nil {
			t.Fatal(c.name, err)
		}
		if got.Lines[0].QtyH != c.feast || got.Lines[1].QtyH != c.staff {
			t.Errorf("%s: qty = %d, %d; want %d, %d", c.name, got.Lines[0].QtyH, got.Lines[1].QtyH, c.feast, c.staff)
		}
	}
	long, _ := applyTemplate(tpl, applyInput{Units: 5, UnitsLabel: "A label that is far too long"})
	if got := long.Lines[0].Unit; len([]rune(got)) != maxUnitRunes {
		t.Errorf("unit = %q, want %d runes", got, maxUnitRunes)
	}
}

func TestApplyTemplateMinimumSpend(t *testing.T) {
	// Unpriced hire: the hire line is 0, the top-up covers the gap.
	got, err := applyTemplate(venueTemplate(), applyInput{Units: 60, DayGroup: "sat"})
	if err != nil {
		t.Fatal(err)
	}
	base := int64(60*6800 + 60*2400) // 552000
	last := got.Lines[len(got.Lines)-1]
	if got.Unpriced != 1 || len(got.Lines) != 6 || last.Description != minSpendLabel || last.UnitPriceMinor != 1200000-base || last.Optional || last.QtyH != 100 {
		t.Fatalf("unpriced: %+v (unpriced %d)", got.Lines, got.Unpriced)
	}
	if sum := totalOf(t, got.Lines, false); sum != 1200000 {
		t.Errorf("total = %d, want the minimum 1200000", sum)
	}
	// Optional lines never lift the base: ticking them only raises the total.
	if sum := totalOf(t, got.Lines, true); sum != 1325000 {
		t.Errorf("total with extras = %d, want 1325000", sum)
	}
	// Another day group has no minimum.
	mon, _ := applyTemplate(venueTemplate(), applyInput{Units: 60, DayGroup: "mon", DatePrice: i64(100)})
	if mon.MinTotalMinor != 0 || len(mon.Lines) != 5 {
		t.Errorf("mon = %+v", mon)
	}
	// A day group minimum replaces the template minimum; zero falls back to it.
	tpl := venueTemplate()
	tpl.MinTotalMinor = 500000
	tpl.MinByDayGroup = map[string]dayMinimum{"sat": {MinTotalMinor: 900000}, "sun": {}}
	for group, want := range map[string]int64{"sat": 900000, "sun": 500000, "": 500000} {
		if got, _ := applyTemplate(tpl, applyInput{DayGroup: group}); got.MinTotalMinor != want {
			t.Errorf("group %q minimum = %d, want %d", group, got.MinTotalMinor, want)
		}
	}
}

func TestWithMinimumSpend(t *testing.T) {
	lines := []quoteLine{
		{Description: "Hire", QtyH: 100, UnitPriceMinor: 300000},
		{Description: "Extra", QtyH: 100, UnitPriceMinor: 900000, Optional: true},
	}
	once, err := withMinimumSpend(lines, 500000)
	if err != nil || len(once) != 3 || once[2].Description != minSpendLabel || once[2].UnitPriceMinor != 200000 {
		t.Fatalf("once = %+v, %v", once, err)
	}
	twice, err := withMinimumSpend(once, 500000)
	if err != nil || !reflect.DeepEqual(once, twice) {
		t.Fatalf("not idempotent: %+v vs %+v (%v)", once, twice, err)
	}
	// An edited line moves the top-up; a covered minimum drops it.
	once[0].UnitPriceMinor = 450000
	moved, _ := withMinimumSpend(once, 500000)
	if len(moved) != 3 || moved[2].UnitPriceMinor != 50000 {
		t.Errorf("moved = %+v", moved)
	}
	once[0].UnitPriceMinor = 600000
	gone, _ := withMinimumSpend(once, 500000)
	if len(gone) != 2 {
		t.Errorf("covered = %+v", gone)
	}
	// An optional line with the label is the owner's, not the top-up.
	own := []quoteLine{{Description: minSpendLabel, QtyH: 100, UnitPriceMinor: 5, Optional: true}}
	if got, _ := withMinimumSpend(own, 0); len(got) != 1 {
		t.Errorf("optional look-alike dropped: %+v", got)
	}
}

func TestWithMinimumSpendLineCap(t *testing.T) {
	mk := func(n int) []quoteLine {
		out := make([]quoteLine, n)
		for i := range out {
			out[i] = quoteLine{Description: "L", QtyH: 100, UnitPriceMinor: 1}
		}
		return out
	}
	if got, err := withMinimumSpend(mk(49), 1000); err != nil || len(got) != 50 {
		t.Errorf("49 lines + top-up: %d, %v", len(got), err)
	}
	if _, err := withMinimumSpend(mk(50), 1000); err == nil {
		t.Error("50 lines + top-up must error")
	}
	if got, err := withMinimumSpend(mk(50), 10); err != nil || len(got) != 50 {
		t.Errorf("50 lines, minimum covered: %d, %v", len(got), err)
	}
}

func TestApplyTemplateNoRulesIsPlain(t *testing.T) {
	tpl := quoteTemplate{Lines: []templateLine{
		{Kind: kindFixed, Label: "Visit", UnitPriceMinor: 9000},
		{Kind: kindFixed, Label: "Parts", UnitPriceMinor: 1500, Optional: true},
	}}
	got, err := applyTemplate(tpl, applyInput{Units: 7})
	want := []quoteLine{
		{Position: 0, Description: "Visit", QtyH: 100, UnitPriceMinor: 9000},
		{Position: 1, Description: "Parts", QtyH: 100, UnitPriceMinor: 1500, Optional: true},
	}
	if err != nil || !reflect.DeepEqual(got.Lines, want) || got.MinTotalMinor != 0 || got.Unpriced != 0 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := applyTemplate(quoteTemplate{Lines: []templateLine{{Kind: "x", Label: "y"}}}, applyInput{}); err == nil {
		t.Error("unknown kind must error")
	}
}

func TestValidateTemplate(t *testing.T) {
	groups := []dayGroup{{Key: "sat"}, {Key: "mon"}}
	ok := func() *quoteTemplate {
		tpl := venueTemplate()
		return &tpl
	}
	if msg := validateTemplate(ok(), groups); msg != "" {
		t.Fatalf("valid template: %q", msg)
	}
	good := ok()
	good.Name = "  Day hire  "
	good.Lines[0].UnitPriceMinor = 5 // a date_price line keeps no price
	good.Lines[3].MinUnits = 9       // only per_unit keeps a minimum
	empty := " "
	good.PackageEntryID = &empty
	if msg := validateTemplate(good, groups); msg != "" || good.Name != "Day hire" || good.Lines[0].UnitPriceMinor != 0 ||
		good.Lines[3].MinUnits != 0 || good.PackageEntryID != nil || good.Lines[4].Position != 4 {
		t.Errorf("tidy = %q %+v", msg, good)
	}
	bare := ok()
	bare.MinByDayGroup = nil
	if msg := validateTemplate(bare, groups); msg != "" || bare.MinByDayGroup == nil {
		t.Errorf("nil groups: %q", msg)
	}
	for name, mut := range map[string]func(*quoteTemplate){
		"no name":        func(x *quoteTemplate) { x.Name = " " },
		"long name":      func(x *quoteTemplate) { x.Name = strings.Repeat("é", 121) },
		"long notes":     func(x *quoteTemplate) { x.Notes = strings.Repeat("n", 2001) },
		"negative min":   func(x *quoteTemplate) { x.MinTotalMinor = -1 },
		"huge min":       func(x *quoteTemplate) { x.MinTotalMinor = maxTemplateMinor + 1 },
		"no lines":       func(x *quoteTemplate) { x.Lines = nil },
		"50 lines":       func(x *quoteTemplate) { x.Lines = make([]templateLine, 50) },
		"bad kind":       func(x *quoteTemplate) { x.Lines[0].Kind = "flat" },
		"no label":       func(x *quoteTemplate) { x.Lines[1].Label = "" },
		"long label":     func(x *quoteTemplate) { x.Lines[1].Label = strings.Repeat("l", 201) },
		"huge price":     func(x *quoteTemplate) { x.Lines[1].UnitPriceMinor = maxTemplatePrice + 1 },
		"huge units":     func(x *quoteTemplate) { x.Lines[1].MinUnits = maxTemplateUnits + 1 },
		"unknown group":  func(x *quoteTemplate) { x.MinByDayGroup["fri"] = dayMinimum{} },
		"bad group min":  func(x *quoteTemplate) { x.MinByDayGroup["sat"] = dayMinimum{MinUnits: -1} },
		"bad group spnd": func(x *quoteTemplate) { x.MinByDayGroup["sat"] = dayMinimum{MinTotalMinor: -1} },
	} {
		x := ok()
		mut(x)
		if validateTemplate(x, groups) == "" {
			t.Errorf("%s: accepted", name)
		}
	}
	nine := ok()
	nine.Lines = make([]templateLine, 49)
	for i := range nine.Lines {
		nine.Lines[i] = templateLine{Kind: kindFixed, Label: "L"}
	}
	if msg := validateTemplate(nine, groups); msg != "" {
		t.Errorf("49 lines: %q", msg)
	}
}
