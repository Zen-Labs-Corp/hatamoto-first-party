package main

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Limits of a collection (section 24). They are code limits, not settings.
const (
	maxCollectionRules   = 12
	maxCollections       = 100
	maxCollectionEntries = 500
)

var collectionSlugRe = regexp.MustCompile(`^[a-z0-9-]{1,80}$`)

// collectionRule is one rule of a rules collection. Which fields are used
// depends on Field (section 24).
type collectionRule struct {
	Field string `json:"field"`
	Kind  string `json:"kind,omitempty"`  // term: the term kind
	Slug  string `json:"slug,omitempty"`  // term: the term slug
	Value string `json:"value,omitempty"` // brand
	Min   int64  `json:"min,omitempty"`   // price, minor units
	Max   int64  `json:"max,omitempty"`   // price, minor units, 0 is no limit
	Days  int    `json:"days,omitempty"`  // newest, 1 to 365
}

type collection struct {
	ID          int64            `json:"id"`
	Slug        string           `json:"slug"`
	Title       string           `json:"title"`
	Description string           `json:"description"`
	Kind        string           `json:"kind"`
	Match       string           `json:"match"`
	Rules       []collectionRule `json:"rules"`
	EntryIDs    []string         `json:"entry_ids"`
	Sort        string           `json:"sort"`
	Published   bool             `json:"published"`
	UpdatedAt   string           `json:"updated_at"`
}

// builtinAll is the collection of every product. It is code, not a row: it
// cannot be saved or deleted and is always published.
func builtinAll() collection {
	return collection{
		Slug: slugAll, Title: "All products", Kind: kindRules, Match: matchAll,
		Rules: []collectionRule{}, EntryIDs: []string{}, Sort: sortNew, Published: true,
	}
}

// validateCollection returns "" or a plain message for the owner.
func validateCollection(c collection) string {
	if c.Slug == slugAll {
		return "The slug all is reserved for the built-in collection."
	}
	if !collectionSlugRe.MatchString(c.Slug) {
		return "The slug takes 1 to 80 characters: lower case letters, digits and dashes."
	}
	if strings.ContainsRune(c.Title+c.Description, 0) {
		return "Text cannot hold a NUL character."
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(c.Title)); n < 1 || n > 120 {
		return "The title takes 1 to 120 characters."
	}
	if utf8.RuneCountInString(c.Description) > 1000 {
		return "The description takes up to 1000 characters."
	}
	if c.Kind != kindRules && c.Kind != kindManual {
		return "The kind is rules or manual."
	}
	if c.Match != matchAll && c.Match != matchAny {
		return "Match is all or any."
	}
	switch c.Sort {
	case sortNew, sortPriceAsc, sortPriceDesc, sortTitle:
	case sortManual:
		if c.Kind != kindManual {
			return "Manual order is only for a hand-picked collection."
		}
	default:
		return "That sort order is not known."
	}
	if len(c.Rules) > maxCollectionRules {
		return "A collection takes up to 12 rules."
	}
	for _, r := range c.Rules {
		if msg := validateRule(r); msg != "" {
			return msg
		}
	}
	if len(c.EntryIDs) > maxCollectionEntries {
		return "A collection takes up to 500 products."
	}
	seen := map[string]bool{}
	for _, id := range c.EntryIDs {
		if !validProductID(id) {
			return "A product id is not valid."
		}
		if seen[id] {
			return "A product is listed twice."
		}
		seen[id] = true
	}
	return ""
}

func validateRule(r collectionRule) string {
	switch r.Field {
	case ruleTerm:
		if !termSlugRe.MatchString(r.Kind) || !termSlugRe.MatchString(r.Slug) {
			return "A term rule needs a kind and a slug."
		}
	case ruleBrand:
		if strings.ContainsRune(r.Value, 0) {
			return "Text cannot hold a NUL character."
		}
		if n := utf8.RuneCountInString(strings.TrimSpace(r.Value)); n < 1 || n > 80 {
			return "A brand rule takes 1 to 80 characters."
		}
	case rulePrice:
		if r.Min < 0 || r.Min > maxMoney || r.Max < 0 || r.Max > maxMoney || r.Max != 0 && r.Max < r.Min {
			return "A price rule needs amounts from 0 up, with the highest not below the lowest."
		}
	case ruleOnSale, ruleInStock:
	case ruleNewest:
		if r.Days < 1 || r.Days > 365 {
			return "A newest rule takes 1 to 365 days."
		}
	default:
		return "That rule is not known."
	}
	return ""
}
