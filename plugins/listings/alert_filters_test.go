package main

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

// alertWhere renders the conditions of a search with their arguments.
func alertWhere(spec searchSpec, q searchQuery, s settings) (string, []any) {
	b := buildSearch(spec, q, s, false)
	var a argList
	w := where(&a, b.Base, b.User)
	return w, a.args
}

func alertFixture(t *testing.T) (searchSpec, searchQuery, []option, settings) {
	t.Helper()
	s := defaultSettings()
	props := searchProps()
	props["fixed"] = map[string]any{"status": []any{"for_sale", "under_offer"}}
	props["filters"] = append(props["filters"].([]any), map[string]any{"key": "f4", "attr": "beds", "kind": "select", "options": []any{
		map[string]any{"value": 3.0, "label": "Three"}, map[string]any{"value": "x", "label": "X"}}})
	spec := parseSpec(props, s)
	areas := []option{{Value: "a1", Text: "a1", Label: "Kingsbridge"}, {Value: "a2", Text: "a2", Label: "Salcombe"}}
	q := readQuery(map[string]string{"f1": "2", "type": "semi", "min": "200000", "max": "500000", "f2": "1", "f3": "55.5",
		"area": "a1", "f4": "3", "q": "garden", "sort": "price_asc", "page": "4", "view": "list", "bogus": "x"},
		spec, map[string]bool{"a1": true, "a2": true})
	return spec, q, areas, s
}

func TestSnapshotRoundTripKeepsConditions(t *testing.T) {
	spec, q, areas, s := alertFixture(t)
	a := snapshot("/buy", spec, q, areas, s)
	if a.V != 1 || a.Path != "/buy" || a.IAT != now().Unix() {
		t.Fatalf("snapshot = %+v", a)
	}
	for _, k := range []string{"page", "sort", "view", "bogus"} {
		if _, ok := a.Q[k]; ok {
			t.Errorf("Q holds %q", k)
		}
	}
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	var back alertFilters
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	spec2, q2 := back.spec()
	w1, args1 := alertWhere(spec, q, s)
	w2, args2 := alertWhere(spec2, q2, s)
	if w1 != w2 || len(args1) != len(args2) {
		t.Fatalf("where differs:\n%s\n%s", w1, w2)
	}
	for i := range args1 {
		if jsonText(args1[i]) != jsonText(args2[i]) {
			t.Errorf("arg %d: %v vs %v", i, args1[i], args2[i])
		}
	}
	if !strings.Contains(w1, "$") || len(args1) < 8 {
		t.Errorf("fixture exercises too little: %s %v", w1, args1)
	}
}

func TestSnapshotSizeAndBareSearch(t *testing.T) {
	s := defaultSettings()
	var filters []any
	for _, k := range []string{"f1", "f2", "f3", "f4", "f5", "f6"} {
		filters = append(filters, map[string]any{"key": k, "attr": "attr_" + k, "kind": "range"})
	}
	filters = append(filters, map[string]any{"key": "min"}, map[string]any{"key": "max"}, map[string]any{"key": "type", "attr": "kind", "options": []any{"semi"}}, map[string]any{"key": "area"})
	spec := parseSpec(map[string]any{"filters": filters, "fixed": map[string]any{"status": []any{"a", "b"}}}, s)
	if len(spec.Filters) != 10 {
		t.Fatalf("%d filters", len(spec.Filters))
	}
	vals := map[string]string{"min": "1", "max": "2", "type": "semi", "area": "a1", "q": strings.Repeat("x", 100)}
	for _, k := range []string{"f1", "f2", "f3", "f4", "f5", "f6"} {
		vals[k] = "12345.5"
	}
	q := readQuery(vals, spec, map[string]bool{"a1": true})
	a := snapshot("/buy", spec, q, []option{{Text: "a1", Label: strings.Repeat("Ä", 90)}}, s)
	raw, _ := json.Marshal(a)
	if len(raw) >= maxFilterBytes {
		t.Errorf("snapshot is %d bytes", len(raw))
	}
	if _, ok := verifyFilters(testKey, signFilters(testKey, raw)); !ok {
		t.Error("snapshot does not pass the signed field")
	}
	empty := snapshot("/buy", spec, readQuery(nil, spec, nil), nil, s)
	if empty.Title != "All listings" || len(empty.Filters) != 0 || len(empty.Q) != 0 {
		t.Errorf("empty = %+v", empty)
	}
	if bad := snapshot("//evil", spec, q, nil, s); bad.Path != "" {
		t.Errorf("path = %q", bad.Path)
	}
}

func TestAlertTitle(t *testing.T) {
	spec, q, areas, s := alertFixture(t)
	if got, want := alertTitle(spec, q, areas, s), `2+ size, Semi, £200k-£500k, F2, 55.5+ f3, Kingsbridge, Three, matching your search words`; got != want {
		t.Errorf("title = %q, want %q", got, want)
	}
	only := func(vals map[string]string) string {
		return alertTitle(spec, readQuery(vals, spec, nil), nil, s)
	}
	if got := only(map[string]string{"x": "y"}); got != "All listings" {
		t.Errorf("unknown key = %q", got)
	}
	words := spec
	words.Text = map[string]string{"alert_all": "All homes for sale"}
	if got := alertTitle(words, readQuery(map[string]string{"x": "y"}, words, nil), nil, s); got != "All homes for sale" {
		t.Errorf("kit words = %q", got)
	}
	if got := only(map[string]string{"min": "1500000"}); got != "from £1.5m" {
		t.Errorf("min only = %q", got)
	}
	if got := only(map[string]string{"max": "750"}); got != "up to £750" {
		t.Errorf("max only = %q", got)
	}
	eur := s
	eur.Currency = "CHF"
	if got := alertTitle(spec, readQuery(map[string]string{"min": "300000"}, spec, nil), nil, eur); got != "from CHF 300k" {
		t.Errorf("currency = %q", got)
	}
	long := readQuery(map[string]string{"area": "a1"}, spec, map[string]bool{"a1": true})
	if got := alertTitle(spec, long, []option{{Value: "a1", Text: "a1", Label: strings.Repeat("ä", 300)}}, s); utf8.RuneCountInString(got) != maxAlertTitle || !utf8.ValidString(got) {
		t.Errorf("long title has %d runes", utf8.RuneCountInString(got))
	}
	onlyQ := readQuery(map[string]string{"q": "my secret <b>name</b>"}, spec, nil)
	if got := alertTitle(spec, onlyQ, nil, s); got != "matching your search words" || strings.Contains(got, "secret") {
		t.Errorf("q only title = %q", got)
	}
}

// A snapshot of a realty search carries none of the directory fields.
func TestSnapshotRealtyHasNoDirectoryFields(t *testing.T) {
	spec, q, areas, s := alertFixture(t)
	raw, err := json.Marshal(snapshot("/buy", spec, q, areas, s))
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{`"desc"`, `"q_fields"`, `"q_attrs"`} {
		if strings.Contains(string(raw), k) {
			t.Errorf("snapshot holds %s: %s", k, raw)
		}
	}
}

func TestSnapshotKeepsQAttrs(t *testing.T) {
	spec, q, areas, s := alertFixture(t)
	spec.QAttrs = []string{"style"}
	a := snapshot("/buy", spec, q, areas, s)
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	var back alertFilters
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	spec2, q2 := back.spec()
	w1, args1 := alertWhere(spec, q, s)
	w2, args2 := alertWhere(spec2, q2, s)
	if len(back.QAttrs) != 1 || w1 != w2 || len(args1) != len(args2) {
		t.Fatalf("q_attrs lost: %v\n%s\n%s", back.QAttrs, w1, w2)
	}
	if !strings.Contains(w1, "COALESCE(facets ->> ") || len(args1) < 9 {
		t.Errorf("fixture does not search the attribute: %s", w1)
	}
}

func TestAlertTitleAutoSelectUsesOptionLabel(t *testing.T) {
	title := func(opts []option, v string) string {
		spec := searchSpec{Filters: []filterSpec{{Key: "cat", Kind: "select", Auto: true, Options: opts}}}
		return alertTitle(spec, searchQuery{Vals: map[string]string{"cat": v}}, nil, defaultSettings())
	}
	if got := title([]option{{Value: "design", Text: "design", Label: "Product design"}}, "design"); got != "Product design" {
		t.Errorf("label title = %q", got)
	}
	if got := title([]option{{Value: "design", Text: "design", Label: "Design (4)"}}, "design"); got != "Design" {
		t.Errorf("counted label title = %q", got)
	}
	if got := title(nil, "full_time"); got != "Full time" {
		t.Errorf("no options title = %q", got)
	}
	if got := title([]option{{Value: "design", Text: "design", Label: "Design"}}, "design"); got != "Design" {
		t.Errorf("plain title = %q", got)
	}
}
