package main

import "testing"

func TestJSONLDSpecificType(t *testing.T) {
	ldHost(t, ldRowJSON("42500000", "available", "null", "null", "51.5", "-0.12", "exact"))
	got := enrich(t, map[string]any{"@type": "Product", "name": "Item"})
	offer, _ := got.Doc["offers"].(map[string]any)
	if got.Doc["@type"] != "Product" || offer == nil || offer["price"] != "425000" {
		t.Fatalf("product: %v", got.Doc)
	}
	for _, k := range []string{"datePosted", "contentLocation"} {
		if _, ok := got.Doc[k]; ok {
			t.Errorf("a specific type must not gain %s", k)
		}
	}
}

func TestJSONLDSpecificTypeList(t *testing.T) {
	ldHost(t, ldRowJSON("42500000", "available", "null", "null", "null", "null", "area"))
	got := enrich(t, map[string]any{"@type": []any{"Product", "Thing"}})
	list, _ := got.Doc["@type"].([]any)
	if len(list) != 2 || list[0] != "Product" || got.Doc["offers"] == nil {
		t.Errorf("list type: %v", got.Doc)
	}
}

func TestJSONLDSpecificTypeOnRequestUnchanged(t *testing.T) {
	ldHost(t, ldRowJSON("42500000", "available", "null", `"on_request"`, "null", "null", "area"))
	if got := enrich(t, map[string]any{"@type": "Product"}); len(got.Doc) != 1 || got.Doc["@type"] != "Product" {
		t.Errorf("on request: %v", got.Doc)
	}
}

func TestJSONLDSpecificTypeKeepsOwnOffers(t *testing.T) {
	ldHost(t, ldRowJSON("42500000", "available", "null", "null", "null", "null", "area"))
	got := enrich(t, map[string]any{"@type": "Product", "offers": "mine"})
	if got.Doc["offers"] != "mine" {
		t.Errorf("own offers replaced: %v", got.Doc)
	}
}

func TestJSONLDSpecificTypeReserved(t *testing.T) {
	ldHost(t, ldRowJSON("42500000", "reserved", "null", "null", "null", "null", "area"))
	offer, _ := enrich(t, map[string]any{"@type": "Product"}).Doc["offers"].(map[string]any)
	if offer["availability"] != "https://schema.org/LimitedAvailability" {
		t.Errorf("offer: %v", offer)
	}
}
