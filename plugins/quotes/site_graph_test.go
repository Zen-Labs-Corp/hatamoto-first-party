package main

import (
	"encoding/json"
	"reflect"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const graphOrg = "https://example.com#organization"

func runGraph(t *testing.T, g sdk.SiteGraph) sdk.SiteGraph {
	t.Helper()
	in, _ := json.Marshal(g)
	out, err := guest.Handle(sdk.RenderSiteGraph.Export(), in)
	if err != nil {
		t.Fatalf("filter returned an error: %v", err)
	}
	var got sdk.SiteGraph
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return got
}

func graphWith(id string, extra map[string]any) sdk.SiteGraph {
	n := map[string]any{"@type": "Organization", "@id": id, "name": "Linden Row"}
	for k, v := range extra {
		n[k] = v
	}
	return sdk.SiteGraph{Path: "/", Nodes: []map[string]any{{"@type": "WebSite", "@id": "https://example.com#website"}, n}}
}

const graphResources = `[{"slug":"hall","entry_id":"e1","name":"Hall","url":"/rooms/hall","capacity":120,"exclusive":true,"covers":[]},
 {"slug":"lawn","entry_id":"e2","name":"Lawn","url":"","capacity":0,"exclusive":false,"covers":[]}]`

func graphHost(t *testing.T, settingsJSON string) *fakeHost {
	h := newFakeHost(t)
	h.settings = settingsJSON
	h.answer = func(c call) (string, error) { return graphResources, nil }
	return h
}

func TestSiteGraphAddsPlacesAndTourPage(t *testing.T) {
	h := graphHost(t, `{"resource_type":"room","tour_page":"/tours"}`)
	in := graphWith(graphOrg, nil)
	got := runGraph(t, in)
	org := got.Nodes[1]
	want := []any{
		map[string]any{"@type": "EventVenue", "name": "Hall", "url": "https://example.com/rooms/hall", "maximumAttendeeCapacity": float64(120)},
		map[string]any{"@type": "EventVenue", "name": "Lawn"},
	}
	if !reflect.DeepEqual(org["containsPlace"], want) || org["tourBookingPage"] != "https://example.com/tours" {
		t.Errorf("business node = %v", org)
	}
	if org["@id"] != graphOrg || org["@type"] != "Organization" || len(got.Nodes) != 2 || got.Nodes[0]["@id"] != "https://example.com#website" {
		t.Errorf("core keys or nodes changed: %v", got.Nodes)
	}
	if len(h.dbCalls()) != 1 {
		t.Errorf("db calls = %d", len(h.dbCalls()))
	}
}

func TestSiteGraphKeepsExistingKeys(t *testing.T) {
	graphHost(t, `{"resource_type":"room","tour_page":"/tours"}`)
	got := runGraph(t, graphWith(graphOrg, map[string]any{"containsPlace": "mine", "tourBookingPage": "https://x.example/t"}))
	if got.Nodes[1]["containsPlace"] != "mine" || got.Nodes[1]["tourBookingPage"] != "https://x.example/t" {
		t.Errorf("existing keys overwritten: %v", got.Nodes[1])
	}
}

func TestSiteGraphLocalBusinessFallback(t *testing.T) {
	graphHost(t, `{"resource_type":"room"}`)
	got := runGraph(t, graphWith("https://example.com#localbusiness-1", nil))
	if got.Nodes[1]["containsPlace"] == nil || got.Nodes[1]["tourBookingPage"] != nil {
		t.Errorf("local business node = %v", got.Nodes[1])
	}
}

func TestSiteGraphUnchanged(t *testing.T) {
	// Dates off: no db call, graph as it came.
	h := graphHost(t, `{}`)
	in := graphWith(graphOrg, nil)
	if got := runGraph(t, in); !reflect.DeepEqual(got.Nodes[1], in.Nodes[1]) || len(h.dbCalls()) != 0 {
		t.Errorf("dates off: %v, %d db calls", got.Nodes[1], len(h.dbCalls()))
	}
	// No business node: no host call at all.
	h = graphHost(t, `{"resource_type":"room"}`)
	if got := runGraph(t, sdk.SiteGraph{Nodes: []map[string]any{{"@id": "https://example.com#website"}}}); len(got.Nodes[0]) != 1 || len(h.other) != 0 || len(h.dbCalls()) != 0 {
		t.Errorf("no business node: %v %v", got.Nodes, h.other)
	}
	// A relative id is not a site.
	if got := runGraph(t, graphWith("/#organization", nil)); got.Nodes[1]["containsPlace"] != nil {
		t.Errorf("relative id: %v", got.Nodes[1])
	}
	// Host failures and panics leave the graph alone.
	h = graphHost(t, `{"resource_type":"room"}`)
	h.settings = ""
	if got := runGraph(t, graphWith(graphOrg, nil)); got.Nodes[1]["containsPlace"] != nil {
		t.Errorf("settings failure: %v", got.Nodes[1])
	}
	resetMemo()
	callHost = func(string, any, any) error { panic("host exploded") }
	if got := runGraph(t, graphWith(graphOrg, nil)); got.Nodes[1]["containsPlace"] != nil {
		t.Errorf("panic: %v", got.Nodes[1])
	}
}

func TestSiteGraphWarmMemoAndStaleOnError(t *testing.T) {
	h := graphHost(t, `{"resource_type":"room"}`)
	if got := runGraph(t, graphWith(graphOrg, nil)); got.Nodes[1]["containsPlace"] == nil {
		t.Fatalf("cold: %v", got.Nodes[1])
	}
	other, db := len(h.other), len(h.dbCalls())
	if got := runGraph(t, graphWith(graphOrg, nil)); got.Nodes[1]["containsPlace"] == nil {
		t.Fatalf("warm: %v", got.Nodes[1])
	}
	if len(h.other) != other || len(h.dbCalls()) != db {
		t.Errorf("warm render made host calls: %v, %d db", h.other[other:], len(h.dbCalls())-db)
	}
	// A failure with a copy in the memo keeps the places (stale on error is intended).
	callHost = func(string, any, any) error { panic("host exploded") }
	if got := runGraph(t, graphWith(graphOrg, nil)); got.Nodes[1]["containsPlace"] == nil {
		t.Errorf("stale copy lost: %v", got.Nodes[1])
	}
}
