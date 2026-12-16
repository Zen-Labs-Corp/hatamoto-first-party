package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func renderTotals(t *testing.T, content string) string {
	t.Helper()
	var c map[string]any
	if err := json.Unmarshal([]byte(content), &c); err != nil {
		t.Fatal(err)
	}
	return renderTemplate(t, []string{"sections/designation_totals.html"}, "section-designation_totals", map[string]any{"Content": c})
}

const totalsRows = `[{"for":"/campaigns/roof","label":"Roof"},{"for":"fund:roof","label":"Roof fund"},{"for":"/campaigns/roof","label":"Third"}]`

func TestDesignationTotalsRows(t *testing.T) {
	funcsHost(t, `{"goal_amount":10000}`)
	out := renderTotals(t, `{"heading":"Where gifts go","designations":`+totalsRows+`,"limit":2}`)
	if !strings.Contains(out, "<h2>Where gifts go</h2>") || strings.Count(out, "<tr><th scope=\"row\">") != 2 ||
		!strings.Contains(out, `<th scope="row">Roof</th><td>212</td><td>£6,410</td>`) || strings.Contains(out, "Third") {
		t.Errorf("limit 2: %s", out)
	}
	if out := renderTotals(t, `{"designations":`+totalsRows+`}`); strings.Count(out, "<tr><th scope=\"row\">") != 3 || strings.Contains(out, "<h2>") {
		t.Errorf("no limit: %s", out)
	}
}

func TestDesignationTotalsSkipsUnlabelledAndCaps(t *testing.T) {
	funcsHost(t, `{"goal_amount":10000}`)
	out := renderTotals(t, `{"designations":[{"for":"/campaigns/roof","label":""},{"for":"","label":"No target"},{"for":"/campaigns/roof","label":"Ok"}]}`)
	if strings.Count(out, "<tr><th scope=\"row\">") != 1 || !strings.Contains(out, "Ok") {
		t.Errorf("skip: %s", out)
	}
	rows := strings.Repeat(`{"for":"/campaigns/roof","label":"R"},`, 60)
	out = renderTotals(t, `{"designations":[`+strings.TrimSuffix(rows, ",")+`],"limit":99}`)
	if n := strings.Count(out, "<tr><th scope=\"row\">"); n != 50 {
		t.Errorf("limit 99 gave %d rows, want 50", n)
	}
}

func TestDesignationTotalsEmpty(t *testing.T) {
	funcsHost(t, `{}`)
	out := renderTotals(t, `{}`)
	if !strings.Contains(out, "<tbody></tbody>") {
		t.Errorf("empty: %s", out)
	}
}
