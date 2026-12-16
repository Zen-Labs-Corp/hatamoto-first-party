package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func searchFixtureProps(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile("testdata/search_page.json")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func searchHost(t *testing.T, total int) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "'total'") {
			return fmt.Sprintf(`{"total":%d,"rows":[{"id":"e1","name":"4 Orchard Row","status":"available","price_minor":42500000,"currency":"GBP","path":"/entries/orchard-row"}]}`, total), nil
		}
		return `{"h0":3,"h1":0,"h2":7}`, nil
	}
	h.entities = func(fn string, args map[string]any) (string, error) {
		return `{"items":[{"id":"a2","name":"Kingsbridge"},{"id":"a1","name":"Dartmouth"}]}`, nil
	}
	return h
}

func searchPageCtx(t *testing.T, query map[string]string, blocks ...sdk.Block) sdk.PageContext {
	return sdk.PageContext{Path: "/entries-page", Query: query, Blocks: blocks}
}

func TestSearchPageFillsBlock(t *testing.T) {
	h := searchHost(t, 30)
	intro := sdk.Block{ID: "intro", Type: "content", Content: map[string]any{"body": "x"}}
	s1 := sdk.Block{ID: "s1", Type: sectionType, Title: "Find", Content: searchFixtureProps(t)}
	p := searchPageCtx(t, map[string]string{"min": "200000", "max": "500000", "f1": "2", "sort": "price_asc", "page": "2", "area": "a1"}, intro, s1)
	out, err := searchPage(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.calls) != 1 || len(h.entityCalls) != 1 {
		t.Fatalf("%d db calls, %d entity calls, want 1 and 1", len(h.calls), len(h.entityCalls))
	}
	c := h.calls[0]
	got := fmt.Sprint(c.args)
	for _, want := range []string{"a1", "20000000", "50000000", "size", "12"} {
		if !strings.Contains(got, want) {
			t.Errorf("args lack %q: %v", want, c.args)
		}
	}
	if !strings.Contains(c.sql, "LIMIT $") || !strings.Contains(c.sql, "OFFSET $") {
		t.Error("limit and offset are not bound")
	}
	if n := c.args[len(c.args)-2]; n != 12 {
		t.Errorf("limit arg = %v", n)
	}
	if n := c.args[len(c.args)-1]; n != 12 {
		t.Errorf("offset arg = %v, want 12 (page 2)", n)
	}
	if len(out.Blocks) != 2 || out.Blocks[0].ID != "intro" || out.Blocks[0].Content["lst"] != nil {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	o := out.Blocks[1]
	if o.ID != "s1" || o.Title != "Find" || o.Content["per_page"] != 12.0 || o.Content["filters"] == nil {
		t.Errorf("props lost: %+v", o)
	}
	lst, _ := o.Content["lst"].(map[string]any)
	if lst == nil || lst["count_text"] != "30 entries" || lst["action"] != "/entries-page" {
		t.Fatalf("lst = %v", lst)
	}
	if s1.Content["lst"] != nil {
		t.Error("the input block was changed")
	}
	if _, err := json.Marshal(out); err != nil {
		t.Errorf("result does not encode: %v", err)
	}
}

func TestSearchPageIgnoresUnlistedArea(t *testing.T) {
	h := searchHost(t, 5)
	p := searchPageCtx(t, map[string]string{"area": "nope"}, sdk.Block{ID: "s1", Type: sectionType, Content: searchFixtureProps(t)})
	if _, err := searchPage(p); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(fmt.Sprint(h.calls[0].args), "nope") {
		t.Error("an unlisted area reached the statement")
	}
}

func TestSearchPageZeroResultsWidens(t *testing.T) {
	h := searchHost(t, 0)
	p := searchPageCtx(t, map[string]string{"min": "300000", "f1": "3", "type": "flat"}, sdk.Block{ID: "s1", Type: sectionType, Content: searchFixtureProps(t)})
	out, _ := searchPage(p)
	if len(h.calls) != 2 {
		t.Fatalf("%d db calls, want 2", len(h.calls))
	}
	lst := out.Blocks[0].Content["lst"].(map[string]any)
	hints := lst["hints"].([]map[string]any)
	// Active filters in order: min (h0=3), f1 (h1=0), type (h2=7).
	if len(hints) != 2 || hints[0]["text"] != "Kind: Any" || hints[1]["text"] != "Min price: Any" {
		t.Errorf("hints = %v", hints)
	}
	// No visitor filter: no widen statement.
	h2 := searchHost(t, 0)
	_, _ = searchPage(searchPageCtx(t, nil, sdk.Block{ID: "s1", Type: sectionType, Content: searchFixtureProps(t)}))
	if len(h2.calls) != 1 {
		t.Errorf("%d db calls without filters, want 1", len(h2.calls))
	}
}

func TestSearchPageFailsOpen(t *testing.T) {
	block := sdk.Block{ID: "s1", Type: sectionType, Content: searchFixtureProps(t)}
	same := func(t *testing.T, p, out sdk.PageContext) {
		t.Helper()
		a, _ := json.Marshal(p)
		b, _ := json.Marshal(out)
		if string(a) != string(b) {
			t.Errorf("page changed:\n%s\n%s", a, b)
		}
	}
	t.Run("db error", func(t *testing.T) {
		h := searchHost(t, 1)
		h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"} }
		p := searchPageCtx(t, nil, block)
		out, err := searchPage(p)
		if err != nil {
			t.Fatal(err)
		}
		same(t, p, out)
	})
	t.Run("panic", func(t *testing.T) {
		h := searchHost(t, 1)
		h.entities = func(string, map[string]any) (string, error) { panic("boom") }
		p := searchPageCtx(t, nil, block)
		out, err := searchPage(p)
		if err != nil {
			t.Fatal(err)
		}
		same(t, p, out)
	})
	t.Run("entities error", func(t *testing.T) {
		h := searchHost(t, 1)
		h.entities = func(string, map[string]any) (string, error) { return "", errors.New("x") }
		out, _ := searchPage(searchPageCtx(t, map[string]string{"area": "a1"}, block))
		if out.Blocks[0].Content["lst"] == nil || strings.Contains(fmt.Sprint(h.calls[0].args), "a1") {
			t.Error("a failed area read must still render, without the area filter")
		}
	})
	t.Run("bad path", func(t *testing.T) {
		h := searchHost(t, 1)
		for _, path := range []string{"//evil", "", "/a?b=1", "relative"} {
			p := searchPageCtx(t, nil, block)
			p.Path = path
			out, _ := searchPage(p)
			same(t, p, out)
		}
		if len(h.calls) != 0 {
			t.Error("host called for a bad path")
		}
	})
	t.Run("bad props", func(t *testing.T) {
		h := searchHost(t, 0)
		p := searchPageCtx(t, nil, sdk.Block{ID: "s1", Type: sectionType, Content: map[string]any{"filters": "x", "fixed": 3.0, "sort": []any{}}})
		out, _ := searchPage(p)
		if out.Blocks[0].Content["lst"] == nil || len(h.calls) != 1 {
			t.Error("bad props must still list entries")
		}
	})
}

func TestSearchPageWithoutSectionMakesNoHostCall(t *testing.T) {
	h := searchHost(t, 1)
	p := searchPageCtx(t, map[string]string{"q": "x"}, sdk.Block{ID: "a", Type: "content"}, sdk.Block{ID: "b", Type: sectionType, Hidden: true})
	out, err := searchPage(p)
	if err != nil || len(out.Blocks) != 2 || len(h.calls) != 0 || len(h.entityCalls) != 0 {
		t.Errorf("err %v blocks %d calls %d/%d", err, len(out.Blocks), len(h.calls), len(h.entityCalls))
	}
}

func TestSearchPageFillsTwoBlocksOnly(t *testing.T) {
	h := searchHost(t, 3)
	var blocks []sdk.Block
	for i := 0; i < 3; i++ {
		blocks = append(blocks, sdk.Block{ID: fmt.Sprint("s", i), Type: sectionType, Content: searchFixtureProps(t)})
	}
	out, _ := searchPage(searchPageCtx(t, nil, blocks...))
	if out.Blocks[0].Content["lst"] == nil || out.Blocks[1].Content["lst"] == nil || out.Blocks[2].Content["lst"] != nil {
		t.Error("want the first two blocks filled and the third left alone")
	}
	if len(h.calls) != 2 || len(h.entityCalls) != 1 {
		t.Errorf("%d db calls, %d entity calls, want 2 and 1", len(h.calls), len(h.entityCalls))
	}
}

func TestAreaOptionsStepDownOnResultCap(t *testing.T) {
	h := newFakeHost(t)
	var limits []any
	h.entities = func(fn string, a map[string]any) (string, error) {
		limits = append(limits, a["limit"])
		if a["limit"] != smallestPage {
			return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "result too large"}
		}
		return `{"items":[{"id":"a2","name":"Beta"},{"id":"a1","name":"Alpha"}]}`, nil
	}
	got := areaOptions("area")
	if len(got) != 2 || got[0].Label != "Alpha" {
		t.Errorf("options = %+v", got)
	}
	if len(limits) != 3 || limits[0] != maxAreaOptions || limits[1] != 50 {
		t.Errorf("limits tried = %v", limits)
	}
	h.entities = func(string, map[string]any) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable}
	}
	if got := areaOptions("area"); got != nil {
		t.Errorf("host error gave %+v", got)
	}
}

// mapPageCalls returns the db calls that touch lst_map_pages.
func mapPageCalls(h *fakeHost) []call {
	var out []call
	for _, c := range h.calls {
		if strings.Contains(c.sql, "lst_map_pages") {
			out = append(out, c)
		}
	}
	return out
}

func TestSearchPageTracksMapPages(t *testing.T) {
	h := searchHost(t, 3)
	m := sdk.Block{ID: "m1", Type: mapType, Content: map[string]any{"mode": "results"}}
	p := searchPageCtx(t, nil, m)
	p.Entity = &sdk.EntitySummary{ID: "p1"}
	out, err := searchPage(p)
	if err != nil {
		t.Fatal(err)
	}
	track := mapPageCalls(h)
	if len(track) != 1 || !strings.Contains(track[0].sql, "INSERT INTO lst_map_pages") || !strings.Contains(track[0].sql, "ON CONFLICT DO NOTHING") || track[0].args[0] != "p1" {
		t.Fatalf("calls = %+v", h.calls)
	}
	if len(out.Blocks) != 1 || out.Blocks[0].Content["lst"] != nil {
		t.Errorf("blocks = %+v", out.Blocks)
	}
}

func TestSearchPageDoesNotTrackHiddenOrEntitylessMaps(t *testing.T) {
	h := searchHost(t, 3)
	hidden := sdk.Block{ID: "m1", Type: mapType, Hidden: true}
	p := searchPageCtx(t, nil, hidden)
	p.Entity = &sdk.EntitySummary{ID: "p1"}
	_, _ = searchPage(p)
	_, _ = searchPage(searchPageCtx(t, nil, sdk.Block{ID: "m1", Type: mapType}))
	p.Entity = &sdk.EntitySummary{}
	p.Blocks = []sdk.Block{{ID: "m1", Type: mapType}}
	_, _ = searchPage(p)
	if c := mapPageCalls(h); len(c) != 0 {
		t.Errorf("calls = %+v", c)
	}
}

func TestSearchPageTrackingErrorIsIgnored(t *testing.T) {
	h := searchHost(t, 3)
	h.answer = func(call) (string, error) { return "", errTest }
	p := searchPageCtx(t, nil, sdk.Block{ID: "m1", Type: mapType})
	p.Entity = &sdk.EntitySummary{ID: "p1"}
	out, err := searchPage(p)
	if err != nil || len(out.Blocks) != 1 {
		t.Errorf("out %+v err %v", out, err)
	}
}

func alertOf(t *testing.T, out sdk.PageContext) map[string]any {
	t.Helper()
	lst, _ := out.Blocks[0].Content["lst"].(map[string]any)
	if lst == nil {
		t.Fatal("block not filled")
	}
	a, _ := lst["alert"].(map[string]any)
	return a
}

func TestSearchPageAlertFormIsSigned(t *testing.T) {
	h := searchHost(t, 30)
	p := searchPageCtx(t, map[string]string{"min": "200000", "area": "a1", "q": "orchard"}, sdk.Block{ID: "s1", Type: sectionType, Content: searchFixtureProps(t)})
	out, _ := searchPage(p)
	a := alertOf(t, out)
	if a == nil || a["action"] != "/p/listings/alerts" {
		t.Fatalf("alert = %v", a)
	}
	key, err := hmacSecret()
	if err != nil {
		t.Fatal(err)
	}
	raw, ok := verifyFilters(key, a["s"].(string))
	if !ok {
		t.Fatal("hidden field s does not verify")
	}
	var f alertFilters
	if err := json.Unmarshal(raw, &f); err != nil || f.Path != "/entries-page" || f.Q["q"] != "orchard" || f.Q["area"] != "a1" || f.Q["min"] != "200000" {
		t.Errorf("snapshot = %+v (%v)", f, err)
	}
	_ = h
}

func TestSearchPageAlertFormOmittedWithoutKey(t *testing.T) {
	h := searchHost(t, 3)
	orig := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnKVGet || fn == sdk.FnKVSet {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return orig(fn, args, out)
	}
	out, _ := searchPage(searchPageCtx(t, nil, sdk.Block{ID: "s1", Type: sectionType, Content: searchFixtureProps(t)}))
	if a := alertOf(t, out); a != nil {
		t.Errorf("alert = %v, want none", a)
	}
	_ = h
}

func TestSearchPageArchiveHasNoAlertForm(t *testing.T) {
	searchHost(t, 3)
	props := searchFixtureProps(t)
	props["fixed"] = map[string]any{"status": "sold"}
	out, _ := searchPage(searchPageCtx(t, nil, sdk.Block{ID: "s1", Type: sectionType, Content: props}))
	if a := alertOf(t, out); a != nil {
		t.Errorf("alert = %v, want none", a)
	}
}
