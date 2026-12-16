package main

import (
	"slices"
	"strings"
	"unicode"

	"hatamoto.dev/sdk"
)

const maxDesignationPath = 300

// designation is where a gift goes. Kind is "fund" or "entry"; Ref is the fund
// slug or the entry path; Label is the name shown on the receipt.
type designation struct{ Kind, Ref, Label string }

// resolveDesignation turns the ?for= value into a designation. "" is where
// most needed, "fund:<slug>" is a fund of the settings, and a site path is a
// published entry that is not a page or post and either has a type the owner
// allowed or, with no types set, carries goal_amount or gift_examples. Anything
// else, and any host error, is refused.
func resolveDesignation(s settings, raw string) (designation, bool) {
	if raw == "" {
		return designation{"fund", fundDefault, fundDefaultLabel}, true
	}
	if slug, ok := strings.CutPrefix(raw, "fund:"); ok {
		for _, f := range s.funds() {
			if f.Slug == slug {
				return designation{"fund", f.Slug, f.Label}, true
			}
		}
		return designation{}, false
	}
	if !entryPathOK(raw) {
		return designation{}, false
	}
	var e struct {
		SchemaSlug string         `json:"schema_slug"`
		Name       string         `json:"name"`
		Attributes map[string]any `json:"attributes"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"path": raw}, &e); err != nil {
		return designation{}, false
	}
	if e.SchemaSlug == "" || e.SchemaSlug == "page" || e.SchemaSlug == "post" {
		return designation{}, false
	}
	if len(s.DesignationTypes) > 0 {
		if !slices.Contains(s.DesignationTypes, e.SchemaSlug) {
			return designation{}, false
		}
	} else if _, goal := e.Attributes["goal_amount"]; !goal {
		if _, ex := e.Attributes["gift_examples"]; !ex {
			return designation{}, false
		}
	}
	label := capRunes(strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, e.Name)), 120)
	if label == "" {
		return designation{}, false
	}
	return designation{"entry", raw, label}, true
}

// entryPathOK reports whether raw is a plain site path: it starts with one
// "/", stays under 300 bytes and holds no "//", "..", query, fragment,
// backslash or control character.
func entryPathOK(raw string) bool {
	if !strings.HasPrefix(raw, "/") || len(raw) > maxDesignationPath ||
		strings.Contains(raw, "//") || strings.Contains(raw, "..") || strings.ContainsAny(raw, "?#\\") {
		return false
	}
	return !strings.ContainsFunc(raw, unicode.IsControl)
}
