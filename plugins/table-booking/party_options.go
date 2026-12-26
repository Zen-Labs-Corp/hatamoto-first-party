package main

import (
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// optCount is how many guests of a booking take one price of its experience.
// Label "" is the price per person (shown as "Standard").
type optCount struct {
	Label string `json:"label"`
	Qty   int    `json:"qty"`
}

// qtyRow is one price the guest can split the party over.
type qtyRow struct {
	Key   string // form field: "qty_s" (price per person) or "qty_<i>" (1-based option index)
	Label string // "" for the price per person
	Cents int64
}

// qtyRows lists the price per person as "Standard" unless an option has the
// same price, then every option in entry order.
func qtyRows(x *expView) []qtyRow {
	var rows []qtyRow
	standard := true
	for _, o := range x.Options {
		if o.Cents == x.PerPerson {
			standard = false
		}
	}
	if standard {
		rows = append(rows, qtyRow{Key: "qty_s", Cents: x.PerPerson})
	}
	for i, o := range x.Options {
		rows = append(rows, qtyRow{Key: "qty_" + strconv.Itoa(i+1), Label: o.Label, Cents: o.Cents})
	}
	return rows
}

// qtyDefault is the index of the first row priced like the price per person
// (else 0): it gets the whole party on the form.
func qtyDefault(rows []qtyRow, x *expView) int {
	for i, r := range rows {
		if r.Cents == x.PerPerson {
			return i
		}
	}
	return 0
}

// qtyFrom reads exactly the rows' keys from the form: each a whole number from
// 0 to party, together equal to party. It returns the non-zero counts in row
// order, or the step error "qty".
func qtyFrom(v url.Values, x *expView, party int) ([]optCount, string) {
	var counts []optCount
	sum := 0
	for _, r := range qtyRows(x) {
		n, err := strconv.Atoi(strings.TrimSpace(v.Get(r.Key)))
		if err != nil || n < 0 || n > party {
			return nil, "qty"
		}
		sum += n
		if n > 0 {
			counts = append(counts, optCount{Label: r.Label, Qty: n})
		}
	}
	if sum != party {
		return nil, "qty"
	}
	return counts, ""
}

// expPlanQty prices stored counts with the live entry: every label must be one
// of its rows, once, and the counts must add up to the party. The total must be
// above zero and within the cap. The lines are the Checkout lines of the plan
// (rows without a price are left out).
func expPlanQty(x *expView, counts []optCount, start time.Time, party int, s engineSettings) (payPlan, []sessionLine, bool) {
	cents := map[string]int64{}
	for _, r := range qtyRows(x) {
		cents[r.Label] = r.Cents
	}
	seen := map[string]bool{}
	var total int64
	var lines []sessionLine
	var units []int64
	sum := 0
	for _, c := range counts {
		unit, ok := cents[c.Label]
		if !ok || seen[c.Label] || c.Qty < 1 || c.Qty > party {
			return payPlan{}, nil, false
		}
		seen[c.Label] = true
		sum += c.Qty
		total += unit * int64(c.Qty)
		for i := 0; i < c.Qty; i++ {
			units = append(units, unit)
		}
		if total > maxTotalCents {
			return payPlan{}, nil, false
		}
		if unit > 0 {
			label := c.Label
			if label == "" {
				label = "Standard"
			}
			lines = append(lines, sessionLine{Name: lineName(x.Name, label), Unit: unit, Qty: c.Qty})
		}
	}
	if party < 1 || sum != party || total < 1 {
		return payPlan{}, nil, false
	}
	option := ""
	if len(counts) == 1 {
		option = counts[0].Label
	}
	sort.Slice(units, func(i, j int) bool { return units[i] > units[j] })
	id := x.ID
	p := payPlan{Kind: "prepaid", Counts: counts, Units: units, ExpID: &id, ExpName: x.Name, Option: option, PerGuest: (total + int64(party) - 1) / int64(party),
		PayCents: total, Currency: s.Currency, CancelBy: start.Add(-time.Duration(s.CancelHours) * time.Hour)}
	return p, lines, true
}

// lineName is "<experience>, <label>" cut to 250 bytes on a rune boundary.
func lineName(exp, label string) string {
	if exp == "" {
		exp = "Experience"
	}
	n := exp + ", " + label
	if len(n) > 250 {
		n = n[:250]
		for !utf8.ValidString(n) {
			n = n[:len(n)-1]
		}
	}
	return n
}
