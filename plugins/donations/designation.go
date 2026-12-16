package main

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"hatamoto.dev/sdk"
)

const maxDesignationPath = 300

// designation is where a gift goes. Kind is "fund" or "entry"; Ref is the fund
// slug or the entry path; Label is the name shown on the receipt.
type designation struct{ Kind, Ref, Label string }

// entryIDRe is the shape of an entry id (a UUID, dashes optional).
var entryIDRe = regexp.MustCompile(`^[0-9A-Fa-f]{8}-?[0-9A-Fa-f]{4}-?[0-9A-Fa-f]{4}-?[0-9A-Fa-f]{4}-?[0-9A-Fa-f]{12}$`)

// entryDTO is the part of an entities.get answer this plugin reads.
type entryDTO struct {
	SchemaSlug string         `json:"schema_slug"`
	Name       string         `json:"name"`
	Status     string         `json:"status"`
	Path       string         `json:"path"`
	Attributes map[string]any `json:"attributes"`
}

// resolveDesignation turns the ?for= value into a designation. "" is where
// most needed, "fund:<slug>" is a fund of the settings, and an entry id or
// site path is a published entry that is not a page or post and either has a
// type the owner allowed or, with no types set, carries goal_amount or
// gift_examples. Anything else, and any host error, is refused.
func resolveDesignation(s settings, raw string) (designation, bool) {
	d, _, ok := resolveEntry(s, raw)
	return d, ok
}

// resolveEntry is resolveDesignation that also returns the entry attributes
// (nil for a fund). An entry designation's Ref is the entry's canonical path,
// so an id, a path and a path with a trailing slash all key the same gifts.
func resolveEntry(s settings, raw string) (designation, map[string]any, bool) {
	if raw == "" {
		return designation{"fund", fundDefault, fundDefaultLabel}, nil, true
	}
	if slug, ok := strings.CutPrefix(raw, "fund:"); ok {
		for _, f := range s.funds() {
			if f.Slug == slug {
				return designation{"fund", f.Slug, f.Label}, nil, true
			}
		}
		return designation{}, nil, false
	}
	var e entryDTO
	ref := raw
	switch {
	case entryIDRe.MatchString(raw):
		if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": raw}, &e); err != nil || e.Status != "published" || !entryPathOK(e.Path) {
			return designation{}, nil, false
		}
		ref = e.Path
	case entryPathOK(raw):
		if err := callHost(sdk.FnEntitiesGet, map[string]any{"path": raw}, &e); err != nil || (e.Status != "" && e.Status != "published") {
			return designation{}, nil, false
		}
		if entryPathOK(e.Path) {
			ref = e.Path
		}
	default:
		return designation{}, nil, false
	}
	if !entryAllowed(s, e) {
		return designation{}, nil, false
	}
	label := capRunes(strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, e.Name)), 120)
	if label == "" {
		return designation{}, nil, false
	}
	return designation{"entry", ref, label}, e.Attributes, true
}

// entryAllowed reports whether an entry may take gifts: not a page or post,
// of a type in designation_types when that is set, else carrying goal_amount
// or gift_examples.
func entryAllowed(s settings, e entryDTO) bool {
	if e.SchemaSlug == "" || e.SchemaSlug == "page" || e.SchemaSlug == "post" {
		return false
	}
	if len(s.DesignationTypes) > 0 {
		return slices.Contains(s.DesignationTypes, e.SchemaSlug)
	}
	_, goal := e.Attributes["goal_amount"]
	_, ex := e.Attributes["gift_examples"]
	return goal || ex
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
