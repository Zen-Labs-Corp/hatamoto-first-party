package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var headAllowed = map[string][]string{
	"link":       {"rel", "href"},
	"script-src": {"src"},
	"meta":       {"name", "content"},
}

func tagText(tags []sdk.HeadTag) string {
	var parts []string
	for _, t := range tags {
		parts = append(parts, t.Kind+":"+t.Attrs["rel"]+t.Attrs["href"]+t.Attrs["src"]+t.Attrs["name"]+"="+t.Attrs["content"])
	}
	return strings.Join(parts, "\n")
}

func TestMapHeadEntryPage(t *testing.T) {
	h := newFakeHost(t)
	out, err := mapHead(sdk.HeadContext{Path: "/x", SchemaSlug: "listing", EntityID: "e1"})
	if err != nil {
		t.Fatal(err)
	}
	got := tagText(out.Tags)
	for _, want := range []string{"leaflet/leaflet.css", "leaflet/leaflet.js", "map.css", "map.js", "lst-map-tiles=" + defaultTileURL, "lst-map-credit=" + defaultTileCredit} {
		if !strings.Contains(got, want) {
			t.Errorf("tags lack %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "markercluster") {
		t.Errorf("an entry page loads the cluster plugin:\n%s", got)
	}
	if len(h.calls) != 0 {
		t.Errorf("db calls = %+v", h.calls)
	}
}

func TestMapHeadMapPage(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"tile_url":"https://tiles.example.test/{z}/{x}/{y}.png","tile_attribution":"Tiles by Example"}`
	h.answer = func(call) (string, error) { return "true", nil }
	in := sdk.HeadContext{Path: "/search", SchemaSlug: "page", EntityID: "p1", Tags: []sdk.HeadTag{{Kind: "meta", Attrs: map[string]string{"name": "x", "content": "y"}}}}
	out, _ := mapHead(in)
	got := tagText(out.Tags)
	for _, want := range []string{"meta:x=y", "MarkerCluster.css", "MarkerCluster.Default.css", "leaflet.markercluster.js", "lst-map-tiles=https://tiles.example.test/{z}/{x}/{y}.png", "lst-map-credit=Tiles by Example"} {
		if !strings.Contains(got, want) {
			t.Errorf("tags lack %q:\n%s", want, got)
		}
	}
	if len(h.calls) != 1 || !strings.Contains(h.calls[0].sql, "lst_map_pages") || h.calls[0].args[0] != "p1" {
		t.Errorf("calls = %+v", h.calls)
	}
	if len(in.Tags) != 1 {
		t.Error("the input tags were changed")
	}
	if len(out.Tags) > 12 {
		t.Errorf("%d tags", len(out.Tags))
	}
	for _, tag := range out.Tags[1:] {
		for k := range tag.Attrs {
			ok := false
			for _, a := range headAllowed[tag.Kind] {
				ok = ok || a == k
			}
			if !ok {
				t.Errorf("%s tag has the attribute %q", tag.Kind, k)
			}
		}
		if tag.Kind == "link" || tag.Kind == "script-src" {
			ref := tag.Attrs["href"] + tag.Attrs["src"]
			if !strings.HasPrefix(ref, "/p/listings/assets/") || !strings.HasSuffix(ref, "?v=0.5.0") {
				t.Errorf("asset address %q", ref)
			}
		}
	}
	if len(h.kvSets) != 0 {
		t.Error("the filter wrote kv")
	}
}

func TestMapHeadOtherPageGetsNothing(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "false", nil }
	in := sdk.HeadContext{Path: "/about", SchemaSlug: "page", EntityID: "p2"}
	out, _ := mapHead(in)
	if len(out.Tags) != 0 || len(h.calls) != 1 {
		t.Errorf("tags %v calls %+v", out.Tags, h.calls)
	}
	for _, c := range h.calls {
		if c.fn == sdk.FnDBExec {
			t.Error("the filter wrote to the database")
		}
	}
}

func TestMapHeadNoEntityNoHostCall(t *testing.T) {
	h := newFakeHost(t)
	h.settings = "BROKEN" // would fail the settings read if it happened
	out, _ := mapHead(sdk.HeadContext{Path: "/"})
	if len(out.Tags) != 0 || len(h.calls) != 0 {
		t.Errorf("tags %v calls %+v", out.Tags, h.calls)
	}
	if len(h.logs) != 0 || len(h.kvCalls) != 0 {
		t.Error("host called")
	}
}

func TestMapHeadMapsOff(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"tile_url":""}`
	out, _ := mapHead(sdk.HeadContext{SchemaSlug: "listing", EntityID: "e1"})
	if len(out.Tags) != 0 || len(h.calls) != 0 {
		t.Errorf("tags %v calls %+v", out.Tags, h.calls)
	}
}

func TestMapHeadDBErrorLeavesInput(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", errTest }
	in := sdk.HeadContext{Path: "/s", SchemaSlug: "page", EntityID: "p1"}
	out, err := mapHead(in)
	if err != nil || len(out.Tags) != 0 || out.Path != "/s" {
		t.Errorf("out %+v err %v", out, err)
	}
}
