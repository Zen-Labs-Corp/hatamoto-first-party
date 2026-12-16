package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func autoProps() map[string]any {
	return map[string]any{"filters": []any{
		fm("key", "f1", "attr", "brand", "options", "auto"),
		fm("key", "f2", "attr", "series", "options", "auto", "depends_on", "f1"),
		fm("key", "f3", "attr", "size.value", "kind", "max", "options", "auto"),
		fm("key", "f4", "attr", "style", "options", []any{"semi", "terrace"}),
	}}
}

func TestAutoSQLBindsValue(t *testing.T) {
	s := defaultSettings()
	spec := parseSpec(autoProps(), s)
	q := readQuery(map[string]string{"f1": "x'); drop", "f2": "Series B"}, spec, nil)
	b := buildSearch(spec, q, s, false)
	page, args := b.pageSQL(12, 0)
	if strings.Contains(page, "drop") || strings.Contains(page, "brand") {
		t.Errorf("value or name in SQL: %s", page)
	}
	if !slices.Contains(args, any("x'); drop")) || !contains(page, "->> $") {
		t.Errorf("args = %v\n%s", args, page)
	}
	assertGuardWords(t, page)
}

func TestWidenDropsDependents(t *testing.T) {
	s := defaultSettings()
	spec := parseSpec(autoProps(), s)
	q := readQuery(map[string]string{"f1": "Brand A", "f2": "Series B"}, spec, nil)
	b := buildSearch(spec, q, s, false)
	sql, args := b.widenSQL()
	if !contains(sql, "'h0', count(*) FILTER (WHERE true)") {
		t.Errorf("h0 keeps the child: %s", sql)
	}
	if !contains(sql, "'h1', count(*) FILTER (WHERE ") || contains(sql, "'h1', count(*) FILTER (WHERE true)") {
		t.Errorf("h1 lost the parent: %s", sql)
	}
	if !slices.Contains(args, any("Brand A")) {
		t.Errorf("args = %v", args)
	}
}

func TestHrefForDropsDependents(t *testing.T) {
	s := defaultSettings()
	spec := parseSpec(autoProps(), s)
	q := readQuery(map[string]string{"f1": "Brand A", "f2": "Series B"}, spec, nil)
	if got := hrefFor("/p", spec, q, "f1"); got != "/p" {
		t.Errorf("href = %s", got)
	}
	if got := hrefFor("/p", spec, q, "f2"); got != "/p?f1=Brand+A" {
		t.Errorf("href = %s", got)
	}
}

func TestAlertSnapshotRoundTripAuto(t *testing.T) {
	s := defaultSettings()
	spec := parseSpec(autoProps(), s)
	q := readQuery(map[string]string{"f1": "Brand A", "f2": "Series B", "f3": "50000", "f4": "semi"}, spec, nil)
	if len(q.Vals) != 4 {
		t.Fatalf("vals = %v", q.Vals)
	}
	snap := snapshot("/stock", spec, q, nil, s)
	raw, _ := json.Marshal(snap)
	var back alertFilters
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.V != 1 {
		t.Errorf("V = %d", back.V)
	}
	spec2, q2 := back.spec()
	want, wargs := buildSearch(spec, q, s, false).pageSQL(12, 0)
	got, gargs := buildSearch(spec2, q2, s, false).pageSQL(12, 0)
	if want != got || !slices.Equal(wargs, gargs) {
		t.Errorf("digest conditions differ:\n%s\n%s\n%v\n%v", want, got, wargs, gargs)
	}
	if !strings.Contains(snap.Title, "Brand A") || !strings.Contains(snap.Title, "up to 50000") {
		t.Errorf("title = %q", snap.Title)
	}
}

func TestAlertSnapshotWithoutAutoHasNoAutoKey(t *testing.T) {
	s := defaultSettings()
	spec := parseSpec(map[string]any{"filters": []any{fm("key", "f4", "attr", "style", "options", []any{"semi"})}}, s)
	q := readQuery(map[string]string{"f4": "semi"}, spec, nil)
	raw, _ := json.Marshal(snapshot("/stock", spec, q, nil, s))
	if strings.Contains(string(raw), `"auto"`) {
		t.Errorf("json = %s", raw)
	}
}

func TestAlertSpecDropsBadPath(t *testing.T) {
	a := alertFilters{V: 1, Filters: []alertFilter{{Key: "f1", Attr: "a.b.c.d", Kind: "range"}}, Q: map[string]string{"f1": "5"}}
	spec, q := a.spec()
	if len(spec.Filters) != 0 || len(q.Vals) != 0 {
		t.Errorf("spec = %+v q = %+v", spec, q)
	}
}
