package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const mapRows = `[
 {"id":"e1","path":"/entries/orchard-row","price_minor":42500000,"currency":"GBP","precision":"area","lat":51.5012,"lng":-0.1203},
 {"id":"e2","path":"/entries/quay","price_minor":115000,"currency":"GBP","precision":"exact","lat":51.2,"lng":-0.3},
 {"id":"e3","path":"/entries/none","price_minor":null,"currency":"GBP","precision":"exact","lat":51.1,"lng":-0.4}]`

func mapHost(t *testing.T) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "'currency', x.currency, 'precision'") {
			return mapRows, nil
		}
		return `{"total":0,"rows":[]}`, nil
	}
	return h
}

func mapBlock(mode string) sdk.Block {
	return sdk.Block{ID: "m1", Type: mapType, Content: map[string]any{"mode": mode, "label": "Find on the map"}}
}

func lstOf(t *testing.T, b sdk.Block) map[string]any {
	t.Helper()
	l, _ := b.Content["lst"].(map[string]any)
	if l == nil {
		t.Fatalf("block has no lst: %+v", b)
	}
	return l
}

func TestMapResultsUsePublicPoints(t *testing.T) {
	h := mapHost(t)
	p := searchPageCtx(t, nil, mapBlock("results"))
	out, err := searchPage(p)
	if err != nil {
		t.Fatal(err)
	}
	l := lstOf(t, out.Blocks[0])
	if l["mode"] != "results" || l["class"] != "lst-map lst-map-results" || l["label"] != "Find on the map" || l["credit"] != defaultTileCredit {
		t.Errorf("lst = %v", l)
	}
	var pts [][]any
	if err := json.Unmarshal([]byte(l["points"].(string)), &pts); err != nil || len(pts) != 3 {
		t.Fatalf("points %v err %v", l["points"], err)
	}
	lat, lng, r := publicPoint("e1", 51.5012, -0.1203, "area", 500)
	if pts[0][0] != lat || pts[0][1] != lng || pts[0][2] != float64(r) || pts[0][3] != "£425k" || pts[0][4] != "/entries/orchard-row" {
		t.Errorf("area point = %v", pts[0])
	}
	if pts[1][0] != 51.2 || pts[1][1] != -0.3 || pts[1][2] != 0.0 || pts[1][3] != "£1,150" {
		t.Errorf("exact point = %v", pts[1])
	}
	if pts[2][3] != "" {
		t.Errorf("no price, label %v", pts[2][3])
	}
	// the stored coordinates of an area entry never reach the view model
	raw, _ := json.Marshal(out)
	for _, bad := range []string{"51.5012", "-0.1203"} {
		if strings.Contains(string(raw), bad) {
			t.Errorf("the stored coordinate %s leaked", bad)
		}
	}
	if len(h.calls) != 1 || !strings.Contains(h.calls[0].sql, "lst_geocode") {
		t.Errorf("calls = %d", len(h.calls))
	}
}

func TestMapResultsFollowTheSearchBlock(t *testing.T) {
	h := mapHost(t)
	h.entities = func(fn string, args map[string]any) (string, error) {
		return `{"items":[{"id":"a1","name":"Dartmouth"}]}`, nil
	}
	s1 := sdk.Block{ID: "s1", Type: sectionType, Content: searchFixtureProps(t)}
	p := searchPageCtx(t, map[string]string{"max": "500000", "area": "a1"}, s1, mapBlock("results"))
	out, _ := searchPage(p)
	var mapCall *call
	for i, c := range h.calls {
		if strings.Contains(c.sql, "'currency', x.currency, 'precision'") {
			mapCall = &h.calls[i]
		}
	}
	if mapCall == nil {
		t.Fatalf("no map statement: %+v", h.calls)
	}
	got := strings.Join(strings.Fields(strings.ReplaceAll(strings.Trim(jsonOf(mapCall.args), "[]"), `"`, "")), " ")
	for _, want := range []string{"50000000", "a1", "sale", "withdrawn", "sold"} {
		if !strings.Contains(got, want) {
			t.Errorf("map args lack %q: %s", want, got)
		}
	}
	if !strings.Contains(mapCall.sql, "published") || !strings.Contains(mapCall.sql, "LIMIT $") {
		t.Error("the shared where or the limit is missing")
	}
	// the search block offers the Map toggle because the page has a results map
	l := lstOf(t, out.Blocks[0])
	views := l["views"].([]map[string]any)
	if len(views) != 3 || views[2]["v"] != "map" || l["map_slot"] != true {
		t.Errorf("views = %v slot %v", views, l["map_slot"])
	}
}

func TestMapPointMode(t *testing.T) {
	h := mapHost(t)
	h.kv[keyOfficePoint] = json.RawMessage(`{"lat":51.4,"lng":-2.6}`)
	out, _ := searchPage(searchPageCtx(t, nil, mapBlock("point")))
	l := lstOf(t, out.Blocks[0])
	if l["points"] != `[[51.4,-2.6,0,"",""]]` || l["mode"] != "point" {
		t.Errorf("lst = %v", l)
	}
	if len(h.calls) != 0 {
		t.Errorf("point mode made db calls: %+v", h.calls)
	}
	// no office point: the block renders nothing
	delete(h.kv, keyOfficePoint)
	out, _ = searchPage(searchPageCtx(t, nil, mapBlock("point")))
	if out.Blocks[0].Content["lst"] != nil {
		t.Error("point mode without a point filled the block")
	}
}

func TestMapOffLeavesBlocks(t *testing.T) {
	h := mapHost(t)
	h.settings = `{"tile_url":""}`
	s1 := sdk.Block{ID: "s1", Type: sectionType, Content: searchFixtureProps(t)}
	out, _ := searchPage(searchPageCtx(t, nil, s1, mapBlock("results")))
	if out.Blocks[1].Content["lst"] != nil {
		t.Error("a map was filled while maps are off")
	}
	if l := lstOf(t, out.Blocks[0]); l["map_slot"] != false || len(l["views"].([]map[string]any)) != 2 {
		t.Errorf("search offers a Map toggle while maps are off: %v", l["views"])
	}
}

func TestMapHostErrorLeavesBlock(t *testing.T) {
	h := mapHost(t)
	h.answer = func(call) (string, error) { return "", errTest }
	out, err := searchPage(searchPageCtx(t, nil, mapBlock("results")))
	if err != nil || out.Blocks[0].Content["lst"] != nil {
		t.Errorf("out %+v err %v", out, err)
	}
}

func TestMapEntryModeAndHiddenAndCap(t *testing.T) {
	h := mapHost(t)
	hidden := mapBlock("results")
	hidden.Hidden = true
	blocks := []sdk.Block{mapBlock("entry"), hidden, mapBlock("results"), mapBlock("results"), mapBlock("results")}
	out, _ := searchPage(searchPageCtx(t, nil, blocks...))
	filled := 0
	for i, b := range out.Blocks {
		if b.Content["lst"] != nil {
			filled++
			if i < 2 {
				t.Errorf("block %d (entry or hidden) was filled", i)
			}
		}
	}
	if filled != maxMapBlocks || len(h.calls) != maxMapBlocks {
		t.Errorf("filled %d, db calls %d", filled, len(h.calls))
	}
}

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestCompactPrice(t *testing.T) {
	for _, c := range []struct {
		minor int64
		cur   string
		want  string
	}{
		{42500000, "GBP", "£425k"}, {120000000, "GBP", "£1.2m"}, {100000000, "GBP", "£1m"}, {115000, "GBP", "£1,150"},
		{99999999, "GBP", "£1m"}, {950000, "EUR", "€9,500"}, {1050000, "USD", "$10.5k"}, {50000, "CHF", "CHF 500"}, {0, "GBP", "£0"},
	} {
		if got := compactPrice(c.minor, c.cur); got != c.want {
			t.Errorf("compactPrice(%d, %s) = %q, want %q", c.minor, c.cur, got, c.want)
		}
	}
}

func TestMapSQLShape(t *testing.T) {
	spec := parseSpec(nil, defaultSettings())
	stmt := buildSearch(spec, readQuery(nil, spec, nil), defaultSettings(), false)
	sql, args := stmt.mapSQL(300)
	assertGuardWords(t, sql)
	for _, want := range []string{"LEFT JOIN lst_geocode g ON e.address_hash <> ''", "j.lat IS NOT NULL", "ORDER BY x.listed_at DESC"} {
		if !strings.Contains(sql, want) {
			t.Errorf("sql lacks %q", want)
		}
	}
	if args[len(args)-1] != 300 {
		t.Errorf("args = %v", args)
	}
}
