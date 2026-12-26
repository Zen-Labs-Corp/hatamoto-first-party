package main

import (
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func dependentProps() map[string]any {
	return map[string]any{"filters": []any{
		fm("key", "f1", "label", "Brand", "attr", "brand", "options", "auto"),
		fm("key", "f2", "label", "Series", "attr", "series", "options", "auto", "depends_on", "f1", "pending", "Pick a brand", "option_text", "{v}"),
	}}
}

func facetPageHost(t *testing.T, orphan string) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "EXISTS("):
			return orphan, nil
		case strings.Contains(c.sql, "jsonb_typeof(v)"):
			return `{"f1":[["Brand A",3,null],["Brand B",1,null]],"f2":[["S1",2,"Brand A"],["S2",1,"Brand B"]]}`, nil
		case strings.Contains(c.sql, "'total'"):
			return `{"total":0,"rows":[]}`, nil
		}
		return `{"h0":1,"h1":1}`, nil
	}
	return h
}

func renderFacetPage(t *testing.T, query map[string]string) (string, *fakeHost) {
	t.Helper()
	h := facetPageHost(t, `{"f2": false}`)
	out, err := searchPage(searchPageCtx(t, query, sdk.Block{ID: "s1", Type: sectionType, Content: dependentProps()}))
	if err != nil {
		t.Fatal(err)
	}
	return renderSection(t, "listing_search", out.Blocks[0].Content), h
}

func TestDependentFilterEnabledWithoutParent(t *testing.T) {
	html, h := renderFacetPage(t, nil)
	if !strings.Contains(html, `<select name="f2" data-pending="Pick a brand"><option value="">Any</option>`) || strings.Contains(html, "disabled") {
		t.Errorf("child not enabled with data-pending: %s", html)
	}
	for _, want := range []string{`<option value="S1" data-parent="Brand A">S1</option>`, `<option value="S2" data-parent="Brand B">S2</option>`} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(html, "<script") {
		t.Error("script in section")
	}
	if len(h.kvSets) != 2 || !strings.HasPrefix(h.kvSets[0], "facets_") {
		t.Errorf("kv sets = %v, want the facet list then the alert key", h.kvSets)
	}
}

func TestDependentFilterListsOnlyParentOptions(t *testing.T) {
	html, _ := renderFacetPage(t, map[string]string{"f1": "Brand A"})
	if strings.Contains(html, "disabled") || strings.Contains(html, `value="S2"`) || !strings.Contains(html, `<option value="S1" data-parent="Brand A">S1</option>`) {
		t.Errorf("html = %s", html)
	}
	if !strings.Contains(html, `<option value="Brand A" selected>Brand A (3)</option>`) {
		t.Errorf("parent not selected: %s", html)
	}
}

func TestDependentChildAloneFiltersInOneSubmit(t *testing.T) {
	html, h := renderFacetPage(t, map[string]string{"f2": "S1"})
	var page call
	for _, c := range h.calls {
		if strings.Contains(c.sql, "EXISTS(") {
			t.Errorf("orphan check ran without a parent: %s", c.sql)
		}
		if strings.Contains(c.sql, "'total'") {
			page = c
		}
	}
	if page.sql == "" || !strings.Contains(fmt.Sprint(page.args), "S1") {
		t.Errorf("page statement does not filter on S1: %v", page.args)
	}
	if !strings.Contains(html, `<option value="S1" data-parent="Brand A" selected>`) {
		t.Errorf("child not selected: %s", html)
	}
}

func TestDependentOrphanDroppedEverywhere(t *testing.T) {
	html, h := renderFacetPage(t, map[string]string{"f1": "Brand A", "f2": "S2"})
	var page call
	for _, c := range h.calls {
		if strings.Contains(c.sql, "'total'") {
			page = c
		}
	}
	if page.sql == "" || strings.Contains(fmt.Sprint(page.args), "S2") {
		t.Errorf("orphan reached the page statement: %v", page.args)
	}
	if strings.Contains(html, "f2=S2") || strings.Contains(html, `value="S2" selected`) {
		t.Errorf("orphan in html")
	}
}

func TestRealtySectionTakesNoNewHostCalls(t *testing.T) {
	h := searchHost(t, 30)
	p := searchPageCtx(t, map[string]string{"f1": "2"}, sdk.Block{ID: "s1", Type: sectionType, Content: searchFixtureProps(t)})
	if _, err := searchPage(p); err != nil {
		t.Fatal(err)
	}
	if len(h.calls) != 1 {
		t.Errorf("%d db calls, want 1", len(h.calls))
	}
	for _, k := range h.kvSets {
		if k != "hmac" { // the alert signing key is the only kv write a plain section makes
			t.Errorf("unexpected kv write %q", k)
		}
	}
}
