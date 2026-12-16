package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"
)

// facetEntry is one fixture entry as the hand-written expectations see it.
type facetEntry struct {
	id      string
	brand   string // "" when the stored brand is not a scalar
	series  string
	size    float64
	hasSize bool // size.value is a number
	year    int
	visible bool // published and not in a hidden status
}

// facetFixture indexes 20 entries: three brands (one lower case), two series
// per brand, size.value 5000 to 100000, year 2014 to 2023; entry 16 holds an
// array as its brand, 17 a string as its size.value, 18 is withdrawn and 19
// is unpublished.
func facetFixture(t *testing.T) (*pgEnvT, []facetEntry) {
	t.Helper()
	e := openPG(t)
	brands := []string{"Brand A", "brand b", "Brand C"}
	var rows []entryRow
	var model []facetEntry
	for i := 1; i <= 20; i++ {
		fe := facetEntry{id: fmt.Sprintf("e%02d", i), brand: brands[i%3], size: float64(5000 * i), hasSize: true, year: 2014 + i%10, visible: true}
		fe.series = strings.ToUpper(fe.brand[len(fe.brand)-1:]) + fmt.Sprint(1+i%2)
		status := "available"
		var brand, sizeValue any = fe.brand, fe.size
		switch i {
		case 16:
			brand, fe.brand = []any{"Brand A"}, ""
		case 17:
			sizeValue, fe.hasSize = "12", false
		case 18:
			status, fe.visible = "withdrawn", false
		}
		rows = append(rows, entryRow{
			EntityID: fe.id, SchemaSlug: "listing", Status: status, Market: "sale", Currency: "GBP", LocationPrecision: "area",
			Name: "Entry " + fe.id, Version: 1, Path: "/entries/" + fe.id,
			Facets: map[string]any{"brand": brand, "series": fe.series, "size": map[string]any{"value": sizeValue, "unit": "u"}, "year": float64(fe.year)},
		})
		model = append(model, fe)
	}
	if err := upsertRows(rows); err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE lst_entries SET published = false WHERE entity_id = 'e19'`)
	model[18].visible = false
	return e, model
}

func facetsProps() map[string]any {
	return map[string]any{"filters": []any{
		fm("key", "f1", "attr", "brand", "options", "auto"),
		fm("key", "f2", "attr", "series", "options", "auto", "depends_on", "f1"),
		fm("key", "f3", "attr", "size.value", "kind", "max", "options", "auto", "step", "10000"),
		fm("key", "f4", "attr", "year", "kind", "min", "options", "auto"),
	}, "per_page": 50.0}
}

func runFacets(t *testing.T, query map[string]string, live bool) map[string]json.RawMessage {
	t.Helper()
	s := loadSettings()
	spec := parseSpec(facetsProps(), s)
	q := readQuery(query, spec, nil)
	sql, args := facetSQL(spec, buildSearch(spec, q, s, false), live)
	var doc map[string]json.RawMessage
	if err := dbJSON(sql, &doc, args...); err != nil {
		t.Fatal(err)
	}
	return doc
}

type facetTriple struct {
	V string
	N int
	P string
}

func decodeTriples(t *testing.T, raw json.RawMessage) []facetTriple {
	t.Helper()
	var items []facetItem
	if err := json.Unmarshal(raw, &items); err != nil {
		t.Fatal(err)
	}
	var out []facetTriple
	for _, it := range items {
		_, v, _ := scalarOf(it.V)
		_, p, _ := scalarOf(it.Parent)
		out = append(out, facetTriple{v, it.N, p})
	}
	return out
}

func handBrands(model []facetEntry, keep func(facetEntry) bool, pair bool) []facetTriple {
	counts := map[[2]string]int{}
	for _, fe := range model {
		if fe.visible && fe.brand != "" && keep(fe) {
			if pair {
				counts[[2]string{fe.series, fe.brand}]++
			} else {
				counts[[2]string{fe.brand, ""}]++
			}
		}
	}
	var out []facetTriple
	for k, n := range counts {
		out = append(out, facetTriple{k[0], n, k[1]})
	}
	sort.Slice(out, func(a, b int) bool {
		if la, lb := strings.ToLower(out[a].V), strings.ToLower(out[b].V); la != lb {
			return la < lb
		}
		return out[a].V < out[b].V
	})
	return out
}

func TestPGFacetsAutoSelect(t *testing.T) {
	_, model := facetFixture(t)
	got := decodeTriples(t, runFacets(t, nil, false)["f1"])
	want := handBrands(model, func(facetEntry) bool { return true }, false)
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("brands\n got %v\nwant %v", got, want)
	}
	if len(got) != 3 || got[1].V != "brand b" {
		t.Errorf("order = %v", got)
	}
}

func TestPGFacetsAutoNumberRange(t *testing.T) {
	_, model := facetFixture(t)
	doc := runFacets(t, nil, false)
	check := func(key string, lo, hi float64) {
		var r struct{ Lo, Hi float64 }
		if err := json.Unmarshal(doc[key], &r); err != nil {
			t.Fatal(err)
		}
		if r.Lo != lo || r.Hi != hi {
			t.Errorf("%s = %+v, want %v..%v", key, r, lo, hi)
		}
	}
	lo, hi := 1e12, 0.0
	ylo, yhi := 1e12, 0.0
	for _, fe := range model {
		if !fe.visible {
			continue
		}
		ylo, yhi = min(ylo, float64(fe.year)), max(yhi, float64(fe.year))
		if fe.hasSize {
			lo, hi = min(lo, fe.size), max(hi, fe.size)
		}
	}
	check("f3", lo, hi)
	check("f4", ylo, yhi)
	s := loadSettings()
	spec := applyFacets(parseSpec(facetsProps(), s), searchQuery{}, doc)
	if n := len(spec.Filters[2].Options); n < 2 || n > maxAutoOptions {
		t.Errorf("%d steps", n)
	}
}

func TestPGFacetsFilteredCounts(t *testing.T) {
	_, model := facetFixture(t)
	query := map[string]string{"f4": "2018", "f1": "Brand A"}
	doc := runFacets(t, query, true)
	got := decodeTriples(t, doc["f1"])
	want := handBrands(model, func(fe facetEntry) bool { return fe.year >= 2018 }, false)
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("f1 counts (own value must not narrow them)\n got %v\nwant %v", got, want)
	}
	unfiltered := decodeTriples(t, runFacets(t, nil, false)["f1"])
	if fmt.Sprint(got) == fmt.Sprint(unfiltered) {
		t.Error("the year filter did not shrink the counts")
	}
}

func TestPGFacetsDependent(t *testing.T) {
	_, model := facetFixture(t)
	got := decodeTriples(t, runFacets(t, nil, false)["f2"])
	want := handBrands(model, func(facetEntry) bool { return true }, true)
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("series pairs\n got %v\nwant %v", got, want)
	}
	s := loadSettings()
	spec := parseSpec(facetsProps(), s)
	orphan := func(parent, child string) bool {
		q := readQuery(map[string]string{"f1": parent, "f2": child}, spec, nil)
		sql, args := orphanSQL(spec, q, buildSearch(spec, q, s, false))
		var found map[string]bool
		if err := dbJSON(sql, &found, args...); err != nil {
			t.Fatal(err)
		}
		return found["f2"]
	}
	if !orphan("Brand A", "A1") && !orphan("Brand A", "A2") {
		t.Error("a real pair was called an orphan")
	}
	if orphan("Brand A", "C1") {
		t.Error("a foreign series was not called an orphan")
	}
}

func TestPGKindMaxDottedPath(t *testing.T) {
	_, model := facetFixture(t)
	props := map[string]any{"filters": []any{
		fm("key", "f5", "attr", "size.value", "kind", "max"),
		fm("key", "f6", "attr", "year", "kind", "min"),
	}, "per_page": 50.0}
	ids, total, _ := runSearch(t, props, map[string]string{"f5": "50000", "f6": "2016"})
	var want []string
	for _, fe := range model {
		if fe.visible && fe.hasSize && fe.size <= 50000 && fe.year >= 2016 {
			want = append(want, fe.id)
		}
	}
	slices.Sort(ids)
	if fmt.Sprint(ids) != fmt.Sprint(want) || total != len(want) || len(want) == 0 {
		t.Errorf("ids %v total %d, want %v", ids, total, want)
	}
}
