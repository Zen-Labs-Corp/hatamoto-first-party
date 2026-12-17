package main

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const featuredRows = `[{"id":"p1","name":"Paid Cafe","status":"available","price_minor":1000,"currency":"GBP","path":"/entries/paid","photo":"","area_id":"a1"}]`

// featuredHost is searchHost plus an answer for the placement select. rows is
// the placement answer ("" fails it).
func featuredHost(t *testing.T, rows string) *fakeHost {
	h := searchHost(t, 3)
	organic := h.answer
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "lst_placements") {
			if rows == "" {
				return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
			}
			return rows, nil
		}
		return organic(c)
	}
	return h
}

func placementCalls(h *fakeHost) []call {
	var out []call
	for _, c := range h.calls {
		if strings.Contains(c.sql, "lst_placements") {
			out = append(out, c)
		}
	}
	return out
}

func featuredBlock(t *testing.T) sdk.Block {
	props := searchFixtureProps(t)
	return sdk.Block{ID: "s1", Type: sectionType, Content: props}
}

func featuredLst(t *testing.T, out sdk.PageContext, i int) map[string]any {
	t.Helper()
	l, _ := out.Blocks[i].Content["lst"].(map[string]any)
	if l == nil {
		t.Fatalf("block %d not filled", i)
	}
	return l
}

func TestFeaturedBlockAndOrganicUnchanged(t *testing.T) {
	_ = featuredHost(t, "[]")
	without, _ := searchPage(searchPageCtx(t, map[string]string{"area": "a1"}, featuredBlock(t)))
	h := featuredHost(t, featuredRows)
	with, _ := searchPage(searchPageCtx(t, map[string]string{"area": "a1"}, featuredBlock(t)))
	l, l0 := featuredLst(t, with, 0), featuredLst(t, without, 0)
	f, _ := l["featured"].([]map[string]any)
	if len(f) != 1 || f[0]["placement"] != "Featured · paid placement" || f[0]["name"] != "Paid Cafe" || l["featured_label"] != featuredLabel {
		t.Fatalf("featured = %v", l["featured"])
	}
	if l0["featured"] != nil {
		t.Errorf("featured without placements: %v", l0["featured"])
	}
	if !reflect.DeepEqual(l["cards"], l0["cards"]) {
		t.Errorf("organic cards changed:\n%v\n%v", l["cards"], l0["cards"])
	}
	calls := placementCalls(h)
	if len(calls) != 1 {
		t.Fatalf("%d placement selects, want 1", len(calls))
	}
	if got := fmt.Sprint(calls[0].args); !strings.Contains(got, "a1") || calls[0].args[len(calls[0].args)-1] != 3 {
		t.Errorf("args = %v, want scope a1 and cap 3", calls[0].args)
	}
	assertGuardWords(t, calls[0].sql)

	html := renderSection(t, "listing_search", with.Blocks[0].Content)
	organic := renderSection(t, "listing_search", without.Blocks[0].Content)
	if n := strings.Count(html, `class="lst-placed">Featured · paid placement</span>`); n != 1 {
		t.Errorf("%d labels on %d placed cards", n, len(f))
	}
	strip := regexp.MustCompile(`(?s)<section class="lst-featured">.*?</section>`)
	// Each host signs the alert form and the feed link with its own key.
	sig := regexp.MustCompile(`name="s" value="[^"]*"|/feed\?s=[^"]*`)
	got := sig.ReplaceAllString(strip.ReplaceAllString(html, ""), "")
	if got != sig.ReplaceAllString(organic, "") {
		t.Error("organic markup changed")
	}
}

func TestFeaturedScopeRules(t *testing.T) {
	for name, tc := range map[string]struct {
		query map[string]string
		want  bool
	}{
		"area only":             {map[string]string{"area": "a1"}, true},
		"area and text":         {map[string]string{"area": "a1", "q": "cafe"}, false},
		"area and other filter": {map[string]string{"area": "a1", "min": "100000"}, false},
		"page two":              {map[string]string{"area": "a1", "page": "2"}, false},
		"no filter":             {nil, false},
		"unlisted area":         {map[string]string{"area": "nope"}, false},
	} {
		h := featuredHost(t, featuredRows)
		out, _ := searchPage(searchPageCtx(t, tc.query, featuredBlock(t)))
		if got := featuredLst(t, out, 0)["featured"] != nil; got != tc.want || (len(placementCalls(h)) == 1) != tc.want {
			t.Errorf("%s: featured = %v, placement selects = %d, want %v", name, got, len(placementCalls(h)), tc.want)
		}
	}
}

func TestFeaturedRefFilterIsExactScope(t *testing.T) {
	props := map[string]any{"filters": []any{map[string]any{"key": "f1", "kind": "ref_any", "schema": "category", "descendants": true}}, "per_page": 12.0}
	blk := sdk.Block{ID: "s1", Type: sectionType, Content: props}
	h := featuredHost(t, featuredRows)
	// A single id gives its own scope; the filter's descendants never widen it.
	out, _ := searchPage(searchPageCtx(t, map[string]string{"f1": "a1"}, blk))
	if featuredLst(t, out, 0)["featured"] == nil {
		t.Fatal("no featured for a single category")
	}
	c := placementCalls(h)[0]
	if !strings.Contains(c.sql, "scope_id = $") || strings.Contains(c.sql, "ancestors") || !slices.Contains(c.args, any("a1")) {
		t.Errorf("scope is not the exact id: %v\n%s", c.args, c.sql)
	}
	// Two categories: no scope.
	h = featuredHost(t, featuredRows)
	out, _ = searchPage(searchPageCtx(t, map[string]string{"f1": "a1,a2"}, blk))
	if featuredLst(t, out, 0)["featured"] != nil || len(placementCalls(h)) != 0 {
		t.Errorf("featured for two categories")
	}
}

func TestFeaturedCapFromSettingAndDBError(t *testing.T) {
	h := featuredHost(t, featuredRows)
	h.settings = `{"featured_cap":2}`
	_, _ = searchPage(searchPageCtx(t, map[string]string{"area": "a1"}, featuredBlock(t)))
	c := placementCalls(h)[0]
	if c.args[len(c.args)-1] != 2 {
		t.Errorf("cap arg = %v, want 2", c.args[len(c.args)-1])
	}
	_ = featuredHost(t, "[]")
	base, _ := searchPage(searchPageCtx(t, map[string]string{"area": "a1"}, featuredBlock(t)))
	_ = featuredHost(t, "")
	out, _ := searchPage(searchPageCtx(t, map[string]string{"area": "a1"}, featuredBlock(t)))
	l := featuredLst(t, out, 0)
	if l["featured"] != nil || !reflect.DeepEqual(l["cards"], featuredLst(t, base, 0)["cards"]) {
		t.Errorf("db error changed the list: %v", l["featured"])
	}
}

func TestPlacedEntriesCachesSiteList(t *testing.T) {
	h := featuredHost(t, featuredRows)
	blk := sdk.Block{ID: "pe", Type: plansType, Content: map[string]any{"kind": "site", "limit": 2.0, "text": map[string]any{"ranking": "How results are ranked", "ranking_path": "/ranking"}}}
	for i := 0; i < 2; i++ {
		out, _ := searchPage(sdk.PageContext{Path: "/", Query: map[string]string{}, Blocks: []sdk.Block{blk}})
		l := featuredLst(t, out, 0)
		f, _ := l["featured"].([]map[string]any)
		if len(f) != 1 || f[0]["placement"] != featuredLabel {
			t.Fatalf("render %d: featured = %v", i, l["featured"])
		}
		html := renderSection(t, "placement_plans", out.Blocks[0].Content)
		if !strings.Contains(html, "Featured · paid placement") || !strings.Contains(html, "Paid Cafe") {
			t.Errorf("html = %s", html)
		}
	}
	if n := len(placementCalls(h)); n != 1 {
		t.Errorf("%d placement selects over two renders, want 1", n)
	}
	if c := placementCalls(h)[0]; !slices.Contains(c.args, any("site")) {
		t.Errorf("scope arg = %v, want site", c.args[5])
	}
	// A db error leaves the block as it was.
	_ = featuredHost(t, "")
	out, _ := searchPage(sdk.PageContext{Path: "/", Query: map[string]string{}, Blocks: []sdk.Block{blk}})
	if out.Blocks[0].Content["lst"] != nil {
		t.Errorf("block filled on a db error")
	}
}
