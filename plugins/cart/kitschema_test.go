package main

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

var productKeys = []string{"gallery", "price", "compare_at_price", "summary", "details", "option_label", "variants", "sku", "weight_g", "brand", "gtin", "tax_code", "confirm_text", "pickup_only", "max_per_order", "no_withdrawal", "specs", "quantity_step", "min_per_order"}

func readProductSchema(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile("kit-schemas/product.json")
	if err != nil {
		t.Fatal(err)
	}
	var s map[string]any
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func obj(t *testing.T, v any, what string) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("%s is not an object", what)
	}
	return m
}

func props(t *testing.T, s map[string]any) map[string]any {
	return obj(t, s["properties"], "properties")
}

func orderOf(t *testing.T, s map[string]any) []string {
	t.Helper()
	var out []string
	for _, v := range s["x-hm-order"].([]any) {
		out = append(out, v.(string))
	}
	return out
}

func TestProductKeys(t *testing.T) {
	s := readProductSchema(t)
	var got []string
	for k := range props(t, s) {
		got = append(got, k)
	}
	slices.Sort(got)
	want := slices.Clone(productKeys)
	slices.Sort(want)
	if !slices.Equal(got, want) || len(got) != 19 {
		t.Fatalf("keys %v, want %v", got, want)
	}
	if o := orderOf(t, s); !slices.Equal(o, productKeys) {
		t.Fatalf("x-hm-order %v", o)
	}
}

func TestProductShape(t *testing.T) {
	var walk func(v any, path string)
	walk = func(v any, path string) {
		switch n := v.(type) {
		case map[string]any:
			for _, banned := range []string{"additionalProperties", "patternProperties"} {
				if _, ok := n[banned]; ok {
					t.Errorf("%s: %s is not allowed", path, banned)
				}
			}
			if n["type"] == "array" {
				items, ok := n["items"].(map[string]any)
				if !ok {
					t.Errorf("%s: array without items", path)
				} else if items["type"] == "array" {
					t.Errorf("%s: array of arrays", path)
				}
			}
			for k, c := range n {
				walk(c, path+"/"+k)
			}
		case []any:
			for i, c := range n {
				walk(c, path+"/"+string(rune('0'+i%10)))
			}
		}
	}
	walk(readProductSchema(t), "")
}

func num(t *testing.T, m map[string]any, key string, want float64) {
	t.Helper()
	if got, ok := m[key].(float64); !ok || got != want {
		t.Errorf("%s = %v, want %v", key, m[key], want)
	}
}

func TestProductSummaryPlainTextarea(t *testing.T) {
	s := obj(t, props(t, readProductSchema(t))["summary"], "summary")
	if s["format"] != "textarea" || s["x-hm-field"] != "plaintext" {
		t.Errorf("summary = %v", s)
	}
	if _, has := s["maxLength"]; has {
		t.Error("summary must not cap its length: existing summaries would fail validation")
	}
}

func TestProductLimits(t *testing.T) {
	p := props(t, readProductSchema(t))
	num(t, obj(t, p["gallery"], "gallery"), "maxItems", 12)

	variants := obj(t, p["variants"], "variants")
	num(t, variants, "maxItems", 100)
	vp := props(t, obj(t, variants["items"], "variants.items"))
	if len(vp) != 7 {
		t.Errorf("variant keys %d, want 7", len(vp))
	}
	for _, k := range []string{"key", "label", "sku", "price", "image", "weight_g", "gtin"} {
		if _, ok := vp[k]; !ok {
			t.Errorf("variant key %s missing", k)
		}
	}

	specs := obj(t, p["specs"], "specs")
	num(t, specs, "maxItems", 20)
	sp := props(t, obj(t, specs["items"], "specs.items"))
	num(t, obj(t, sp["label"], "spec label"), "maxLength", 40)
	num(t, obj(t, sp["value"], "spec value"), "maxLength", 120)

	step := obj(t, p["quantity_step"], "quantity_step")
	num(t, step, "minimum", 1)
	num(t, step, "maximum", 48)
	num(t, step, "default", 1)
	minimum := obj(t, p["min_per_order"], "min_per_order")
	num(t, minimum, "minimum", 0)
	num(t, minimum, "maximum", 480)
	num(t, minimum, "default", 0)
	maxPer := obj(t, p["max_per_order"], "max_per_order")
	num(t, maxPer, "minimum", 0)
	num(t, maxPer, "default", 0)
}

// The retail kit relies on cart 0.4.0 (member accounts on /account, on top of gift cards, digital goods, recovery emails);
// a looser range lets the kit keep an installed older cart.
func TestRetailKitNeedsCart040(t *testing.T) {
	raw, err := os.ReadFile("../../kits/retail/kit.json")
	if err != nil {
		t.Fatal(err)
	}
	var kit struct {
		Plugins []struct{ Name, Range string }
	}
	if err := json.Unmarshal(raw, &kit); err != nil {
		t.Fatal(err)
	}
	for _, p := range kit.Plugins {
		if p.Name == "cart" {
			if p.Range != "^0.4.1" {
				t.Errorf("retail kit cart range = %q, want ^0.4.1", p.Range)
			}
			return
		}
	}
	t.Error("retail kit has no cart plugin")
}
