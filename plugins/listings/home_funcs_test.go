package main

import (
	"encoding/json"
	"encoding/json/jsontext"
	"testing"
)

func callPlaced(t *testing.T, scope string, i int, field string) string {
	t.Helper()
	args := []jsontext.Value{}
	for _, v := range []any{scope, i, field} {
		raw, _ := json.Marshal(v)
		args = append(args, raw)
	}
	out, err := placedFunc(args)
	if err != nil {
		t.Fatalf("placed returned an error: %v", err)
	}
	return out
}

const fourPlaced = `[{"id":"p1","name":"One","status":"available","price_minor":1000,"currency":"GBP","path":"/entries/one","photo":"","rating_avg":4.5,"rating_count":2},
{"id":"p2","name":"Two","status":"available","path":"/entries/two"},
{"id":"p3","name":"Three","status":"available","path":"/entries/three"},
{"id":"p4","name":"Four","status":"available","path":"/entries/four"}]`

func TestPlacedFuncEmpty(t *testing.T) {
	featuredHost(t, "[]")
	if got := callPlaced(t, "home", 0, "name"); got != "" {
		t.Errorf("empty = %q", got)
	}
}

func TestPlacedFuncCapLabelAndCache(t *testing.T) {
	h := featuredHost(t, fourPlaced)
	if got := callPlaced(t, "home", 0, "name"); got != "One" {
		t.Fatalf("name = %q", got)
	}
	if got := callPlaced(t, "", 2, "name"); got != "Three" {
		t.Errorf("index 2 = %q", got)
	}
	if got := callPlaced(t, "home", 3, "name"); got != "" {
		t.Errorf("index past cap = %q", got)
	}
	if got := callPlaced(t, "home", 1, "placement"); got != "Featured · paid placement" {
		t.Errorf("placement = %q", got)
	}
	if got := callPlaced(t, "home", 0, "href"); got != "/entries/one" {
		t.Errorf("href = %q", got)
	}
	if got := callPlaced(t, "home", 0, "nope"); got != "" {
		t.Errorf("unknown field = %q", got)
	}
	if n := len(placementCalls(h)); n != 1 {
		t.Errorf("%d placement selects, want 1 (kv serves the rest)", n)
	}
	dropPlacedCache()
	callPlaced(t, "home", 0, "name")
	if n := len(placementCalls(h)); n != 2 {
		t.Errorf("%d placement selects after drop, want 2", n)
	}
}

func TestPlacedFuncOtherScopeAndDBError(t *testing.T) {
	h := featuredHost(t, fourPlaced)
	if got := callPlaced(t, "category", 0, "name"); got != "" {
		t.Errorf("scope category = %q", got)
	}
	if len(placementCalls(h)) != 0 {
		t.Error("other scope queried the DB")
	}
	featuredHost(t, "")
	if got := callPlaced(t, "home", 0, "name"); got != "" {
		t.Errorf("db error = %q", got)
	}
}
