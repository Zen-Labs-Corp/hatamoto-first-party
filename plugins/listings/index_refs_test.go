package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// refHost answers entities.get from nodes and counts the calls.
func refHost(t *testing.T, nodes map[string]refNode) *int {
	t.Helper()
	calls := new(int)
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnEntitiesGet {
			return fmt.Errorf("unexpected %s", fn)
		}
		*calls++
		id, _ := args.(map[string]any)["id"].(string)
		n, ok := nodes[id]
		if !ok {
			return &sdk.HostError{Code: sdk.ErrNotFound, Message: "gone"}
		}
		raw, _ := json.Marshal(n)
		return json.Unmarshal(raw, out)
	}
	return calls
}

func pub(id, name, parent string) refNode {
	return refNode{ID: id, Name: name, Status: "published", ParentID: parent}
}

func indexed(attrs map[string]any) (entryRow, entityDTO) {
	e := entityDTO{ID: "e1", SchemaSlug: "listing", Attributes: attrs}
	return rowFor(e, defaultSettings()), e
}

func TestRefIDs(t *testing.T) {
	many := make([]any, 20)
	for i := range many {
		many[i] = fmt.Sprintf("id%d", i)
	}
	tests := []struct {
		name string
		in   []any
		want []string
	}{
		{"string", []any{"a1"}, []string{"a1"}},
		{"array", []any{[]any{"a", "b"}}, []string{"a", "b"}},
		{"two attrs", []any{[]any{"c1", "c2"}, "a1"}, []string{"c1", "c2", "a1"}},
		{"repeats", []any{[]any{"a", "a"}, "a"}, []string{"a"}},
		{"junk", []any{[]any{"a b", 3.0, nil, "", "<x>", "ok"}, 7.0, nil}, []string{"ok"}},
		{"bad id", []any{strings.Repeat("x", 65)}, nil},
		{"trimmed", []any{" a "}, []string{"a"}},
		{"capped", []any{many}, func() []string {
			var s []string
			for i := 0; i < maxRefs; i++ {
				s = append(s, fmt.Sprintf("id%d", i))
			}
			return s
		}()},
	}
	for _, tc := range tests {
		if got := refIDs(tc.in...); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestRowForFillsRefsAndSummary(t *testing.T) {
	row, _ := indexed(map[string]any{"categories": []any{"c1", "c2"}, "area": "a3", "summary": "  Fresh\nbread  "})
	if !slices.Equal(row.Refs, []string{"c1", "c2", "a3"}) {
		t.Errorf("refs = %v", row.Refs)
	}
	if row.SearchText != "Fresh bread" {
		t.Errorf("search_text = %q", row.SearchText)
	}
	if row.AreaID == nil || *row.AreaID != "a3" {
		t.Errorf("area_id = %v", row.AreaID)
	}
	long, _ := indexed(map[string]any{"summary": strings.Repeat("é", 400)})
	if n := len([]rune(long.SearchText)); n != maxSummary {
		t.Errorf("summary kept %d runes", n)
	}
}

func TestWithRefsAncestors(t *testing.T) {
	refHost(t, map[string]refNode{
		"a3": pub("a3", "Three", "a2"), "a2": pub("a2", "Two", "a1"), "a1": pub("a1", "One", ""),
	})
	row, e := indexed(map[string]any{"area": "a3"})
	withRefs(&row, e, defaultSettings(), newResolver(hookRefCalls, time.Time{}))
	if !slices.Equal(row.Ancestors, []string{"a2", "a1"}) {
		t.Errorf("ancestors = %v", row.Ancestors)
	}
	if row.LD != nil {
		t.Errorf("ld = %+v", row.LD)
	}
}

func TestWithRefsAncestorsExcludeRefsAndRepeats(t *testing.T) {
	refHost(t, map[string]refNode{
		"c1": pub("c1", "One", "p"), "c2": pub("c2", "Two", "c1"), "p": pub("p", "Parent", ""),
	})
	row, e := indexed(map[string]any{"categories": []any{"c1", "c2"}})
	withRefs(&row, e, defaultSettings(), newResolver(hookRefCalls, time.Time{}))
	if !slices.Equal(row.Ancestors, []string{"p"}) {
		t.Errorf("ancestors = %v (c1 is a reference and p repeats)", row.Ancestors)
	}
}

func TestWithRefsCycleAndDepth(t *testing.T) {
	nodes := map[string]refNode{"x": pub("x", "X", "y"), "y": pub("y", "Y", "x")}
	refHost(t, nodes)
	row, e := indexed(map[string]any{"area": "x"})
	withRefs(&row, e, defaultSettings(), newResolver(hookRefCalls, time.Time{}))
	if !slices.Equal(row.Ancestors, []string{"y"}) {
		t.Errorf("cycle: ancestors = %v", row.Ancestors)
	}

	deep := map[string]refNode{}
	for i := 0; i < 20; i++ {
		deep[fmt.Sprintf("n%d", i)] = pub(fmt.Sprintf("n%d", i), "N", fmt.Sprintf("n%d", i+1))
	}
	refHost(t, deep)
	row, e = indexed(map[string]any{"area": "n0"})
	withRefs(&row, e, defaultSettings(), newResolver(unlimitedCalls, time.Time{}))
	if len(row.Ancestors) != maxAncestry {
		t.Errorf("depth: %d ancestors, want %d", len(row.Ancestors), maxAncestry)
	}
}

func TestWithRefsCallCap(t *testing.T) {
	deep := map[string]refNode{}
	for i := 0; i < 40; i++ {
		deep[fmt.Sprintf("n%d", i)] = pub(fmt.Sprintf("n%d", i), "N", fmt.Sprintf("n%d", i+1))
	}
	calls := refHost(t, deep)
	var refs []any
	for i := 0; i < 16; i++ {
		refs = append(refs, fmt.Sprintf("n%d", i*2))
	}
	row, e := indexed(map[string]any{"categories": refs})
	withRefs(&row, e, defaultSettings(), newResolver(hookRefCalls, time.Time{}))
	if *calls != hookRefCalls {
		t.Errorf("%d entities.get calls, want the cap %d", *calls, hookRefCalls)
	}
}

func TestWithRefsSearchTextAndType(t *testing.T) {
	c1 := pub("c1", "Bakery", "")
	c1.Attributes = map[string]any{"schema_type": "Bakery"}
	c2 := pub("c2", "Cafe", "")
	c3 := pub("c3", "Hidden", "")
	c3.Status = "draft"
	refHost(t, map[string]refNode{"c1": c1, "c2": c2, "c3": c3})
	row, e := indexed(map[string]any{"categories": []any{"c1", "c2", "c3"}, "summary": "Warm rolls"})
	withRefs(&row, e, defaultSettings(), newResolver(hookRefCalls, time.Time{}))
	if len(row.Refs) != 3 {
		t.Errorf("refs = %v: an unpublished category keeps its id", row.Refs)
	}
	if row.SearchText != "Warm rolls Bakery Cafe" {
		t.Errorf("search_text = %q", row.SearchText)
	}
	if row.LD == nil || row.LD.Type != "Bakery" {
		t.Errorf("ld = %+v", row.LD)
	}
}

func TestWithRefsKeepsHoursAndCapsText(t *testing.T) {
	c := pub("c1", strings.Repeat("n", 2000), "")
	c.Attributes = map[string]any{"schema_type": "Store"}
	refHost(t, map[string]refNode{"c1": c})
	row, e := indexed(map[string]any{"categories": "c1"})
	row.LD = &entryLD{Hours: []hoursRow{{Days: []string{"Monday"}, Opens: "09:00", Closes: "17:00"}}}
	withRefs(&row, e, defaultSettings(), newResolver(hookRefCalls, time.Time{}))
	if row.LD == nil || row.LD.Type != "Store" || len(row.LD.Hours) != 1 {
		t.Errorf("ld = %+v", row.LD)
	}
	if n := len([]rune(row.SearchText)); n != maxSearchText {
		t.Errorf("search_text has %d runes", n)
	}
}

func TestWithRefsIgnoresBadSchemaType(t *testing.T) {
	for _, bad := range []string{"plumber", "<x>", "A", "Has Space", ""} {
		c := pub("c1", "Cat", "")
		c.Attributes = map[string]any{"schema_type": bad}
		refHost(t, map[string]refNode{"c1": c})
		row, e := indexed(map[string]any{"categories": "c1"})
		withRefs(&row, e, defaultSettings(), newResolver(hookRefCalls, time.Time{}))
		if row.LD != nil {
			t.Errorf("type %q accepted: %+v", bad, row.LD)
		}
	}
}

func TestResolverMemoAndFailure(t *testing.T) {
	calls := refHost(t, map[string]refNode{"a": pub("a", "A", "")})
	r := newResolver(hookRefCalls, time.Time{})
	for i := 0; i < 3; i++ {
		r.get("a")
		r.get("gone")
	}
	if *calls != 2 {
		t.Errorf("%d calls, want 2 (memo keeps hits and misses)", *calls)
	}
	if r.get("gone") != nil || r.truncated() {
		t.Error("a missing entry is nil and is not a cut-off")
	}
}

func TestResolverDeadline(t *testing.T) {
	calls := refHost(t, map[string]refNode{"a": pub("a", "A", "")})
	r := newResolver(hookRefCalls, now().Add(-time.Second))
	if r.get("a") != nil || *calls != 0 || !r.truncated() {
		t.Errorf("past deadline: calls %d truncated %v", *calls, r.truncated())
	}
	r = newResolver(hookRefCalls, now().Add(time.Hour))
	if r.get("a") == nil || r.truncated() {
		t.Error("future deadline refused a read")
	}
}
