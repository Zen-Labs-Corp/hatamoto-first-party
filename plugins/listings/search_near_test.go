package main

import (
	"strconv"
	"strings"
	"testing"
)

func TestParseNear(t *testing.T) {
	cases := []struct {
		in   string
		want *[2]float64
	}{
		{"52.51234,-1.9", &[2]float64{52.512, -1.9}},
		{"0.0004,-0.0004", &[2]float64{0, 0}},
		{"90,180", &[2]float64{90, 180}},
		{"-90,-180", &[2]float64{-90, -180}},
		{"91,0", nil}, {"0,181", nil}, {"", nil}, {"1", nil}, {"a,b", nil}, {"1,2,3", nil},
		{"1.123456789,2", nil}, {" 1,2", nil}, {"1;drop,2", nil}, {"1e3,2", nil},
	}
	for _, c := range cases {
		got := parseNear(c.in)
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("parseNear(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func nearSpec(t *testing.T, extra map[string]any) searchSpec {
	t.Helper()
	props := map[string]any{"sort": map[string]any{"options": []any{"newest", "distance"}}}
	for k, v := range extra {
		props[k] = v
	}
	return parseSpec(props, defaultSettings())
}

func TestReadQueryNear(t *testing.T) {
	spec := nearSpec(t, nil)
	if q := readQuery(map[string]string{"near": "52.5,-1.9"}, spec, nil); q.Near == nil || q.Sort != "distance" {
		t.Errorf("near without sort: %+v", q)
	}
	if q := readQuery(map[string]string{"near": "52.5,-1.9", "sort": "newest"}, spec, nil); q.Near == nil || q.Sort != "newest" {
		t.Errorf("near with sort: %+v", q)
	}
	if q := readQuery(map[string]string{"sort": "distance"}, spec, nil); q.Near != nil || q.Sort != "newest" {
		t.Errorf("distance without a point: %+v", q)
	}
	if q := readQuery(map[string]string{"near": "95,1"}, spec, nil); q.Near != nil || q.Sort != "newest" {
		t.Errorf("bad near: %+v", q)
	}
	plain := parseSpec(map[string]any{}, defaultSettings())
	if q := readQuery(map[string]string{"near": "52.5,-1.9"}, plain, nil); q.Near != nil || q.Sort != "newest" {
		t.Errorf("near without the distance sort: %+v", q)
	}
	dflt := nearSpec(t, map[string]any{"sort": map[string]any{"options": []any{"distance", "price_asc"}, "default": "distance"}})
	if q := readQuery(nil, dflt, nil); q.Sort != "price_asc" {
		t.Errorf("default distance without a point: %+v", q)
	}
}

func TestHrefKeepsNear(t *testing.T) {
	spec := nearSpec(t, nil)
	q := readQuery(map[string]string{"near": "52.51234,-1.9", "page": "2"}, spec, nil)
	if got := hrefFor("/p", spec, q, ""); got != "/p?near=52.512%2C-1.900&page=2" {
		t.Errorf("href = %s", got)
	}
	q = readQuery(map[string]string{"near": "52.5,-1.9", "sort": "newest"}, spec, nil)
	if got := hrefFor("/p", spec, q, ""); got != "/p?near=52.500%2C-1.900&sort=newest" {
		t.Errorf("href = %s", got)
	}
}

func TestNearSQL(t *testing.T) {
	s := defaultSettings()
	spec := nearSpec(t, nil)
	plain := buildSearch(spec, readQuery(nil, spec, nil), s, false)
	psql, _ := plain.pageSQL(10, 0)
	if strings.Contains(psql, "dist") || strings.Contains(psql, "lst_geocode") || !strings.Contains(psql, "FROM lst_entries WHERE") {
		t.Errorf("no point changed the statement:\n%s", psql)
	}
	near := buildSearch(spec, readQuery(map[string]string{"near": "52.5,-1.9"}, spec, nil), s, false)
	nsql, args := near.pageSQL(10, 0)
	if !strings.Contains(nsql, "ORDER BY dist ASC NULLS LAST, entity_id") || !strings.Contains(nsql, "x.dist ASC NULLS LAST") {
		t.Errorf("order:\n%s", nsql)
	}
	if strings.Contains(nsql, "52.5") || strings.Contains(nsql, "1.9") {
		t.Error("the point is in the SQL text")
	}
	var found int
	for _, a := range args {
		if a == 52.5 || a == -1.9 {
			found++
		}
	}
	if found != 2 {
		t.Errorf("point args = %v", args)
	}
	msql, _ := near.mapSQL(10)
	if !strings.Contains(msql, "AS dist") {
		t.Errorf("map statement lacks dist:\n%s", msql)
	}
	// A distance sort with no point never reaches SQL.
	q := readQuery(nil, spec, nil)
	q.Sort = "distance"
	if b := buildSearch(spec, q, s, false); b.Order != orders["newest"] {
		t.Errorf("order without a point = %s", b.Order)
	}
}

func TestNearCards(t *testing.T) {
	spec := nearSpec(t, nil)
	s := defaultSettings()
	// An area-precision row: the distance is to the public point, and the
	// stored point appears nowhere.
	lat, lng := 52.123456, -1.987654
	row := searchRow{ID: "a1", Name: "A", Path: "/a", Lat: &lat, Lng: &lng, Precision: "area"}
	near := [2]float64{52.0, -2.0}
	res := searchResult{Total: 1, Rows: []searchRow{row, {ID: "b", Name: "B", Path: "/b"}}}
	q := readQuery(map[string]string{"near": "52,-2"}, spec, nil)
	v := searchView("/p", spec, q, res, nil, nil, false, s, true)
	cards := cardsOf(v)
	plat, plng, _ := publicPoint("a1", lat, lng, "area", s.AreaRadiusM)
	want := strings.ReplaceAll("{d} km", "{d}", fmtOne(greatCircleM(near[0], near[1], plat, plng)/1000))
	if cards[0]["distance"] != want {
		t.Errorf("distance = %v, want %s", cards[0]["distance"], want)
	}
	if _, ok := cards[1]["distance"]; ok {
		t.Error("a row without a point has a distance")
	}
	html := renderSection(t, "listing_search", map[string]any{"lst": v})
	for _, bad := range []string{"52.1234", "1.9876", "52.123", "1.987"} {
		if strings.Contains(html, bad) {
			t.Errorf("html shows stored point digits %q", bad)
		}
	}
	if !strings.Contains(html, `class="lst-distance"`) {
		t.Error("no distance in html")
	}
	// Exact precision uses the stored point.
	exact := searchRow{ID: "e", Name: "E", Path: "/e", Lat: &lat, Lng: &lng, Precision: "exact"}
	c := cardsOf(searchView("/p", spec, q, searchResult{Total: 1, Rows: []searchRow{exact}}, nil, nil, false, s, false))
	if got, want := c[0]["distance"], strings.ReplaceAll("{d} km", "{d}", fmtOne(greatCircleM(near[0], near[1], lat, lng)/1000)); got != want {
		t.Errorf("exact distance = %v, want %s", got, want)
	}
	mi := nearSpec(t, map[string]any{"units": "mi"})
	c = cardsOf(searchView("/p", mi, q, searchResult{Total: 1, Rows: []searchRow{exact}}, nil, nil, false, s, false))
	if got := c[0]["distance"].(string); !strings.HasSuffix(got, " mi") {
		t.Errorf("miles = %v", got)
	}
}

func fmtOne(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }

func TestNearButton(t *testing.T) {
	s := defaultSettings()
	on := nearSpec(t, map[string]any{"near": true})
	q := readQuery(map[string]string{"near": "52.5,-1.9"}, on, nil)
	v := searchView("/p", on, q, searchResult{}, nil, nil, false, s, true)
	if v["near_button"] != true || v["near_value"] != "52.500,-1.900" || v["near_label"] != "Use my location" {
		t.Errorf("view = %v", v)
	}
	html := renderSection(t, "listing_search", map[string]any{"lst": v})
	if !strings.Contains(html, `data-lst-near hidden`) || !strings.Contains(html, `name="near" value="52.500,-1.900"`) {
		t.Errorf("button html:\n%s", html)
	}
	if v := searchView("/p", on, q, searchResult{}, nil, nil, false, s, false); v["near_button"] != nil {
		t.Error("a button without a map")
	}
	off := nearSpec(t, nil)
	if v := searchView("/p", off, readQuery(nil, off, nil), searchResult{}, nil, nil, false, s, true); v["near_button"] != nil {
		t.Error("a button without the prop")
	}
}
