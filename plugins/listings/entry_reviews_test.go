package main

import (
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func entryPage(path string, blocks ...sdk.Block) sdk.PageContext {
	return sdk.PageContext{Path: path, Entity: &sdk.EntitySummary{ID: "p1", SchemaSlug: "listing"}, Blocks: blocks}
}

func reviewBlocks(blocks []sdk.Block) []sdk.Block {
	var out []sdk.Block
	for _, b := range blocks {
		if b.Type == reviewsSectionType {
			out = append(out, b)
		}
	}
	return out
}

func TestEntryPageGetsReviewsBlock(t *testing.T) {
	claimHost(t, "false")
	out, err := searchPage(entryPage("/places/the-copper-kettle"))
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Blocks) != 1 || out.Blocks[0].Type != reviewsSectionType {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	c := out.Blocks[0].Content
	text, _ := c["text"].(map[string]any)
	lst, _ := c["lst"].(map[string]any)
	if c["entry"] != "p1" || c["claim"] != true || text["review_policy_path"] != "/review-policy" || text["content_rules_path"] != "/content-rules" || lst["id"] != "p1" || lst["claimed"] != false {
		t.Fatalf("content = %+v", c)
	}
	html := renderSection(t, "listing_reviews", c)
	for _, want := range []string{
		`action="/p/listings/r/new"`,
		`<a class="lst-claim-link" href="/claim?t=p1">Is this yours? Claim it</a>`,
		`<a href="/review-policy">How we check reviews</a>`,
		`<a href="/content-rules">Content rules</a>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s in %s", want, html)
		}
	}
}

func TestEntryPageClaimedBlock(t *testing.T) {
	claimHost(t, "true")
	out, _ := searchPage(entryPage("/places/x"))
	html := renderSection(t, "listing_reviews", out.Blocks[0].Content)
	if !strings.Contains(html, "✓ Claimed") || strings.Contains(html, "lst-claim-link") {
		t.Errorf("html = %s", html)
	}
}

func TestEntryReviewsIdempotent(t *testing.T) {
	claimHost(t, "false")
	for name, b := range map[string]sdk.Block{
		"entry":  {Type: reviewsSectionType, Content: map[string]any{"entry": "p1"}},
		"hidden": {Type: reviewsSectionType, Hidden: true, Content: map[string]any{"entry": "p1"}},
	} {
		out, _ := searchPage(entryPage("/places/x", b))
		if len(out.Blocks) != 1 {
			t.Errorf("%s: %d blocks", name, len(out.Blocks))
		}
	}
	latest := sdk.Block{Type: reviewsSectionType, Content: map[string]any{"kind": "latest"}}
	out, _ := searchPage(entryPage("/places/x", latest))
	if len(reviewBlocks(out.Blocks)) != 2 {
		t.Errorf("latest blocked the append: %+v", out.Blocks)
	}
}

func TestEntryReviewsOtherPagesUnchanged(t *testing.T) {
	filler := make([]sdk.Block, maxPageBlocks)
	for i := range filler {
		filler[i] = sdk.Block{Type: "content"}
	}
	cases := map[string]sdk.PageContext{
		"other path":  entryPage("/used-cars/x"),
		"locale path": entryPage("/xx/places/x"),
		"bare prefix": entryPage("/places"),
		"no entity":   {Path: "/places/x"},
		"bad type":    {Path: "/places/x", Entity: &sdk.EntitySummary{ID: "p1", SchemaSlug: "page"}},
		"bad id":      {Path: "/places/x", Entity: &sdk.EntitySummary{ID: "a b", SchemaSlug: "listing"}},
		"full page":   entryPage("/places/x", filler...),
	}
	for name, p := range cases {
		h := claimHost(t, "false")
		if got := withEntryReviews(p, loadSettings); !reflect.DeepEqual(got, p.Blocks) {
			t.Errorf("%s: blocks changed", name)
		}
		out, _ := searchPage(p)
		if !reflect.DeepEqual(out.Blocks, p.Blocks) {
			t.Errorf("%s: searchPage changed the blocks", name)
		}
		if len(h.dbCalls()) != 0 {
			t.Errorf("%s: db calls %+v", name, h.dbCalls())
		}
	}
}

// settingsGets counts the settings.get calls the host sees while fn runs.
func settingsGets(t *testing.T, fn func()) int {
	t.Helper()
	n := 0
	inner := callHost
	callHost = func(name string, args, out any) error {
		if name == sdk.FnSettingsGet {
			n++
		}
		return inner(name, args, out)
	}
	defer func() { callHost = inner }()
	fn()
	return n
}

func TestEntryPageReadsSettingsOnce(t *testing.T) {
	h := searchHost(t, 3)
	search := sdk.Block{ID: "s1", Type: sectionType, Content: searchFixtureProps(t)}
	p := entryPage("/places/x", search)
	if n := settingsGets(t, func() { searchPage(p) }); n != 1 {
		t.Errorf("%d settings.get calls on an entry page with a search block, want 1", n)
	}
	if n := settingsGets(t, func() { searchPage(sdk.PageContext{Path: "/about"}) }); n != 0 {
		t.Errorf("%d settings.get calls on a plain page, want 0", n)
	}
	if len(h.dbCalls()) == 0 {
		t.Error("the search block was not filled")
	}
}
