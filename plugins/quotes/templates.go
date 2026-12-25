package main

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	// minSpendLabel is the description of the top-up line; a draft save
	// replaces the non-optional line that carries exactly this text.
	minSpendLabel = "Minimum spend top-up"
	// maxTemplateLines leaves one of the maxQuoteLines slots to the top-up.
	maxTemplateLines = 49

	maxTemplateName   = 120
	maxTemplateNotes  = 2000
	maxTemplateMinor  = 1000000000000
	maxTemplatePrice  = 10000000000
	maxTemplateUnits  = 100000
	maxTemplateEntry  = 200
	maxTemplateGroups = 20
)

const (
	kindFixed     = "fixed"
	kindPerUnit   = "per_unit"
	kindDatePrice = "date_price"
)

// templateLine is one line of a template; the kind decides how it resolves.
type templateLine struct {
	Position       int    `json:"position"`
	Kind           string `json:"kind"`
	Label          string `json:"label"`
	UnitPriceMinor int64  `json:"unit_price_minor"`
	MinUnits       int    `json:"min_units"`
	Optional       bool   `json:"optional"`
}

// dayMinimum overrides a template's minimums on one day group.
type dayMinimum struct {
	MinUnits      int   `json:"min_units"`
	MinTotalMinor int64 `json:"min_total_minor"`
}

// quoteTemplate is an owner-made proposal pattern.
type quoteTemplate struct {
	ID             int64                 `json:"id"`
	Name           string                `json:"name"`
	PackageEntryID *string               `json:"package_entry_id"`
	MinTotalMinor  int64                 `json:"min_total_minor"`
	MinByDayGroup  map[string]dayMinimum `json:"min_by_day_group"`
	Notes          string                `json:"notes"`
	Lines          []templateLine        `json:"lines"`
}

// applyInput is what the request and the calendar tell about the quote.
type applyInput struct {
	Units      int    // 0 = not known
	UnitsLabel string // unit text of per_unit lines
	DayGroup   string // "" = no date
	DatePrice  *int64 // nil = no date or space, or no price that day
}

// applied is a template resolved into ordinary quote lines.
type applied struct {
	Lines         []quoteLine
	MinTotalMinor int64 // the minimum the quote keeps, 0 = none
	Unpriced      int   // date_price lines left at 0
}

// applyTemplate resolves t into plain lines, in order, then adds the minimum
// spend top-up when the non-optional lines fall short.
func applyTemplate(t quoteTemplate, in applyInput) (applied, error) {
	dm, hasGroup := t.MinByDayGroup[in.DayGroup]
	hasGroup = hasGroup && in.DayGroup != ""
	var out applied
	for _, tl := range t.Lines {
		l := quoteLine{Description: tl.Label, QtyH: 100, UnitPriceMinor: tl.UnitPriceMinor, Optional: tl.Optional}
		switch tl.Kind {
		case kindFixed:
		case kindPerUnit:
			min := tl.MinUnits
			if hasGroup && dm.MinUnits > 0 {
				min = dm.MinUnits
			}
			qty := max(in.Units, min)
			if qty == 0 {
				qty = 1
			}
			l.QtyH = int64(qty) * 100
			l.Unit = capRunes(in.UnitsLabel, maxUnitRunes)
		case kindDatePrice:
			if in.DatePrice != nil {
				l.UnitPriceMinor = *in.DatePrice
			} else {
				l.UnitPriceMinor = 0
				out.Unpriced++
			}
		default:
			return applied{}, fmt.Errorf("unknown template line kind %q", tl.Kind)
		}
		out.Lines = append(out.Lines, l)
	}
	out.MinTotalMinor = t.MinTotalMinor
	if hasGroup && dm.MinTotalMinor > 0 {
		out.MinTotalMinor = dm.MinTotalMinor
	}
	lines, err := withMinimumSpend(out.Lines, out.MinTotalMinor)
	if err != nil {
		return applied{}, err
	}
	out.Lines = lines
	return out, nil
}

// withMinimumSpend drops the non-optional top-up lines, then appends a fresh
// one when the non-optional lines total less than minTotal. Optional lines
// can only raise a customer's total, so they stay out of the base. Positions
// are renumbered. It errors when the result needs more than maxQuoteLines.
func withMinimumSpend(lines []quoteLine, minTotal int64) ([]quoteLine, error) {
	out := make([]quoteLine, 0, len(lines)+1)
	var base int64
	for _, l := range lines {
		if !l.Optional && l.Description == minSpendLabel {
			continue
		}
		if !l.Optional {
			lt, err := lineTotal(moneyLine{QtyH: l.QtyH, UnitPriceMinor: l.UnitPriceMinor})
			if err != nil {
				return nil, err
			}
			base += lt
		}
		out = append(out, l)
	}
	if minTotal > 0 && base < minTotal {
		out = append(out, quoteLine{Description: minSpendLabel, QtyH: 100, UnitPriceMinor: minTotal - base})
	}
	if len(out) > maxQuoteLines {
		return nil, fmt.Errorf("more than %d lines", maxQuoteLines)
	}
	for i := range out {
		out[i].Position = i
	}
	return out, nil
}

// validateTemplate checks and tidies t in place; msg is a plain sentence,
// empty when fine. Day group keys must exist in groups.
func validateTemplate(t *quoteTemplate, groups []dayGroup) string {
	t.Name = strings.TrimSpace(t.Name)
	t.Notes = strings.TrimSpace(t.Notes)
	switch {
	case t.Name == "" || utf8.RuneCountInString(t.Name) > maxTemplateName:
		return "A template needs a name of up to 120 characters."
	case utf8.RuneCountInString(t.Notes) > maxTemplateNotes:
		return "The notes can have up to 2000 characters."
	case t.MinTotalMinor < 0 || t.MinTotalMinor > maxTemplateMinor:
		return "Check the minimum spend."
	case len(t.Lines) < 1 || len(t.Lines) > maxTemplateLines:
		return "A template needs 1 to 49 lines."
	}
	if t.PackageEntryID != nil {
		id := strings.TrimSpace(*t.PackageEntryID)
		if id == "" {
			t.PackageEntryID = nil
		} else if utf8.RuneCountInString(id) > maxTemplateEntry {
			return "Check the package."
		} else {
			t.PackageEntryID = &id
		}
	}
	known := map[string]bool{}
	for _, g := range groups {
		known[g.Key] = true
	}
	if len(t.MinByDayGroup) > maxTemplateGroups {
		return "Too many day groups."
	}
	for key, dm := range t.MinByDayGroup {
		switch {
		case !known[key]:
			return "Unknown day group."
		case dm.MinUnits < 0 || dm.MinUnits > maxTemplateUnits:
			return "Check the minimum units of each day group."
		case dm.MinTotalMinor < 0 || dm.MinTotalMinor > maxTemplateMinor:
			return "Check the minimum spend of each day group."
		}
	}
	if t.MinByDayGroup == nil {
		t.MinByDayGroup = map[string]dayMinimum{}
	}
	for i := range t.Lines {
		l := &t.Lines[i]
		l.Position = i
		l.Label = strings.TrimSpace(l.Label)
		switch {
		case l.Kind != kindFixed && l.Kind != kindPerUnit && l.Kind != kindDatePrice:
			return "Check the kind of each line."
		case l.Label == "" || utf8.RuneCountInString(l.Label) > maxDescRunes:
			return "Each line needs a label of up to 200 characters."
		case l.UnitPriceMinor > maxTemplatePrice || l.UnitPriceMinor < -maxTemplatePrice:
			return "Check the price of each line."
		case l.MinUnits < 0 || l.MinUnits > maxTemplateUnits:
			return "Check the minimum units of each line."
		}
		if l.Kind != kindPerUnit {
			l.MinUnits = 0
		}
		if l.Kind == kindDatePrice {
			l.UnitPriceMinor = 0
		}
	}
	return ""
}
