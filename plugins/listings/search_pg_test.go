package main

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"testing"
)

// searchFixture indexes 60 entries: price 110,000 to 700,000, size 1 to 4,
// every third a "flat", every tenth sold, every tenth from 5 withdrawn.
func searchFixture(t *testing.T) *pgEnvT {
	t.Helper()
	e := openPG(t)
	var rows []entryRow
	for i := 1; i <= 60; i++ {
		price := int64(100000+i*10000) * 100
		status := "available"
		switch i % 10 {
		case 0:
			status = "sold"
		case 5:
			status = "withdrawn"
		}
		kind := "semi"
		if i%3 == 0 {
			kind = "flat"
		}
		rows = append(rows, entryRow{
			EntityID: fmt.Sprintf("e%02d", i), SchemaSlug: "listing", Status: status, Market: "sale", PriceMinor: &price, Currency: "GBP",
			LocationPrecision: "area", Name: fmt.Sprintf("Entry %02d", i), Version: 1, Path: fmt.Sprintf("/entries/e%02d", i),
			Facets: map[string]any{"size": float64(1 + i%4), "kind": kind, "market": "sale", "town": "Kingsbridge"},
		})
	}
	if err := upsertRows(rows); err != nil {
		t.Fatal(err)
	}
	// Distinct listed_at so the newest order is fully determined.
	seed(t, e, `UPDATE lst_entries SET listed_at = now() - (substr(entity_id, 2)::int || ' hours')::interval`)
	return e
}

func searchProps2() map[string]any {
	return map[string]any{
		"filters": []any{
			map[string]any{"key": "min"}, map[string]any{"key": "max"},
			map[string]any{"key": "f1", "attr": "size", "kind": "range", "options": []any{1.0, 2.0, 3.0, 4.0}},
			map[string]any{"key": "type", "attr": "kind", "options": []any{"semi", "flat"}},
		},
		"fixed":    map[string]any{"market": "sale"},
		"sort":     map[string]any{"options": []any{"newest", "oldest", "price_asc", "price_desc"}},
		"per_page": 5.0,
	}
}

// runSearch runs the page statement for a query and returns ids and total.
func runSearch(t *testing.T, props map[string]any, query map[string]string) (ids []string, total int, b searchSQL) {
	t.Helper()
	s := loadSettings()
	spec := parseSpec(props, s)
	q := readQuery(query, spec, nil)
	b = buildSearch(spec, q, s, isArchive(spec, s))
	sql, args := b.pageSQL(spec.PerPage, (q.Page-1)*spec.PerPage)
	var res searchResult
	if err := dbJSON(sql, &res, args...); err != nil {
		t.Fatal(err)
	}
	for _, r := range res.Rows {
		ids = append(ids, r.ID)
	}
	return ids, res.Total, b
}

func handIDs(t *testing.T, e *pgEnvT, where, order string, limit, offset int) []string {
	t.Helper()
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.Query(ctx, fmt.Sprintf("SELECT entity_id FROM lst_entries WHERE %s ORDER BY %s LIMIT %d OFFSET %d", where, order, limit, offset))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out = append(out, id)
	}
	return out
}

const handBase = `status NOT IN ('withdrawn', 'sold', 'let') AND facets ->> 'market' = 'sale'`

// TestPGSearchPage: the filtered, sorted, paged rows and the total equal an
// independent hand-written query (A1).
func TestPGSearchPage(t *testing.T) {
	e := searchFixture(t)
	query := map[string]string{"min": "200000", "max": "500000", "f1": "2", "sort": "price_asc", "page": "2"}
	ids, total, _ := runSearch(t, searchProps2(), query)
	where := handBase + ` AND price_minor >= 20000000 AND price_minor <= 50000000 AND (facets ->> 'size')::numeric >= 2`
	want := handIDs(t, e, where, "price_minor ASC, entity_id", 5, 5)
	if len(want) != 5 || !slices.Equal(ids, want) {
		t.Fatalf("rows %v, want %v", ids, want)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE `+where); int(n) != total || total < 11 {
		t.Fatalf("total %d, hand count %d", total, n)
	}

	ids, total, _ = runSearch(t, searchProps2(), map[string]string{"type": "flat", "sort": "newest"})
	if want = handIDs(t, e, handBase+` AND facets @> '{"kind":"flat"}'`, "listed_at DESC, entity_id", 5, 0); !slices.Equal(ids, want) || total != 16 {
		t.Fatalf("flat: %v total %d, want %v / 16", ids, total, want)
	}

	// Hidden and archived statuses never show on a normal page.
	ids, total, _ = runSearch(t, searchProps2(), map[string]string{"sort": "oldest", "page": "1"})
	if total != 60-6-6 {
		t.Errorf("unfiltered total = %d, want 48", total)
	}
	for _, id := range ids {
		if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = $1 AND status <> 'available'`, id); n != 0 {
			t.Errorf("%s is not available", id)
		}
	}
}

// TestPGSearchArchive: a fixed archived status shows only that status.
func TestPGSearchArchive(t *testing.T) {
	e := searchFixture(t)
	props := searchProps2()
	props["fixed"] = map[string]any{"status": "sold"}
	ids, total, _ := runSearch(t, props, map[string]string{"sort": "price_desc"})
	if total != 6 {
		t.Fatalf("archive total = %d, want 6", total)
	}
	if want := handIDs(t, e, `status = 'sold'`, "price_minor DESC, entity_id", 5, 0); !slices.Equal(ids, want) {
		t.Fatalf("rows %v, want %v", ids, want)
	}
	props["fixed"] = map[string]any{"status": []any{"sold", "withdrawn"}}
	if _, total, _ = runSearch(t, props, nil); total != 6 {
		t.Errorf("hidden status shown on an archive page: total %d", total)
	}
}

// TestPGSearchWiden: each hN counts the matches when filter N is dropped.
func TestPGSearchWiden(t *testing.T) {
	e := searchFixture(t)
	query := map[string]string{"min": "600000", "type": "flat", "f1": "4", "max": "150000"}
	_, total, b := runSearch(t, searchProps2(), query)
	if total != 0 {
		t.Fatalf("total = %d, want 0", total)
	}
	sql, args := b.widenSQL()
	var got map[string]int
	if err := dbJSON(sql, &got, args...); err != nil {
		t.Fatal(err)
	}
	// User conditions in spec order: min, max, f1, type.
	conds := []string{`price_minor >= 60000000`, `price_minor <= 15000000`, `(facets ->> 'size')::numeric >= 4`, `facets @> '{"kind":"flat"}'`}
	if len(got) != 4 {
		t.Fatalf("widen = %v", got)
	}
	for i := range conds {
		var rest []string
		for j, c := range conds {
			if j != i {
				rest = append(rest, c)
			}
		}
		where := handBase
		for _, c := range rest {
			where += " AND " + c
		}
		if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE `+where); int(n) != got[fmt.Sprintf("h%d", i)] {
			t.Errorf("h%d = %d, hand count %d", i, got[fmt.Sprintf("h%d", i)], n)
		}
	}
}

// TestPGSearchText: q matches the address fields as plain text.
func TestPGSearchText(t *testing.T) {
	e := searchFixture(t)
	seed(t, e, `UPDATE lst_entries SET facets = facets || '{"address_line":"4 Orchard Row"}'::jsonb WHERE entity_id = 'e01'`)
	for q, want := range map[string]int{"orchard": 1, "kingsbridge": 48, "50%": 0, "x'); DROP TABLE lst_entries;--": 0} {
		if _, total, _ := runSearch(t, searchProps2(), map[string]string{"q": q}); total != want {
			t.Errorf("q %q: total %d, want %d", q, total, want)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries`); n != 60 {
		t.Fatal("table changed")
	}
}

// TestPGSearchWords: every word of q must match some searched field or attribute.
func TestPGSearchWords(t *testing.T) {
	e := searchFixture(t)
	seed(t, e, `UPDATE lst_entries SET facets = facets || '{"series":"alpha","colour":"blue"}'::jsonb WHERE entity_id = 'e01'`)
	seed(t, e, `UPDATE lst_entries SET facets = facets || '{"series":"alpha","colour":"red"}'::jsonb WHERE entity_id = 'e02'`)
	props := searchProps2()
	props["q_attrs"] = []any{"series", "colour"}
	for q, want := range map[string][]string{"alpha blue": {"e01"}, "blue alpha": {"e01"}, "alpha": {"e01", "e02"}, "alpha green": nil} {
		ids, _, _ := runSearch(t, props, map[string]string{"q": q})
		slices.Sort(ids)
		if !slices.Equal(ids, want) {
			t.Errorf("q %q: %v, want %v", q, ids, want)
		}
	}
}

// dirFixture indexes four directory entries: l1 in area A3 (A3 < A2 < A1) with
// three categories, the first below the category c0; l2 in A2; l3 in A1; l4
// with no references.
func dirFixture(t *testing.T) *pgEnvT {
	t.Helper()
	e := openPG(t)
	row := func(id, name, area string, refs, ancestors []string, text string) entryRow {
		var areaID *string
		if area != "" {
			areaID = &area
		}
		return entryRow{EntityID: id, SchemaSlug: "listing", Status: "open", Currency: "GBP", LocationPrecision: "area", Name: name,
			Version: 1, Path: "/d/" + id, AreaID: areaID, Refs: refs, Ancestors: ancestors, SearchText: text,
			Facets: map[string]any{"market": "sale"}}
	}
	err := upsertRows([]entryRow{
		row("l1", "Harbour Cafe", "A3", []string{"A3", "c1", "c2", "c3"}, []string{"A2", "A1", "c0"}, "Fresh bread. Cafes Pubs Bars"),
		row("l2", "Old Pub", "A2", []string{"A2", "c2"}, []string{"A1"}, "Ales. Pubs"),
		row("l3", "Wine Bar", "A1", []string{"A1", "c3"}, nil, "Wine. Bars"),
		row("l4", "Plain", "", nil, nil, ""),
	})
	if err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE lst_entries SET listed_at = now() - (substr(entity_id, 2)::int || ' hours')::interval`)
	return e
}

func runDir(t *testing.T, props map[string]any, query map[string]string) []string {
	t.Helper()
	s := loadSettings()
	spec := parseSpec(props, s)
	for i, f := range spec.Filters {
		if f.Kind == "ref_any" {
			spec.Filters[i].Options = []option{{Text: "c0"}, {Text: "c1"}, {Text: "c2"}, {Text: "c3"}}
		}
	}
	q := readQuery(query, spec, map[string]bool{"A1": true, "A2": true, "A3": true})
	sql, args := buildSearch(spec, q, s, false).pageSQL(20, 0)
	var res searchResult
	if err := dbJSON(sql, &res, args...); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range res.Rows {
		ids = append(ids, r.ID)
	}
	return ids
}

// TestPGSearchDirectory: ref_any, area descendants and q_fields give the rows
// of independent hand-written queries.
func TestPGSearchDirectory(t *testing.T) {
	e := dirFixture(t)
	filters := func(fs ...map[string]any) map[string]any {
		l := make([]any, len(fs))
		for i, f := range fs {
			l[i] = f
		}
		return map[string]any{"filters": l}
	}
	check := func(name string, props map[string]any, query map[string]string, where string) {
		t.Helper()
		got := runDir(t, props, query)
		want := handIDs(t, e, where, "listed_at DESC, entity_id", 20, 0)
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	area := map[string]any{"key": "area"}
	areaDesc := map[string]any{"key": "area", "descendants": true}
	check("area equality", filters(area), map[string]string{"area": "A1"}, `area_id = 'A1'`)
	check("area descendants", filters(areaDesc), map[string]string{"area": "A1"}, `area_id = 'A1' OR 'A1' = ANY(ancestors)`)
	check("area leaf", filters(areaDesc), map[string]string{"area": "A3"}, `area_id = 'A3'`)
	any1 := map[string]any{"key": "f1", "kind": "ref_any"}
	check("one category", filters(any1), map[string]string{"f1": "c1"}, `'c1' = ANY(refs)`)
	check("any of two", filters(any1), map[string]string{"f1": "c2,c3"}, `'c2' = ANY(refs) OR 'c3' = ANY(refs)`)
	check("no descendants", filters(any1), map[string]string{"f1": "c0"}, `'c0' = ANY(refs)`)
	check("descendants", filters(map[string]any{"key": "f1", "kind": "ref_any", "descendants": true}), map[string]string{"f1": "c0"}, `'c0' = ANY(refs) OR 'c0' = ANY(ancestors)`)
	check("unknown id ignored", filters(any1), map[string]string{"f1": "c9"}, `true`)
	check("q name", map[string]any{"q_fields": []any{"name"}}, map[string]string{"q": "harbour"}, `name ILIKE '%harbour%'`)
	check("q text", map[string]any{"q_fields": []any{"text"}}, map[string]string{"q": "pubs"}, `search_text ILIKE '%pubs%'`)
	check("q default misses name", nil, map[string]string{"q": "harbour"}, `false`)
	check("q all", map[string]any{"q_fields": []any{"address", "name", "text"}}, map[string]string{"q": "wine"}, `name ILIKE '%wine%' OR search_text ILIKE '%wine%'`)
}

// TestPGSearchRating: rating and review orders put unrated rows last; rating_min
// and claimed keep what a hand-written query keeps.
func TestPGSearchRating(t *testing.T) {
	e := dirFixture(t)
	seed(t, e, `UPDATE lst_entries SET rating_avg = 4.8, rating_count = 3 WHERE entity_id = 'l1'`)
	seed(t, e, `UPDATE lst_entries SET rating_avg = 4.3, rating_count = 21, claimed = true WHERE entity_id = 'l2'`)
	seed(t, e, `UPDATE lst_entries SET rating_avg = 4.3, rating_count = 5 WHERE entity_id = 'l3'`)
	props := map[string]any{
		"sort": map[string]any{"options": []any{"newest", "rating", "reviews"}},
		"filters": []any{
			map[string]any{"key": "f1", "kind": "rating_min", "options": []any{3.0, 4.0, 4.5}},
			map[string]any{"key": "f2", "kind": "claimed"},
		},
	}
	for name, c := range map[string]struct {
		query map[string]string
		want  []string
	}{
		"rating":     {map[string]string{"sort": "rating"}, []string{"l1", "l2", "l3", "l4"}},
		"reviews":    {map[string]string{"sort": "reviews"}, []string{"l2", "l3", "l1", "l4"}},
		"rating_min": {map[string]string{"f1": "4", "sort": "rating"}, []string{"l1", "l2", "l3"}},
		"min 4.5":    {map[string]string{"f1": "4.5", "sort": "rating"}, []string{"l1"}},
		"claimed":    {map[string]string{"f2": "1"}, []string{"l2"}},
		"both":       {map[string]string{"f1": "4.5", "f2": "1"}, nil},
	} {
		got := runDir(t, props, c.query)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	if want := handIDs(t, e, `rating_count > 0 AND rating_avg >= 4`, "rating_avg DESC, entity_id", 10, 0); !slices.Equal(want, []string{"l1", "l2", "l3"}) {
		t.Errorf("hand query = %v", want)
	}
}

// TestPGSearchNear: the distance order puts the nearest point first and rows
// without a point last; the manual pair wins over a cached geocode pair.
func TestPGSearchNear(t *testing.T) {
	e := dirFixture(t)
	seed(t, e, `UPDATE lst_entries SET latitude = 52.10, longitude = -1.90 WHERE entity_id = 'l1'`)
	seed(t, e, `UPDATE lst_entries SET latitude = 52.50, longitude = -1.90 WHERE entity_id = 'l2'`)
	seed(t, e, `UPDATE lst_entries SET address_hash = 'h3' WHERE entity_id = 'l3'`)
	seed(t, e, `INSERT INTO lst_geocode (address_hash, latitude, longitude) VALUES ('h3', 52.30, -1.90)`)
	props := map[string]any{"sort": map[string]any{"options": []any{"newest", "distance"}}}
	for name, c := range map[string]struct {
		query map[string]string
		want  []string
	}{
		"from the south": {map[string]string{"near": "52.0,-1.9"}, []string{"l1", "l3", "l2", "l4"}},
		"from the north": {map[string]string{"near": "52.6,-1.9"}, []string{"l2", "l3", "l1", "l4"}},
		"no point":       {map[string]string{"sort": "distance"}, []string{"l1", "l2", "l3", "l4"}},
	} {
		if got := runDir(t, props, c.query); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	s := loadSettings()
	spec := parseSpec(props, s)
	q := readQuery(map[string]string{"near": "52.0,-1.9"}, spec, nil)
	sql, args := buildSearch(spec, q, s, false).pageSQL(2, 1)
	var res searchResult
	if err := dbJSON(sql, &res, args...); err != nil {
		t.Fatal(err)
	}
	if res.Total != 4 || len(res.Rows) != 2 || res.Rows[0].ID != "l3" || res.Rows[0].Lat == nil || *res.Rows[0].Lat != 52.30 {
		t.Errorf("page 2: %+v", res)
	}
	msql, margs := buildSearch(spec, q, s, false).mapSQL(10)
	var pts []mapRow
	if err := dbJSON(msql, &pts, margs...); err != nil || len(pts) != 3 || pts[0].ID != "l1" || pts[2].ID != "l2" {
		t.Errorf("map order: %v %+v", err, pts)
	}
}

// TestPGSearchNearPublicPoint: the distance order follows the public point the
// cards show, not the stored one. The stored points of area-precision rows move
// inside their grid cell and the order stays that of publicPoint; an exact row
// keeps its stored point.
func TestPGSearchNearPublicPoint(t *testing.T) {
	e := dirFixture(t)
	seed(t, e, `UPDATE lst_entries SET location_precision = 'exact' WHERE entity_id = 'l4'`)
	s := loadSettings()
	dLat := float64(s.AreaRadiusM) / metresPerDegree
	cLat := (math.Floor(52.5/dLat) + 0.5) * dLat
	dLng := float64(s.AreaRadiusM) / (metresPerDegree * lngScale(cLat))
	cLng := (math.Floor(-1.9/dLng) + 0.5) * dLng
	props := map[string]any{"sort": map[string]any{"options": []any{"newest", "distance"}}}
	near := [2]float64{52.5, -1.9}
	ids := []string{"l1", "l2", "l3", "l4"}
	for _, spread := range []float64{0.05, -0.05, 0.2} {
		type pd struct {
			id string
			d  float64
		}
		var ps []pd
		for i, id := range ids {
			// Inside the cell, apart per row and per round.
			lat := cLat + dLat*spread*float64(i+1)/4
			lng := cLng - dLng*spread*float64(4-i)/4
			seed(t, e, fmt.Sprintf(`UPDATE lst_entries SET latitude = %v, longitude = %v WHERE entity_id = '%s'`, lat, lng, id))
			prec := "area"
			if id == "l4" {
				prec = "exact"
			}
			plat, plng, _ := publicPoint(id, lat, lng, prec, s.AreaRadiusM)
			ps = append(ps, pd{id, math.Hypot(plat-near[0], (plng-near[1])*math.Cos(near[0]*math.Pi/180))})
		}
		slices.SortFunc(ps, func(a, b pd) int { return cmp.Compare(a.d, b.d) })
		var want []string
		for _, p := range ps {
			want = append(want, p.id)
		}
		got := runDir(t, props, map[string]string{"near": "52.5,-1.9"})
		if !slices.Equal(got, want) {
			t.Errorf("spread %v: order %v, want %v (by public point)", spread, got, want)
		}
	}
}
