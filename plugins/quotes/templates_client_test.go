package main

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
)

const (
	// The ceremony, at position 2, is the one ticked optional line.
	templateAcceptance = `{"id":3,"version":2,"state":"draft","ticked":[2]}`
	templatePending    = `{"id":3,"version":2,"state":"pending","ticked":[2]}`
	// With 60 units the lines fall 2000 short of the 1200000 minimum, so the
	// version carries a top-up. Subtotal 1285000 (top-up and ceremony), tax
	// 20%, deposit 20% of the total.
	templateTotal, templateDeposit = 1542000, 308400
)

// templateEnv is a client env whose version was built from a template.
func templateEnv(t *testing.T, acceptance string) *clientEnv {
	t.Helper()
	tpl := quoteTemplate{Name: "Day hire", MinTotalMinor: 1200000, Lines: []templateLine{
		{Kind: kindFixed, Label: "Hire", UnitPriceMinor: 790000},
		{Kind: kindPerUnit, Label: "Feast", UnitPriceMinor: 6800},
		{Kind: kindFixed, Label: "Ceremony", UnitPriceMinor: 85000, Optional: true},
		{Kind: kindFixed, Label: "Late bar", UnitPriceMinor: 40000, Optional: true},
	}}
	res, err := applyTemplate(tpl, applyInput{Units: 60, UnitsLabel: "guests"})
	if err != nil {
		t.Fatal(err)
	}
	e := newClientEnv(t, acceptance)
	e.version.Lines = res.Lines
	base := e.answer
	e.answer = func(c call) (string, error) {
		cell, err := base(c)
		if c.sql == acceptSQL {
			e.acceptance = templatePending // the fixture's own pending row ticks [4]
		}
		return cell, err
	}
	if last := res.Lines[len(res.Lines)-1]; last.Description != minSpendLabel || last.UnitPriceMinor != 2000 {
		t.Fatalf("no top-up on the version: %+v", res.Lines)
	}
	return e
}

func TestTemplateVersionAcceptIgnoresForgedAmounts(t *testing.T) {
	e := templateEnv(t, templateAcceptance)
	want, err := clientTotals(e.version, []int{2})
	if err != nil || want.TotalMinor != templateTotal || want.DepositMinor != templateDeposit {
		t.Fatalf("stored totals = %+v %v", want, err)
	}
	e.post("/q/accept", e.form(url.Values{"op": {"accept"}, "name": {"Priya Shah"}, "terms": {"on"}, "early_start": {"on"},
		"total": {"1"}, "deposit": {"1"}, "amount": {"1"}, "tick": {"0", "3", "4"}}))
	var accept call
	for _, c := range e.writes() {
		if c.sql == acceptSQL {
			accept = c
		}
	}
	if len(accept.args) < 11 || accept.args[4] != "[2]" || accept.args[9] != want.TotalMinor || accept.args[10] != want.DepositMinor {
		t.Fatalf("accept args = %+v, want ticks [2] total %d deposit %d", accept.args, want.TotalMinor, want.DepositMinor)
	}
	if len(e.fetches) != 1 {
		t.Fatalf("fetches = %d", len(e.fetches))
	}
	form, _ := url.ParseQuery(e.fetches[0]["body"].(string))
	if got := form.Get("line_items[0][price_data][unit_amount]"); got != strconv.FormatInt(want.DepositMinor, 10) {
		t.Errorf("unit_amount = %q, want %d", got, want.DepositMinor)
	}
}

func TestTemplateVersionCheckoutIgnoresForgedAmounts(t *testing.T) {
	e := templateEnv(t, templatePending)
	e.location(e.post("/q/checkout", e.form(url.Values{"total": {"1"}, "deposit": {"1"}, "amount": {"1"}, "tick": {"0", "3", "4"}})))
	if len(e.fetches) != 1 {
		t.Fatalf("fetches = %d", len(e.fetches))
	}
	form, _ := url.ParseQuery(e.fetches[0]["body"].(string))
	if got := form.Get("line_items[0][price_data][unit_amount]"); got != strconv.FormatInt(templateDeposit, 10) {
		t.Errorf("unit_amount = %q, want %d", got, templateDeposit)
	}
	for _, c := range e.writes() {
		if c.sql == insertPaymentSQL && c.args[4] != int64(templateDeposit) {
			t.Errorf("payment amount = %v, want %d", c.args[4], templateDeposit)
		}
	}
	if strings.Contains(e.logsJoined(), e.token) {
		t.Error("a log line holds the token")
	}
}
