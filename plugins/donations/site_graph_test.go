package main

import (
	"encoding/json"
	"reflect"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func extend(t *testing.T, g sdk.SiteGraph) sdk.SiteGraph {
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

const graphOrgID = "https://charity.example#organization"

func graphOf(orgID string, extra map[string]any) sdk.SiteGraph {
	org := map[string]any{"@type": "Organization", "@id": orgID, "name": "Linden Row"}
	for k, v := range extra {
		org[k] = v
	}
	return sdk.SiteGraph{Path: "/about", Nodes: []map[string]any{
		org, {"@type": "WebSite", "@id": "https://charity.example#website"},
	}}
}

func copyGraph(t *testing.T, g sdk.SiteGraph) sdk.SiteGraph {
	t.Helper()
	b, _ := json.Marshal(g)
	var c sdk.SiteGraph
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSiteGraphAddsStatusAndDonateAction(t *testing.T) {
	checkoutEnv(t, `,"nonprofit_status":"UKTrust"`)
	in := graphOf(graphOrgID, nil)
	before := copyGraph(t, in)
	got := extend(t, in)
	org := got.Nodes[0]
	if len(got.Nodes) != 2 || got.Nodes[1]["@type"] != "WebSite" || org["@type"] != "Organization" || org["@id"] != graphOrgID || org["name"] != "Linden Row" {
		t.Fatalf("nodes = %v", got.Nodes)
	}
	if org["nonprofitStatus"] != "UKTrust" {
		t.Errorf("nonprofitStatus = %v", org["nonprofitStatus"])
	}
	want := map[string]any{"@type": "DonateAction", "name": "Donate",
		"target": map[string]any{"@type": "EntryPoint", "urlTemplate": "https://charity.example/donate"}}
	if !reflect.DeepEqual(org["potentialAction"], want) {
		t.Errorf("potentialAction = %v", org["potentialAction"])
	}
	if !reflect.DeepEqual(in, before) {
		t.Error("the input graph was changed")
	}
}

func TestSiteGraphKeepsExistingKeys(t *testing.T) {
	checkoutEnv(t, `,"nonprofit_status":"UKTrust"`)
	got := extend(t, graphOf(graphOrgID, map[string]any{"potentialAction": map[string]any{"@type": "ReserveAction"}, "nonprofitStatus": "Other"}))
	org := got.Nodes[0]
	if org["potentialAction"].(map[string]any)["@type"] != "ReserveAction" || org["nonprofitStatus"] != "Other" {
		t.Errorf("existing keys overwritten: %v", org)
	}
}

func TestSiteGraphWithoutStatus(t *testing.T) {
	checkoutEnv(t, "")
	org := extend(t, graphOf(graphOrgID, nil)).Nodes[0]
	if _, ok := org["nonprofitStatus"]; ok || org["potentialAction"] == nil {
		t.Errorf("org = %v", org)
	}
}

func TestSiteGraphStripeNotReady(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"nonprofit_status":"UKTrust"}`
	org := extend(t, graphOf(graphOrgID, nil)).Nodes[0]
	if _, ok := org["potentialAction"]; ok || org["nonprofitStatus"] != "UKTrust" {
		t.Errorf("org = %v", org)
	}
}

func TestSiteGraphUnchanged(t *testing.T) {
	checkoutEnv(t, `,"nonprofit_status":"UKTrust"`)
	for name, in := range map[string]sdk.SiteGraph{
		"relative id": graphOf("/#organization", nil),
		"no org":      {Path: "/", Nodes: []map[string]any{{"@type": "WebSite", "@id": "https://charity.example#website"}}},
		"no nodes":    {Path: "/"},
	} {
		if got := extend(t, in); !reflect.DeepEqual(got.Nodes, copyGraph(t, in).Nodes) {
			t.Errorf("%s: graph changed: %v", name, got.Nodes)
		}
	}
}

func TestSiteGraphSettingsErrorUnchanged(t *testing.T) {
	newFakeHost(t)
	orig := callHost
	callHost = func(string, any, any) error { return &sdk.HostError{Code: sdk.ErrUnavailable} }
	t.Cleanup(func() { callHost = orig })
	in := graphOf(graphOrgID, nil)
	if got := extend(t, in); !reflect.DeepEqual(got.Nodes, copyGraph(t, in).Nodes) {
		t.Errorf("graph changed: %v", got.Nodes)
	}
}

func TestSiteGraphPanicSafe(t *testing.T) {
	checkoutEnv(t, "")
	in := sdk.SiteGraph{Nodes: []map[string]any{nil, {"@id": 5}}}
	if got, err := extendGraph(in); err != nil || len(got.Nodes) != 2 {
		t.Errorf("got %v, %v", got, err)
	}
}
