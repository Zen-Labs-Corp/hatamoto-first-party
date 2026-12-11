package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"text/template/parse"
)

// The host refuses a plugin's templates when ranges nest deeper than two,
// counting the templates they call (docs/PLUGIN_API.md, section packs), and
// then serves "unknown section type" with no boot fault. The host skips a
// range over the item it is already inside; this check counts every range,
// which is stricter and enough for these sections.
const maxRangeDepth = 2

func rangeDepth(n parse.Node, depth int, calls map[string]int, own *int) {
	switch n := n.(type) {
	case *parse.ListNode:
		if n == nil {
			return
		}
		*own = max(*own, depth)
		for _, c := range n.Nodes {
			rangeDepth(c, depth, calls, own)
		}
	case *parse.TemplateNode:
		calls[n.Name] = max(calls[n.Name], depth)
	case *parse.IfNode:
		rangeDepth(n.List, depth, calls, own)
		rangeDepth(n.ElseList, depth, calls, own)
	case *parse.WithNode:
		rangeDepth(n.List, depth, calls, own)
		rangeDepth(n.ElseList, depth, calls, own)
	case *parse.RangeNode:
		rangeDepth(n.List, depth+1, calls, own)
		rangeDepth(n.ElseList, depth, calls, own)
	}
}

func TestSectionsNestRangesTwoDeepAtMost(t *testing.T) {
	files, err := filepath.Glob("sections/*.html")
	if err != nil || len(files) == 0 {
		t.Fatalf("no sections found: %v", err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		trees := map[string]*parse.Tree{}
		tr := parse.New(file)
		tr.Mode = parse.SkipFuncCheck
		if _, err := tr.Parse(string(raw), "", "", trees); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		own := map[string]int{}
		calls := map[string]map[string]int{}
		for name, tree := range trees {
			calls[name] = map[string]int{}
			o := 0
			rangeDepth(tree.Root, 0, calls[name], &o)
			own[name] = o
		}
		var total func(name string, seen int) int
		total = func(name string, seen int) int {
			d := own[name]
			if seen > len(trees) {
				return d
			}
			for callee, at := range calls[name] {
				if _, ok := trees[callee]; ok {
					d = max(d, at+total(callee, seen+1))
				}
			}
			return d
		}
		for name := range trees {
			if !strings.HasPrefix(name, "section-") {
				continue
			}
			if d := total(name, 0); d > maxRangeDepth {
				t.Errorf("%s: %s nests ranges %d deep, the host allows %d", file, name, d, maxRangeDepth)
			}
		}
	}
}

func TestSectionBoardGroupsItemsUnderTheirSections(t *testing.T) {
	withBoard(t, fixtureBoard(euSettings()))
	out := markup(renderSection(t, "menu_board", nil))
	if n := strings.Count(out, `<div class="tb-sec">`); n != 3 {
		t.Errorf("%d section blocks, want 3 (two in lunch, one unnamed in dinner)", n)
	}
	if o, c := strings.Count(out, `<ul class="tb-items">`), strings.Count(out, `</ul>`); o != 3 || c != 3 {
		t.Errorf("%d lists opened, %d closed, want 3 each", o, c)
	}
	if n := strings.Count(out, `<li class="tb-item`); n != 4 {
		t.Errorf("%d items, want 4", n)
	}
	starters := strings.Index(out, `>Starters</h3>`)
	mains := strings.Index(out, `>Mains</h3>`)
	soup, stew := strings.Index(out, "Leek soup"), strings.Index(out, "Stew")
	if !(starters < soup && soup < mains && mains < stew) {
		t.Errorf("items are not under their sections: %d %d %d %d", starters, soup, mains, stew)
	}
}
