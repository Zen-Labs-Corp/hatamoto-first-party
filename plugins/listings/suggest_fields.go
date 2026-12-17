package main

import (
	"slices"
	"strings"
)

// suggestAllow is the static list of the manifest's runs[0].suggests[0].fields:
// the only keys a contributor may suggest (contract section 21). Core checks
// suggested keys against the manifest list, so this list and the manifest
// must stay equal.
var suggestAllow = []string{
	"summary", "body", "phone", "public_email", "website", "social",
	"hours", "hours_note", "features", "price_range", "categories",
}

const (
	attrPhone            = "phone" // the literal attribute of the phone number
	suggestSchema        = "listing"
	maxSuggestCategories = 3
	maxSuggestBytes      = 3500 // encoded fields; the run payload must fit 4096
)

// suggestKind is how the edit form shows a suggestible field.
type suggestKind int

const (
	skText suggestKind = iota
	skLongText
	skEmail
	skURL
	skPhone
	skLines
	skHours
	skRefs
)

var suggestKinds = map[string]suggestKind{
	"summary": skLongText, "body": skLongText, "phone": skPhone, "public_email": skEmail,
	"website": skURL, "social": skLines, "hours": skHours, "hours_note": skText,
	"features": skLines, "price_range": skText, "categories": skRefs,
}

// suggestAttrSettings names the *_attr setting that maps a manifest key to
// the entry attribute; every other key is literal.
var suggestAttrSettings = map[string]string{
	"summary": "summary_attr", "hours": "hours_attr", "categories": "category_attr",
}

// mappedAttr is the entry attribute a manifest key is stored under.
func (s settings) mappedAttr(key string) string {
	if setting, ok := suggestAttrSettings[key]; ok {
		return s.attr(setting)
	}
	return key
}

// suggestKeys is suggestAllow narrowed by the suggest_fields setting, minus
// the keys whose mapped attribute differs from the key (core would refuse
// them), in suggestAllow order.
func suggestKeys(s settings) []string {
	var out []string
	for _, k := range suggestAllow {
		if slices.Contains(s.SuggestFields, k) && s.mappedAttr(k) == k {
			out = append(out, k)
		}
	}
	return out
}

// filterSuggest keeps only the keys suggestKeys allows. It is pure and runs
// twice: at the public route and again in the run.
func filterSuggest(s settings, f map[string]any) map[string]any {
	f = normalStoredAttrs(s, f)
	out := make(map[string]any, len(f))
	for _, k := range suggestKeys(s) {
		if v, ok := f[k]; ok {
			out[k] = v
		}
	}
	return out
}

// parseSuggestFields reads the suggest_fields comma list: lower-cased, only
// keys of suggestAllow, no repeats. Empty gives every key; a list with no valid
// key gives none, so a typo never widens the setting.
func parseSuggestFields(list string) []string {
	if strings.TrimSpace(list) == "" {
		return slices.Clone(suggestAllow)
	}
	var out []string
	for _, p := range strings.Split(list, ",") {
		p = strings.ToLower(strings.TrimSpace(p))
		if slices.Contains(suggestAllow, p) && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}
