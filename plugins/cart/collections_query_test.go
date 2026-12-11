package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func rulesColl() collection  { return collection{Slug: "r", Kind: kindRules, Match: matchAll} }
func manualColl() collection { return collection{Slug: "m", Kind: kindManual, Match: matchAll} }

func TestCollectionQueryMinMaxMinorUnits(t *testing.T) {
	v := parseCollectionQuery(map[string]string{qMin: "5", qMax: "20"}, rulesColl(), "GBP")
	if v.Min != 500 || v.Max != 2000 || !v.Filtered {
		t.Errorf("GBP = %+v", v)
	}
	v = parseCollectionQuery(map[string]string{qMin: "5", qMax: "20"}, rulesColl(), "JPY")
	if v.Min != 5 || v.Max != 20 {
		t.Errorf("JPY = %+v", v)
	}
	v = parseCollectionQuery(map[string]string{qMin: "0", qMax: "0"}, rulesColl(), "GBP")
	if v.Min != 0 || v.Max != 0 || v.Filtered {
		t.Errorf("zero = %+v", v)
	}
}

func TestCollectionQueryOpt(t *testing.T) {
	// The host decodes the query once; each pair keeps its own encoding.
	got := parseOptPairs("1:Red,2:M")
	if want := []optPair{{1, "Red"}, {2, "M"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("pairs = %v", got)
	}
	got = parseOptPairs("1:Red%2C blue,2%3AM")
	if want := []optPair{{1, "Red, blue"}, {2, "M"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("encoded comma = %v", got)
	}
	got = parseOptPairs("1:a,1:b,2:c,2:d,3:e,3:f,1:g")
	if len(got) != 6 {
		t.Errorf("7 pairs gave %d", len(got))
	}
	got = parseOptPairs("4:x,0:x,1:,x,1:%zz,12:x,1:ok,1:ok")
	if want := []optPair{{1, "ok"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("junk = %v", got)
	}
}

func TestCollectionQuerySortDefaults(t *testing.T) {
	if v := parseCollectionQuery(nil, rulesColl(), "GBP"); v.Sort != sortNew || v.Page != 1 {
		t.Errorf("rules = %+v", v)
	}
	if v := parseCollectionQuery(nil, manualColl(), "GBP"); v.Sort != sortManual {
		t.Errorf("manual = %+v", v)
	}
	for _, s := range []string{sortNew, sortPriceAsc, sortPriceDesc, sortTitle} {
		if v := parseCollectionQuery(map[string]string{qSort: s}, manualColl(), "GBP"); v.Sort != s {
			t.Errorf("sort %s = %s", s, v.Sort)
		}
	}
}

func TestCollectionQueryManualOnlyManual(t *testing.T) {
	if v := parseCollectionQuery(map[string]string{qSort: sortManual}, rulesColl(), "GBP"); v.Sort != sortNew {
		t.Errorf("rules collection took manual: %s", v.Sort)
	}
	if v := parseCollectionQuery(map[string]string{qSort: sortManual}, manualColl(), "GBP"); v.Sort != sortManual {
		t.Errorf("manual collection = %s", v.Sort)
	}
}

func TestCollectionQueryJunkIgnored(t *testing.T) {
	q := map[string]string{qMin: "-5", qMax: "1.5", qAvail: "yes", qOpt: ";;", qSort: "random", qPage: "abc"}
	v := parseCollectionQuery(q, rulesColl(), "GBP")
	if !reflect.DeepEqual(v, collectionView{Page: 1, Sort: sortNew}) {
		t.Errorf("junk = %+v", v)
	}
	for _, p := range []string{"0", "-1", "12345", " 2", ""} {
		if v := parseCollectionQuery(map[string]string{qPage: p}, rulesColl(), "GBP"); v.Page != 1 {
			t.Errorf("page %q = %d", p, v.Page)
		}
	}
	if v := parseCollectionQuery(map[string]string{qPage: "3"}, rulesColl(), "GBP"); v.Page != 3 {
		t.Errorf("page 3 = %d", v.Page)
	}
	if v := parseCollectionQuery(map[string]string{qMin: "1234567890"}, rulesColl(), "GBP"); v.Min != 0 {
		t.Errorf("ten digits = %d", v.Min)
	}
}

func summaryIDs(items []memberSummary) string {
	s := ""
	for _, m := range items {
		s += m.ID + " "
	}
	return s
}

func TestApplyViewFilters(t *testing.T) {
	items := []memberSummary{
		{ID: "a", Price: 500, At: 3, Name: "b", Keys: []string{""}, Opts: [3][]string{{"Red", "Blue"}, {"M"}}},
		{ID: "b", Price: 1500, At: 1, Name: "c", Keys: []string{""}, Opts: [3][]string{{"Green"}, {"L"}}},
		{ID: "c", Price: 2500, At: 2, Name: "a", Keys: []string{""}, Opts: [3][]string{{"Red"}, {"L"}}},
	}
	stock := map[string]map[string]int{"a": {"": 0}, "b": {"": 2}, "c": {"": 1}}
	view := func(v collectionView) string {
		v.Page = 1
		page, _, _ := applyView(items, v, stock, "")
		return summaryIDs(page)
	}
	if got := view(collectionView{Sort: sortManual, Min: 1000}); got != "b c " {
		t.Errorf("min = %q", got)
	}
	if got := view(collectionView{Sort: sortManual, Max: 1500}); got != "a b " {
		t.Errorf("max = %q", got)
	}
	if got := view(collectionView{Sort: sortManual, Avail: true}); got != "b c " {
		t.Errorf("avail = %q", got)
	}
	if got := view(collectionView{Sort: sortManual, Opts: []optPair{{1, "Red"}, {1, "Green"}}}); got != "a b c " {
		t.Errorf("same position any = %q", got)
	}
	if got := view(collectionView{Sort: sortManual, Opts: []optPair{{1, "Red"}, {2, "L"}}}); got != "c " {
		t.Errorf("different positions all = %q", got)
	}
	for sort, want := range map[string]string{sortNew: "a c b ", sortPriceAsc: "a b c ", sortPriceDesc: "c b a ", sortTitle: "c a b ", sortManual: "a b c "} {
		if got := view(collectionView{Sort: sort}); got != want {
			t.Errorf("sort %s = %q, want %q", sort, got, want)
		}
	}
}

func TestApplyViewNewTiesKeepManualOrder(t *testing.T) {
	items := []memberSummary{{ID: "x", At: 5}, {ID: "y", At: 5}, {ID: "z", At: 9}}
	page, _, _ := applyView(items, collectionView{Sort: sortNew, Page: 1}, nil, "")
	if got := summaryIDs(page); got != "z x y " {
		t.Errorf("ties = %q", got)
	}
}

func TestApplyViewPaging24Clamp(t *testing.T) {
	var items []memberSummary
	for i := 0; i < 50; i++ {
		items = append(items, memberSummary{ID: fmt.Sprintf("p%02d", i)})
	}
	page, total, pages := applyView(items, collectionView{Sort: sortManual, Page: 1}, nil, "")
	if len(page) != 24 || total != 50 || pages != 3 || page[0].ID != "p00" {
		t.Errorf("page 1: %d %d %d", len(page), total, pages)
	}
	page, _, _ = applyView(items, collectionView{Sort: sortManual, Page: 3}, nil, "")
	if len(page) != 2 || page[0].ID != "p48" {
		t.Errorf("page 3: %v", summaryIDs(page))
	}
	page, _, pages = applyView(items, collectionView{Sort: sortManual, Page: 999}, nil, "")
	if len(page) != 2 || pages != 3 {
		t.Errorf("clamped: %d %d", len(page), pages)
	}
	page, total, pages = applyView(nil, collectionView{Page: 4}, nil, "")
	if len(page) != 0 || total != 0 || pages != 1 {
		t.Errorf("empty: %d %d %d", len(page), total, pages)
	}
}

func TestSavedSortIsTheDefaultView(t *testing.T) {
	c := rulesColl()
	c.Sort = sortPriceAsc
	if v := parseCollectionQuery(nil, c, "GBP"); v.Sort != sortPriceAsc {
		t.Errorf("saved sort ignored: %s", v.Sort)
	}
	if v := parseCollectionQuery(map[string]string{qSort: sortTitle}, c, "GBP"); v.Sort != sortTitle {
		t.Errorf("query sort lost: %s", v.Sort)
	}
	if got := collectionHref(c, collectionView{Page: 1, Sort: sortPriceAsc}, "GBP"); strings.Contains(got, qSort+"=") {
		t.Errorf("default sort in the link: %s", got)
	}
	c.Sort = sortManual // not valid for a rules collection
	if v := parseCollectionQuery(nil, c, "GBP"); v.Sort != sortNew {
		t.Errorf("manual sort on a rules collection: %s", v.Sort)
	}
	m := manualColl()
	m.Sort = sortTitle
	if v := parseCollectionQuery(nil, m, "GBP"); v.Sort != sortTitle {
		t.Errorf("manual collection saved sort: %s", v.Sort)
	}
}
