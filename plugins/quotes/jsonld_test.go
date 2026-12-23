package main

import (
	"errors"
	"reflect"
	"testing"

	"hatamoto.dev/sdk"
)

func areaDoc(schema string) sdk.JSONLDDoc {
	return sdk.JSONLDDoc{
		Entity:  sdk.EntityRef{ID: "e1", SchemaSlug: schema},
		BaseURL: "https://example.com/",
		Doc:     map[string]any{"@type": "Service", "name": "Ashby"},
	}
}

func TestJSONLDServiceArea(t *testing.T) {
	h := newFakeHost(t)
	var got map[string]any
	h.entity = func(args map[string]any) (string, error) {
		got = args
		return `{"attributes":{"towns":[" Ashby ","Upper Ashby","Ashby",""]}}`, nil
	}
	out, err := jsonldFilter(areaDoc("service-area"))
	if err != nil || got["id"] != "e1" {
		t.Fatalf("%v, args %v", err, got)
	}
	want := []any{map[string]any{"@type": "Place", "name": "Ashby"}, map[string]any{"@type": "Place", "name": "Upper Ashby"}}
	if !reflect.DeepEqual(out.Doc["areaServed"], want) {
		t.Errorf("areaServed = %v", out.Doc["areaServed"])
	}
	if !reflect.DeepEqual(out.Doc["provider"], map[string]any{"@id": "https://example.com#organization"}) {
		t.Errorf("provider = %v", out.Doc["provider"])
	}
	if out.Doc["@type"] != "Service" || out.Doc["name"] != "Ashby" {
		t.Errorf("core keys changed: %v", out.Doc)
	}
	if len(h.other) != 1 || len(h.dbCalls()) != 0 {
		t.Errorf("host calls: %v", h.other)
	}
}

func TestJSONLDOtherNodesUntouched(t *testing.T) {
	h := newFakeHost(t)
	for _, schema := range []string{"service", "page", ""} {
		out, err := jsonldFilter(areaDoc(schema))
		if err != nil || len(out.Doc) != 2 {
			t.Errorf("%q: %v, %v", schema, out.Doc, err)
		}
	}
	if len(h.other) != 0 {
		t.Errorf("host calls for other nodes: %v", h.other)
	}
}

func TestJSONLDFailsOpen(t *testing.T) {
	h := newFakeHost(t)
	h.entity = func(map[string]any) (string, error) { return "", errors.New("down") }
	if out, err := jsonldFilter(areaDoc("service-area")); err != nil || len(out.Doc) != 2 {
		t.Errorf("host error: %v, %v", out.Doc, err)
	}
	callHost = func(string, any, any) error { panic("host exploded") }
	if out, err := jsonldFilter(areaDoc("service-area")); err != nil || len(out.Doc) != 2 {
		t.Errorf("panic: %v, %v", out.Doc, err)
	}
}

func TestJSONLDEmptyTownsAndBase(t *testing.T) {
	h := newFakeHost(t)
	h.entity = func(map[string]any) (string, error) { return `{"attributes":{"towns":[]}}`, nil }
	out, _ := jsonldFilter(areaDoc("service-area"))
	if _, ok := out.Doc["areaServed"]; ok || out.Doc["provider"] == nil {
		t.Errorf("empty towns: %v", out.Doc)
	}
	h.entity = func(map[string]any) (string, error) { return `{"attributes":{"towns":["A"]}}`, nil }
	d := areaDoc("service-area")
	d.BaseURL = ""
	out, _ = jsonldFilter(d)
	if _, ok := out.Doc["provider"]; ok || out.Doc["areaServed"] == nil {
		t.Errorf("no base: %v", out.Doc)
	}
}
