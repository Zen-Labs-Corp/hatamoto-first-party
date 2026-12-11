package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func askBuilder(t *testing.T, source string, limit int, params map[string]any) sdk.BuilderDataResult {
	t.Helper()
	in, _ := json.Marshal(sdk.BuilderDataRequest{Requests: []sdk.BuilderDataQuery{{ID: "q1", Source: source, Limit: limit, Params: params}}})
	out, err := guest.Handle(sdk.BuilderData.Export(), in)
	if err != nil {
		t.Fatalf("filter returned an error: %v", err)
	}
	var req sdk.BuilderDataRequest
	if err := json.Unmarshal(out, &req); err != nil {
		t.Fatal(err)
	}
	if len(req.Results) != 1 || req.Results[0].ID != "q1" {
		t.Fatalf("results %+v", req.Results)
	}
	return req.Results[0]
}

func builderHost(t *testing.T, entries string, pageURL string) *fakeHost {
	h := newFakeHost(t)
	h.entities = func(fn string, args map[string]any) (string, error) {
		if fn == sdk.FnEntitiesGet {
			return `{"path":"/menu","url":"` + pageURL + `"}`, nil
		}
		return `{"items":` + entries + `,"next_cursor":null}`, nil
	}
	return h
}

func TestBuilderMapsItems(t *testing.T) {
	builderHost(t, ldMenus, "https://example.com/menu")
	res := askBuilder(t, "ext.table-booking.menu_items", 0, nil)
	if res.Error != "" || len(res.Items) != 4 {
		t.Fatalf("%+v", res)
	}
	it := res.Items[0]
	if it.Title != "Leek soup" || it.Excerpt != "With chives" || it.URL != "https://example.com/menu#lunch" ||
		it.Image != "https://example.com/a.jpg" || it.Category != "Starters" {
		t.Errorf("item %+v", it)
	}
	if it.Attrs["price"] != "€5.50" || it.Attrs["menu"] != "Lunch" || it.Attrs["diets"] != "Vegan · Gluten-free · Dairy-free" || it.Attrs["allergens"] != "" {
		t.Errorf("attrs %+v", it.Attrs)
	}
	if _, ok := it.Attrs["sold_out"]; ok {
		t.Error("sold_out must be omitted when false")
	}
	if res.Items[1].Attrs["sold_out"] != "yes" {
		t.Errorf("stew attrs %+v", res.Items[1].Attrs)
	}
}

func TestBuilderUrlFallsBackToEntryPage(t *testing.T) {
	builderHost(t, ldMenus, "")
	res := askBuilder(t, "ext.table-booking.menu_items", 1, nil)
	if len(res.Items) != 1 || res.Items[0].URL != "https://example.com/menu/lunch" {
		t.Errorf("items %+v", res.Items)
	}
}

func TestBuilderLimitAndMenuParam(t *testing.T) {
	var items []string
	for i := range 60 {
		items = append(items, fmt.Sprintf(`{"name":"i%d"}`, i))
	}
	builderHost(t, `[{"slug":"a","name":"A","status":"published","attributes":{"items":[`+strings.Join(items, ",")+`]}},
	{"slug":"b","name":"B","status":"published","attributes":{"items":[{"name":"only b"}]}}]`, "")
	if n := len(askBuilder(t, "ext.table-booking.menu_items", 0, nil).Items); n != 48 {
		t.Errorf("no limit gave %d items, want 48", n)
	}
	if n := len(askBuilder(t, "ext.table-booking.menu_items", 500, nil).Items); n != 48 {
		t.Errorf("limit 500 gave %d items, want 48", n)
	}
	if n := len(askBuilder(t, "ext.table-booking.menu_items", 5, nil).Items); n != 5 {
		t.Errorf("limit 5 gave %d items", n)
	}
	got := askBuilder(t, "ext.table-booking.menu_items", 0, map[string]any{"menu": "b"})
	if len(got.Items) != 1 || got.Items[0].Title != "only b" {
		t.Errorf("menu filter gave %+v", got.Items)
	}
	if n := len(askBuilder(t, "ext.table-booking.menu_items", 0, map[string]any{"menu": "nope"}).Items); n != 0 {
		t.Errorf("unknown menu gave %d items", n)
	}
}

func TestBuilderClipsLongStrings(t *testing.T) {
	long := strings.Repeat("é", 1500) // 3000 bytes
	builderHost(t, `[{"slug":"a","name":"A","status":"published","attributes":{"items":[{"name":"x","description":"`+long+`"}]}}]`, "")
	res := askBuilder(t, "ext.table-booking.menu_items", 0, nil)
	d := res.Items[0].Excerpt
	if len(d) >= 2048 || !utf8.ValidString(d) || len(d) < 2000 {
		t.Errorf("excerpt is %d bytes, valid=%v", len(d), utf8.ValidString(d))
	}
}

func TestBuilderUnknownSourceAndHostError(t *testing.T) {
	builderHost(t, ldMenus, "")
	res := askBuilder(t, "ext.table-booking.other", 0, nil)
	if len(res.Items) != 0 || res.Error != "" || res.ID != "q1" {
		t.Errorf("unknown source gave %+v", res)
	}
	newFakeHost(t)
	res = askBuilder(t, "ext.table-booking.menu_items", 0, nil)
	if len(res.Items) != 0 || res.Error != "" {
		t.Errorf("host error gave %+v", res)
	}
}
