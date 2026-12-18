package main

import (
	"slices"
	"strings"

	"hatamoto.dev/sdk"
)

const (
	// entryReviewsPrefix is the request path prefix (plugin.json page_path_prefixes) under which an
	// entry page gets the reviews block appended when it does not hold one.
	entryReviewsPrefix = "/places/"
	reviewPolicyPath   = "/review-policy"
	contentRulesPath   = "/content-rules"
	maxPageBlocks      = 200 // host limit: a result with more is dropped whole
)

// withEntryReviews returns the page blocks with a listing_reviews block for the
// entry appended, or p.Blocks unchanged when the page is not an indexed entry
// under the prefix or already holds an entry reviews block. get loads the
// settings (once per render, shared with the caller) and is called only when
// the page is an entry page that needs them.
func withEntryReviews(p sdk.PageContext, get func() settings) []sdk.Block {
	if p.Entity == nil || !strings.HasPrefix(p.Path, entryReviewsPrefix) || !entryIDRe.MatchString(p.Entity.ID) || len(p.Blocks) >= maxPageBlocks {
		return p.Blocks
	}
	if slices.ContainsFunc(p.Blocks, func(b sdk.Block) bool {
		return b.Type == reviewsSectionType && paramText(b.Content["kind"]) != "latest"
	}) {
		return p.Blocks // hidden ones count: the owner hid it on purpose
	}
	if s := get(); !s.accepts(p.Entity.SchemaSlug) {
		return p.Blocks
	}
	return append(slices.Clone(p.Blocks), sdk.Block{Type: reviewsSectionType, Content: map[string]any{
		"entry": p.Entity.ID, "claim": true,
		"text": map[string]any{"review_policy_path": reviewPolicyPath, "content_rules_path": contentRulesPath},
	}})
}
