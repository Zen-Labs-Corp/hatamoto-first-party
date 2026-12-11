package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func enrich(t *testing.T, d sdk.JSONLDDoc) sdk.JSONLDDoc {
	t.Helper()
	in, _ := json.Marshal(d)
	out, err := guest.Handle(sdk.JSONLDEnrich.Export(), in)
	if err != nil {
		t.Fatalf("filter returned an error: %v", err)
	}
	var got sdk.JSONLDDoc
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("invalid JSON %s: %v", out, err)
	}
	return got
}

func ldHost(t *testing.T, entries string) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"currency":"EUR"}`
	h.entities = func(fn string, args map[string]any) (string, error) {
		if fn == sdk.FnEntitiesList {
			return `{"items":` + entries + `,"next_cursor":null}`, nil
		}
		return `{}`, nil
	}
	return h
}

const ldMenus = `[
 {"slug":"lunch","name":"Lunch","status":"published","path":"/menu/lunch","url":"https://example.com/menu/lunch","attributes":{"items":[
  {"section":"Starters","name":"Leek soup","description":"With chives","price":"5.50","diets":["vegan","dairy_free","gluten_free"],"photo":"https://example.com/a.jpg"},
  {"section":"Starters","name":"Stew","price":"14","sold_out":true,"photo":"/rel.jpg"},
  {"section":"Starters","name":"Bread"},
  {"name":"Water","price":"2.00"}]}},
 {"slug":"later","name":"Later","status":"published","path":"/menu/later","attributes":{"valid_on":"2001-01-01","items":[{"name":"Old"}]}}
]`

func menuDoc() sdk.JSONLDDoc {
	return sdk.JSONLDDoc{
		Entity:  sdk.EntityRef{ID: "e1", SchemaSlug: "menu", Slug: "lunch"},
		BaseURL: "https://example.com",
		Doc:     map[string]any{"@context": "https://schema.org", "@type": "Thing", "url": "https://example.com/menu/lunch"},
	}
}

func menuPageDoc() sdk.JSONLDDoc {
	return sdk.JSONLDDoc{
		Entity:  sdk.EntityRef{ID: "p1", SchemaSlug: "page", Slug: "menu"},
		BaseURL: "https://example.com",
		Doc:     map[string]any{"@context": "https://schema.org", "@type": "WebPage", "url": "https://example.com/menu"},
	}
}

func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("%#v is not an object", v)
	}
	return m
}

func asList(t *testing.T, v any) []any {
	t.Helper()
	l, ok := v.([]any)
	if !ok {
		t.Fatalf("%#v is not an array", v)
	}
	return l
}

func TestEnrichMenuEntry(t *testing.T) {
	ldHost(t, ldMenus)
	in := menuDoc()
	got := enrich(t, in)
	if got.Doc["@type"] != "Menu" || got.Doc["name"] != "Lunch" || got.Doc["url"] != "https://example.com/menu/lunch" {
		t.Fatalf("doc = %v", got.Doc)
	}
	if in.Doc["@type"] != "Thing" || len(in.Doc) != 3 {
		t.Errorf("the input was changed: %v", in.Doc)
	}
	sec := asMap(t, asList(t, got.Doc["hasMenuSection"])[0])
	if sec["@type"] != "MenuSection" || sec["name"] != "Starters" {
		t.Errorf("section = %v", sec)
	}
	items := asList(t, sec["hasMenuItem"])
	soup := asMap(t, items[0])
	if soup["@type"] != "MenuItem" || soup["name"] != "Leek soup" || soup["description"] != "With chives" || soup["image"] != "https://example.com/a.jpg" {
		t.Errorf("soup = %v", soup)
	}
	offer := asMap(t, soup["offers"])
	if offer["@type"] != "Offer" || offer["priceCurrency"] != "EUR" || offer["availability"] != "https://schema.org/InStock" ||
		!regexp.MustCompile(`^\d+(\.\d{2})?$`).MatchString(offer["price"].(string)) || offer["price"] != "5.50" {
		t.Errorf("offer = %v", offer)
	}
	diets := asList(t, soup["suitableForDiet"])
	if !reflect.DeepEqual(diets, []any{"https://schema.org/VeganDiet", "https://schema.org/GlutenFreeDiet"}) {
		t.Errorf("diets = %v (dairy_free has no schema.org value)", diets)
	}
	stew := asMap(t, items[1])
	if asMap(t, stew["offers"])["availability"] != "https://schema.org/SoldOut" {
		t.Errorf("sold out stew = %v", stew)
	}
	if _, ok := stew["image"]; ok {
		t.Error("a relative image must not be emitted")
	}
	bread := asMap(t, items[2])
	if _, ok := bread["offers"]; ok {
		t.Errorf("an item without a price has no offers: %v", bread)
	}
	loose := asList(t, got.Doc["hasMenuItem"])
	if len(loose) != 1 || asMap(t, loose[0])["name"] != "Water" || asMap(t, asMap(t, loose[0])["offers"])["price"] != "2.00" {
		t.Errorf("loose items = %v", loose)
	}
}

func TestEnrichKeepsSpecificTypeAndExistingKeys(t *testing.T) {
	ldHost(t, ldMenus)
	d := menuDoc()
	d.Doc["@type"] = "Article"
	d.Doc["name"] = "Our own title"
	d.Doc["hasMenuSection"] = "mine"
	got := enrich(t, d)
	if got.Doc["@type"] != "Article" || got.Doc["name"] != "Our own title" || got.Doc["hasMenuSection"] != "mine" {
		t.Errorf("existing keys were replaced: %v", got.Doc)
	}
	for _, generic := range []string{"", "WebPage", "CreativeWork"} {
		d := menuDoc()
		if generic == "" {
			delete(d.Doc, "@type")
		} else {
			d.Doc["@type"] = generic
		}
		if got := enrich(t, d); got.Doc["@type"] != "Menu" {
			t.Errorf("generic type %q gave %v", generic, got.Doc["@type"])
		}
	}
}

func TestEnrichMenuPageHasPart(t *testing.T) {
	ldHost(t, ldMenus)
	got := enrich(t, menuPageDoc())
	parts := asList(t, got.Doc["hasPart"])
	if len(parts) != 1 {
		t.Fatalf("hasPart = %v, want only the menu shown today", parts)
	}
	p := asMap(t, parts[0])
	if p["@type"] != "Menu" || p["name"] != "Lunch" || p["url"] != "https://example.com/menu/lunch" {
		t.Errorf("part = %v", p)
	}
	if got.Doc["@type"] != "WebPage" {
		t.Errorf("the page type changed: %v", got.Doc["@type"])
	}
	d := menuPageDoc()
	d.Doc["hasPart"] = "mine"
	if got := enrich(t, d); got.Doc["hasPart"] != "mine" {
		t.Error("an existing hasPart was replaced")
	}
}

func TestEnrichLeavesOtherDocsAlone(t *testing.T) {
	h := ldHost(t, ldMenus)
	other := sdk.JSONLDDoc{Entity: sdk.EntityRef{SchemaSlug: "page", Slug: "about"}, BaseURL: "https://example.com",
		Doc: map[string]any{"@type": "WebPage", "url": "https://example.com/about"}}
	if got := enrich(t, other); !reflect.DeepEqual(got.Doc, other.Doc) {
		t.Errorf("doc = %v", got.Doc)
	}
	wrongURL := menuPageDoc()
	wrongURL.Doc["url"] = "https://example.com/elsewhere"
	if got := enrich(t, wrongURL); got.Doc["hasPart"] != nil {
		t.Error("a page whose url is not /menu got parts")
	}
	if len(h.entityCalls) != 0 {
		t.Errorf("an unrelated doc made %d host calls", len(h.entityCalls))
	}
	unknown := menuDoc()
	unknown.Entity.Slug = "not-shown"
	if got := enrich(t, unknown); got.Doc["@type"] != "Thing" || got.Doc["hasMenuSection"] != nil {
		t.Errorf("a menu that is not shown was enriched: %v", got.Doc)
	}
	dated := menuDoc()
	dated.Entity.Slug = "later"
	if got := enrich(t, dated); got.Doc["@type"] != "Thing" {
		t.Errorf("a dated menu not shown today was enriched: %v", got.Doc)
	}
}

func TestEnrichHostErrorLeavesDocUnchanged(t *testing.T) {
	newFakeHost(t)
	in := menuDoc()
	if got := enrich(t, in); !reflect.DeepEqual(got.Doc, in.Doc) {
		t.Errorf("doc = %v", got.Doc)
	}
}

// ldAllowed lists the keys a node of each type may hold. Core prints the
// LocalBusiness node with hasMenu; this plugin never does (ISC-A-3).
var ldAllowed = map[string][]string{
	"Menu":        {"@context", "@type", "name", "url", "description", "hasMenuSection", "hasMenuItem"},
	"MenuSection": {"@type", "name", "hasMenuItem"},
	"MenuItem":    {"@type", "name", "description", "image", "offers", "suitableForDiet"},
	"Offer":       {"@type", "price", "priceCurrency", "availability"},
	"WebPage":     {"@context", "@type", "url", "hasPart"},
}

func checkShape(t *testing.T, v any, path string) {
	t.Helper()
	switch x := v.(type) {
	case map[string]any:
		typ, _ := x["@type"].(string)
		allowed, known := ldAllowed[typ]
		if !known {
			t.Errorf("%s: node type %q is not one the plugin may emit", path, typ)
		}
		for k, val := range x {
			if !slices.Contains(allowed, k) {
				t.Errorf("%s: %s holds key %q", path, typ, k)
			}
			if k == "hasMenu" || k == "acceptsReservations" || typ == "LocalBusiness" || typ == "Restaurant" {
				t.Errorf("%s: forbidden %s %s", path, typ, k)
			}
			checkShape(t, val, path+"."+k)
		}
	case []any:
		if len(x) > maxLDItems {
			t.Errorf("%s: %d elements", path, len(x))
		}
		for i, e := range x {
			checkShape(t, e, fmt.Sprintf("%s[%d]", path, i))
		}
	}
}

func TestEnrichShape(t *testing.T) {
	ldHost(t, ldMenus)
	e := enrich(t, menuDoc())
	e.Doc["@type"] = "Menu"
	checkShape(t, e.Doc, "menu")
	p := enrich(t, menuPageDoc())
	checkShape(t, p.Doc, "page")
}

func TestEnrichCapsArrays(t *testing.T) {
	var items []string
	for i := range 90 {
		items = append(items, fmt.Sprintf(`{"section":"S%d","name":"i%d"}`, i, i))
	}
	ldHost(t, `[{"slug":"lunch","name":"Lunch","status":"published","attributes":{"items":[`+strings.Join(items, ",")+`]}}]`)
	// Sections are capped by the board (40) and the output (60).
	got := enrich(t, menuDoc())
	if n := len(asList(t, got.Doc["hasMenuSection"])); n != maxSections {
		t.Errorf("sections = %d, want %d", n, maxSections)
	}
	checkShape(t, got.Doc["hasMenuSection"], "sections")
}
