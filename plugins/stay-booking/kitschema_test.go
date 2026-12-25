package main

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// appendixJSON returns the first json block after the heading in CONTRACT.md.
func appendixJSON(t *testing.T, heading string) map[string]any {
	t.Helper()
	c := readFile(t, "CONTRACT.md")
	i := strings.Index(c, "\n"+heading+"\n")
	if i < 0 {
		t.Fatalf("CONTRACT.md has no %q", heading)
	}
	rest := c[i:]
	a := strings.Index(rest, "```json\n")
	if a < 0 {
		t.Fatalf("%s: no json block", heading)
	}
	rest = rest[a+len("```json\n"):]
	b := strings.Index(rest, "\n```")
	if b < 0 {
		t.Fatalf("%s: json block not closed", heading)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(rest[:b]), &v); err != nil {
		t.Fatalf("%s: %v", heading, err)
	}
	return v
}

type rentalsKit struct {
	Plugins []struct{ Name, Range string }
	Themes  []struct {
		Name, Range string
		Activate    bool
	}
	Schemas []json.RawMessage
}

func readRentalsKit(t *testing.T) rentalsKit {
	t.Helper()
	raw, err := os.ReadFile("../../kits/rentals/kit.json")
	if err != nil {
		t.Fatal(err)
	}
	var kit rentalsKit
	if err := json.Unmarshal(raw, &kit); err != nil {
		t.Fatal(err)
	}
	return kit
}

// The rentals kit's room entry is the contract's Homes appendix (section 22 "schema source"):
// check-kit's schema parity step cannot see it because stay-booking has no entity_schema.
func TestRentalsKitHomesSchema(t *testing.T) {
	want := appendixJSON(t, "## Appendix: room schema (Homes)")
	for _, s := range readRentalsKit(t).Schemas {
		var got map[string]any
		if err := json.Unmarshal(s, &got); err != nil {
			t.Fatal(err)
		}
		if got["slug"] != "room" {
			continue
		}
		if reflect.DeepEqual(got, want) {
			schema, _ := got["schema"].(map[string]any)
			req, _ := schema["required"].([]any)
			if !slices.Contains(req, any("stay_kind")) {
				t.Errorf("room schema required = %v, want it to include stay_kind", req)
			}
			return
		}
		for k, w := range want {
			if !reflect.DeepEqual(got[k], w) {
				t.Errorf("kits/rentals room entry differs from the CONTRACT Homes appendix at %q", k)
			}
		}
		for k := range got {
			if _, ok := want[k]; !ok {
				t.Errorf("kits/rentals room entry has key %q that the CONTRACT Homes appendix does not", k)
			}
		}
		return
	}
	t.Error("kits/rentals has no room schema")
}

// Section 22 "kit range" and "kit range, theme".
func TestRentalsKitRanges(t *testing.T) {
	kit := readRentalsKit(t)
	found := false
	for _, p := range kit.Plugins {
		if p.Name == "stay-booking" {
			found = true
			if p.Range != "^0.3" {
				t.Errorf("rentals kit stay-booking range = %q, want ^0.3", p.Range)
			}
		}
	}
	if !found {
		t.Error("rentals kit has no stay-booking plugin")
	}
	found = false
	for _, th := range kit.Themes {
		if th.Name == "yuugen" {
			found = true
			if th.Range != ">=0.4.0 <1.0.0" || !th.Activate {
				t.Errorf("rentals kit yuugen = %q activate %v, want >=0.4.0 <1.0.0 and activate", th.Range, th.Activate)
			}
		}
	}
	if !found {
		t.Error("rentals kit has no yuugen theme")
	}
}
