package main

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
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

const orgID = "https://salon.example#organization"

func graphOf(path string, extra map[string]any) sdk.SiteGraph {
	org := map[string]any{"@type": "Organization", "@id": orgID, "name": "Linden Row"}
	for k, v := range extra {
		org[k] = v
	}
	return sdk.SiteGraph{Path: path, Nodes: []map[string]any{
		org, {"@type": "WebSite", "@id": "https://salon.example#website", "url": "https://salon.example/"},
	}}
}

// copyGraph is a deep copy, to prove the input is never changed.
func copyGraph(t *testing.T, g sdk.SiteGraph) sdk.SiteGraph {
	t.Helper()
	b, _ := json.Marshal(g)
	var c sdk.SiteGraph
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

const twoServices = `[{"id":"svc-gloss","name":"Gloss","from":3800,"bookable":true},{"id":"svc-consult","name":"Consultation","from":null,"bookable":false}]`

func TestSiteGraphAddsCatalogue(t *testing.T) {
	h := newFakeHost(t)
	h.answer = answerWith(twoServices)
	in := graphOf("/", nil)
	before := copyGraph(t, in)
	got := extend(t, in)
	if len(got.Nodes) != 2 || got.Nodes[1]["@type"] != "WebSite" || got.Nodes[0]["@type"] != "Organization" || got.Nodes[0]["name"] != "Linden Row" {
		t.Fatalf("nodes = %v", got.Nodes)
	}
	wantCatalogue := map[string]any{"@type": "OfferCatalog", "name": "Services", "itemListElement": []any{
		map[string]any{"@type": "Offer",
			"itemOffered":        map[string]any{"@type": "Service", "name": "Gloss", "provider": map[string]any{"@id": orgID}},
			"priceSpecification": map[string]any{"@type": "PriceSpecification", "minPrice": "38.00", "priceCurrency": "EUR"},
			"url":                "https://salon.example/appointments?service=svc-gloss"},
		map[string]any{"@type": "Offer",
			"itemOffered": map[string]any{"@type": "Service", "name": "Consultation", "provider": map[string]any{"@id": orgID}}},
	}}
	if !reflect.DeepEqual(got.Nodes[0]["hasOfferCatalog"], wantCatalogue) {
		t.Errorf("catalogue = %v", got.Nodes[0]["hasOfferCatalog"])
	}
	wantAction := map[string]any{"@type": "ReserveAction", "target": map[string]any{"@type": "EntryPoint", "urlTemplate": "https://salon.example/appointments"}}
	if !reflect.DeepEqual(got.Nodes[0]["potentialAction"], wantAction) {
		t.Errorf("action = %v", got.Nodes[0]["potentialAction"])
	}
	if !reflect.DeepEqual(got.Nodes[1], before.Nodes[1]) {
		t.Errorf("the WebSite node changed: %v", got.Nodes[1])
	}
	if !reflect.DeepEqual(in, before) {
		t.Errorf("input changed: %v", in)
	}
}

func TestSiteGraphRespectsCoreCatalogue(t *testing.T) {
	h := newFakeHost(t)
	h.answer = answerWith(twoServices)
	in := graphOf("/", map[string]any{"hasOfferCatalog": map[string]any{"@type": "OfferCatalog"}, "potentialAction": []any{}})
	if got := extend(t, in); !reflect.DeepEqual(got.Nodes, copyGraph(t, in).Nodes) {
		t.Errorf("core's nodes changed: %v", got.Nodes)
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("%d db calls", len(h.dbCalls()))
	}
}

func TestSiteGraphPartialCore(t *testing.T) {
	h := newFakeHost(t)
	h.answer = answerWith(twoServices)
	action := []any{map[string]any{"@type": "SearchAction"}}
	got := extend(t, graphOf("/", map[string]any{"potentialAction": action}))
	if got.Nodes[0]["hasOfferCatalog"] == nil || !reflect.DeepEqual(got.Nodes[0]["potentialAction"], action) {
		t.Errorf("only the catalogue should be added: %v", got.Nodes[0])
	}
	// A catalogue on a LocalBusiness node counts: nothing is added to the Organization.
	lb := graphOf("/", nil)
	lb.Nodes = append(lb.Nodes, map[string]any{"@type": "HairSalon", "@id": "https://salon.example#localbusiness-1", "hasOfferCatalog": map[string]any{}})
	got = extend(t, lb)
	if got.Nodes[0]["hasOfferCatalog"] != nil || got.Nodes[0]["potentialAction"] == nil {
		t.Errorf("org = %v", got.Nodes[0])
	}
}

func TestSiteGraphNotHome(t *testing.T) {
	h := newFakeHost(t)
	h.answer = answerWith(twoServices)
	for _, path := range []string{"/services", "/team/priya", "/fr/services"} {
		in := graphOf(path, nil)
		if got := extend(t, in); !reflect.DeepEqual(got.Nodes, copyGraph(t, in).Nodes) {
			t.Errorf("%s changed", path)
		}
	}
	// A locale home on a multi-locale site is a home.
	fr := graphOf("/fr", nil)
	fr.Segment = "fr"
	if got := extend(t, fr); got.Nodes[0]["hasOfferCatalog"] == nil {
		t.Error("/fr with segment fr was not extended")
	}
	if len(h.dbCalls()) != 1 {
		t.Errorf("%d db calls, want 1 (the locale home only)", len(h.dbCalls()))
	}
	noSegment := graphOf("/fr", nil)
	if got := extend(t, noSegment); got.Nodes[0]["hasOfferCatalog"] != nil {
		t.Error("/fr without a segment is not the home")
	}
}

func TestSiteGraphNoServices(t *testing.T) {
	h := newFakeHost(t)
	h.answer = answerWith(`[]`)
	in := graphOf("/", nil)
	if got := extend(t, in); !reflect.DeepEqual(got.Nodes, copyGraph(t, in).Nodes) {
		t.Errorf("no services changed the graph: %v", got.Nodes)
	}
	h.answer = answerWith(`[{"id":"svc-consult","name":"Consultation","from":2000,"bookable":false}]`)
	got := extend(t, graphOf("/", nil))
	cat, _ := json.Marshal(got.Nodes[0]["hasOfferCatalog"])
	if got.Nodes[0]["potentialAction"] != nil || strings.Contains(string(cat), `"url"`) {
		t.Errorf("not bookable: %v", got.Nodes[0])
	}
}

func TestSiteGraphFailsOpen(t *testing.T) {
	h := newFakeHost(t)
	in := graphOf("/", nil)
	want := copyGraph(t, in).Nodes
	h.answer = func(call) (string, error) { return "", errors.New("db down") }
	if got := extend(t, in); !reflect.DeepEqual(got.Nodes, want) {
		t.Errorf("db error: %v", got.Nodes)
	}
	h.answer = func(call) (string, error) { panic("boom") }
	if got := extend(t, in); !reflect.DeepEqual(got.Nodes, want) {
		t.Errorf("panic: %v", got.Nodes)
	}
	h.answer = answerWith(twoServices)
	rel := graphOf("/", nil)
	rel.Nodes[0]["@id"] = "/#organization"
	if got := extend(t, rel); got.Nodes[0]["hasOfferCatalog"] != nil {
		t.Error("a relative organization id was extended")
	}
	noOrg := sdk.SiteGraph{Path: "/", Nodes: []map[string]any{{"@type": "WebSite", "@id": "https://salon.example#website"}}}
	if got := extend(t, noOrg); !reflect.DeepEqual(got.Nodes, copyGraph(t, noOrg).Nodes) {
		t.Errorf("no organization: %v", got.Nodes)
	}
}

func TestSiteGraphCap(t *testing.T) {
	h := newFakeHost(t)
	var rows []map[string]any
	for i := range 60 {
		rows = append(rows, map[string]any{"id": "s" + string(rune('a'+i%26)), "name": "S", "from": nil, "bookable": false})
	}
	b, _ := json.Marshal(rows)
	h.answer = answerWith(string(b))
	got := extend(t, graphOf("/", nil))
	cat, _ := got.Nodes[0]["hasOfferCatalog"].(map[string]any)
	if items, _ := cat["itemListElement"].([]any); len(items) != maxCatalogue {
		t.Errorf("%d offers, want %d", len(items), maxCatalogue)
	}
	assertGuardWords(t, catalogueSQL)
}

func TestSiteGraphAcceptingNew(t *testing.T) {
	h := newFakeHost(t)
	h.answer = answerWith(twoServices)
	node := func(typ any) map[string]any {
		return extend(t, graphOf("/", map[string]any{"@type": typ})).Nodes[0]
	}
	for _, typ := range []any{"MedicalClinic", []any{"Dentist", "LocalBusiness"}, "Physiotherapy"} {
		n := node(typ)
		if n["isAcceptingNewPatients"] != true || !reflect.DeepEqual(n["@type"], typ) {
			t.Errorf("%v: %v", typ, n)
		}
	}
	if n := node("HairSalon"); n["isAcceptingNewPatients"] != nil {
		t.Errorf("a salon gained the key: %v", n)
	}
	h.settings = `{"accepting_new":false}`
	if n := node("Physician"); n["isAcceptingNewPatients"] != false {
		t.Errorf("accepting_new off: %v", n)
	}
	h.settings = `{}`
	kept := extend(t, graphOf("/", map[string]any{"@type": "Physician", "isAcceptingNewPatients": false})).Nodes[0]
	if kept["isAcceptingNewPatients"] != false {
		t.Errorf("an existing key was changed: %v", kept)
	}
	if got := extend(t, graphOf("/about", map[string]any{"@type": "Physician"})); got.Nodes[0]["isAcceptingNewPatients"] != nil {
		t.Errorf("a page that is not the home page changed: %v", got.Nodes[0])
	}
}

func TestSiteGraphAcceptingNewWithCatalogue(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		t.Error("the catalogue was read although core printed it")
		return "[]", nil
	}
	n := extend(t, graphOf("/", map[string]any{"@type": "MedicalClinic", "hasOfferCatalog": map[string]any{}, "potentialAction": map[string]any{}})).Nodes[0]
	if n["isAcceptingNewPatients"] != true {
		t.Errorf("catalogue and action present: %v", n)
	}
	h.answer = answerWith(`[]`)
	n = extend(t, graphOf("/", map[string]any{"@type": "MedicalClinic"})).Nodes[0]
	if n["isAcceptingNewPatients"] != true || n["hasOfferCatalog"] != nil {
		t.Errorf("no services: %v", n)
	}
}
