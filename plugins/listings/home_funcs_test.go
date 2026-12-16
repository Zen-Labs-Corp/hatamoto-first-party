package main

import (
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"strings"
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

func callLatest(t *testing.T, limit any, i int, field string) string {
	t.Helper()
	args := []jsontext.Value{}
	for _, v := range []any{limit, i, field} {
		raw, _ := json.Marshal(v)
		args = append(args, raw)
	}
	out, err := latestFunc(args)
	if err != nil {
		t.Fatalf("latest returned an error: %v", err)
	}
	return out
}

func latestHost(t *testing.T, n int) (*fakeHost, *int) {
	h := newFakeHost(t)
	queries := 0
	h.answer = func(c call) (string, error) {
		queries++
		rows := make([]string, 0, n)
		for k := 0; k < n; k++ {
			rows = append(rows, fmt.Sprintf(`{"stars":5,"stars_text":"5 out of 5","name":"Ann","entry":"Place %d","href":"/entries/p%d","body":"Lovely %d"}`, k, k, k))
		}
		return "[" + strings.Join(rows, ",") + "]", nil
	}
	return h, &queries
}

func TestLatestFuncEmpty(t *testing.T) {
	latestHost(t, 0)
	if got := callLatest(t, 6, 0, "entry"); got != "" {
		t.Errorf("empty = %q", got)
	}
}

func TestLatestFuncLimitAndFields(t *testing.T) {
	latestHost(t, 8)
	for _, lim := range []any{6, 6.0, "6"} {
		if got := callLatest(t, lim, 5, "entry"); got != "Place 5" {
			t.Errorf("limit %v index 5 = %q", lim, got)
		}
		if got := callLatest(t, lim, 6, "entry"); got != "" {
			t.Errorf("limit %v index 6 = %q", lim, got)
		}
	}
	if got := callLatest(t, 50, 11, "entry"); got != "" {
		t.Errorf("only 8 exist, index 11 = %q", got)
	}
	if got := callLatest(t, 50, 7, "href"); got != "/entries/p7" {
		t.Errorf("limit 50 index 7 = %q", got)
	}
	if got := callLatest(t, nil, 6, "entry"); got != "" {
		t.Errorf("default limit index 6 = %q", got)
	}
	for field, want := range map[string]string{"stars_text": "5 out of 5", "body": "Lovely 0", "name": "Ann", "id": ""} {
		if got := callLatest(t, 6, 0, field); got != want {
			t.Errorf("field %s = %q, want %q", field, got, want)
		}
	}
}

func TestLatestFuncCacheAndRefresh(t *testing.T) {
	h, queries := latestHost(t, 3)
	callLatest(t, 6, 0, "entry")
	callLatest(t, 6, 1, "entry")
	if *queries != 1 {
		t.Fatalf("%d queries, want 1", *queries)
	}
	syncRating("e1")
	if _, ok := h.kv[latestKey]; ok {
		t.Error("syncRating left the cache")
	}
	callLatest(t, 6, 0, "entry")
	if *queries != 3 { // sync statement + one refill
		t.Errorf("%d queries after sync, want 3", *queries)
	}
}
