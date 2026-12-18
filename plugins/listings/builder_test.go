package main

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func askBuilder(t *testing.T, req sdk.BuilderDataRequest) sdk.BuilderDataRequest {
	t.Helper()
	in, _ := json.Marshal(req)
	out, err := guest.Handle(sdk.BuilderData.Export(), in)
	if err != nil {
		t.Fatalf("filter returned an error: %v", err)
	}
	var got sdk.BuilderDataRequest
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

const builderRowsJSON = `[{"id":"e1","name":"Seaview House","status":"under_offer","price_minor":42500000,"previous_price_minor":45000000,
"currency":"GBP","path":"/for-sale/seaview","photo":"https://img.test/a.jpg","area_id":"a1","market":"sale",
"listed_at":"2026-12-01T10:00:00+00:00","address":"1 High St","town":"Brighton","precision":"exact","qualifier":"","period":""},
{"id":"e2","name":"Flat 2","status":"available","price_minor":10000,"currency":"GBP","path":"/p2","photo":"","area_id":"","market":"rent",
"listed_at":"2026-11-01T10:00:00+00:00","address":null,"town":null,"qualifier":"","period":"month"}]`

func TestBuilderMapsItems(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return builderRowsJSON, nil }
	got := askBuilder(t, sdk.BuilderDataRequest{Requests: []sdk.BuilderDataQuery{{ID: "q1", Source: "ext.listings.latest"}}})
	if len(got.Results) != 1 || got.Results[0].ID != "q1" || got.Results[0].Error != "" || len(got.Results[0].Items) != 2 {
		t.Fatalf("results = %+v", got.Results)
	}
	it := got.Results[0].Items[0]
	if it.Title != "Seaview House" || it.URL != "/for-sale/seaview" || it.Image != "https://img.test/a.jpg" ||
		it.Excerpt != "1 High St, Brighton" || it.Category != "Under offer" || it.PublishedAt != "2026-12-01T10:00:00+00:00" {
		t.Errorf("item = %+v", it)
	}
	want := map[string]string{"price": "£425,000", "status": "under_offer", "badge": "Under offer", "tone": "neutral",
		"reduced": "1", "market": "sale", "area": "a1", "town": "Brighton"}
	if len(it.Attrs) != len(want) {
		t.Errorf("attrs = %v", it.Attrs)
	}
	for k, v := range want {
		if it.Attrs[k] != v {
			t.Errorf("attr %s = %q, want %q", k, it.Attrs[k], v)
		}
	}
	second := got.Results[0].Items[1]
	if _, ok := second.Attrs["reduced"]; ok || second.Attrs["price"] != "£100 month" {
		t.Errorf("second attrs = %v", second.Attrs)
	}
	if len(h.dbCalls()) != 1 {
		t.Errorf("%d db calls, want 1", len(h.dbCalls()))
	}
	assertGuardWords(t, h.dbCalls()[0].sql)
}

func TestBuilderEchoesIDsAndSkipsUnknown(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return builderRowsJSON, nil }
	got := askBuilder(t, sdk.BuilderDataRequest{Requests: []sdk.BuilderDataQuery{
		{ID: "a", Source: "ext.listings.latest"},
		{ID: "b", Source: "ext.listings.nope"},
		{ID: "c", Source: "ext.other.latest"},
		{ID: "d", Source: "latest"},
		{ID: "e", Source: "ext.listings.featured"},
	}})
	var ids []string
	for _, r := range got.Results {
		ids = append(ids, r.ID)
	}
	if strings.Join(ids, "") != "abcde" {
		t.Fatalf("ids = %v", ids)
	}
	for i, wantItems := range []int{2, 0, 0, 0, 2} {
		if n := len(got.Results[i].Items); n != wantItems {
			t.Errorf("result %d has %d items, want %d", i, n, wantItems)
		}
	}
	if len(h.dbCalls()) != 2 {
		t.Errorf("%d db calls, want 2 (unknown and foreign sources make none)", len(h.dbCalls()))
	}
}

func TestBuilderDBErrorIsEmpty(t *testing.T) {
	h := newFakeHost(t)
	n := 0
	h.answer = func(call) (string, error) {
		n++
		if n == 1 {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return builderRowsJSON, nil
	}
	got := askBuilder(t, sdk.BuilderDataRequest{Requests: []sdk.BuilderDataQuery{
		{ID: "a", Source: "ext.listings.latest"}, {ID: "b", Source: "ext.listings.latest"},
	}})
	if len(got.Results) != 2 || len(got.Results[0].Items) != 0 || got.Results[0].Error != "" || len(got.Results[1].Items) != 2 {
		t.Fatalf("results = %+v", got.Results)
	}
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], "a") || strings.Contains(h.logs[0], "Seaview") {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestBuilderJunkAnswer(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `"not rows"`, nil }
	got := askBuilder(t, sdk.BuilderDataRequest{Requests: []sdk.BuilderDataQuery{{ID: "a", Source: "ext.listings.latest"}}})
	if len(got.Results) != 1 || got.Results[0].ID != "a" || len(got.Results[0].Items) != 0 {
		t.Fatalf("results = %+v", got.Results)
	}
}

func TestBuilderClipsStrings(t *testing.T) {
	h := newFakeHost(t)
	long := strings.Repeat("\u00e9", 2500)
	rows, _ := json.Marshal([]map[string]any{{"id": "e1", "name": long, "status": "available", "path": "/" + strings.Repeat("a", 2100),
		"photo": "https://img.test/" + strings.Repeat("a", 2100), "market": long, "listed_at": "2026-12-01T10:00:00+00:00"}})
	h.answer = func(call) (string, error) { return string(rows), nil }
	got := askBuilder(t, sdk.BuilderDataRequest{Requests: []sdk.BuilderDataQuery{{ID: "a", Source: "ext.listings.latest"}}})
	it := got.Results[0].Items[0]
	if len(it.Title) >= 2048 || !utf8.ValidString(it.Title) || it.Title == "" {
		t.Errorf("title is %d bytes, valid %v", len(it.Title), utf8.ValidString(it.Title))
	}
	if it.URL != "" || it.Image != "" {
		t.Errorf("over-long URLs kept: %d %d", len(it.URL), len(it.Image))
	}
	for k, v := range it.Attrs {
		if len(v) >= 2048 || !utf8.ValidString(v) {
			t.Errorf("attr %s is %d bytes", k, len(v))
		}
	}
	if len(it.Attrs) > sdk.MaxBuilderDataAttrs {
		t.Errorf("%d attrs", len(it.Attrs))
	}
}

func TestBuilderByAreaUsesEntityID(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `[]`, nil }
	askBuilder(t, sdk.BuilderDataRequest{EntityID: "area7", Requests: []sdk.BuilderDataQuery{
		{ID: "a", Source: "ext.listings.by_area"},
		{ID: "b", Source: "ext.listings.by_area", Params: map[string]any{"entry": "area9", "limit": "3"}},
	}})
	calls := h.dbCalls()
	if len(calls) != 2 || !hasArg(calls[0].args, "area7") || !hasArg(calls[1].args, "area9") || hasArg(calls[1].args, "area7") {
		t.Fatalf("calls = %+v", calls)
	}
	if !hasArg(calls[1].args, 3) {
		t.Errorf("limit arg missing: %v", calls[1].args)
	}
}

func TestBuilderNeedsEntry(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return builderRowsJSON, nil }
	got := askBuilder(t, sdk.BuilderDataRequest{Requests: []sdk.BuilderDataQuery{{ID: "a", Source: "ext.listings.by_contact"}}})
	if len(got.Results) != 1 || len(got.Results[0].Items) != 0 || len(h.dbCalls()) != 0 {
		t.Fatalf("results = %+v, db calls %d", got.Results, len(h.dbCalls()))
	}
}

func TestBuilderCapsRequests(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `[]`, nil }
	var qs []sdk.BuilderDataQuery
	for i := 0; i < 20; i++ {
		qs = append(qs, sdk.BuilderDataQuery{ID: string(rune('a' + i)), Source: "ext.listings.latest"})
	}
	got := askBuilder(t, sdk.BuilderDataRequest{Requests: qs})
	if len(got.Results) != sdk.MaxBuilderDataRequests {
		t.Errorf("%d results", len(got.Results))
	}
}

// A settings read that fails must not fall back to the default hidden
// statuses: the sources answer empty and run no statement.
func TestBuilderSettingsFailureIsEmpty(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return builderRowsJSON, nil }
	h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	got := askBuilder(t, sdk.BuilderDataRequest{Requests: []sdk.BuilderDataQuery{{ID: "a", Source: "ext.listings.latest"}}})
	if len(got.Results) != 1 || got.Results[0].ID != "a" || len(got.Results[0].Items) != 0 || got.Results[0].Error != "" {
		t.Errorf("results = %+v", got.Results)
	}
	if n := len(h.dbCalls()); n != 0 {
		t.Errorf("%d db calls without settings", n)
	}
}
