package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"text/template/parse"
)

// Core accepts a plugin template that defines or calls only "section-<file>"
// or "plugin/<plugin_ident>/...", where the identifier has underscores
// (backend/internal/render/pluginreg.go vet). A dash in the prefix gets every
// section of the plugin refused, so this walks each define and each call.
func TestTemplateNamesFollowCoreNamespace(t *testing.T) {
	files, err := filepath.Glob("sections/*.html")
	if err != nil || len(files) == 0 {
		t.Fatalf("no sections found: %v", err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		typ := strings.TrimSuffix(filepath.Base(file), ".html")
		trees, err := parse.Parse(file, string(raw), "", "", map[string]any{})
		if err != nil {
			// unknown funcs are fine here; re-parse without the func check
			tr := parse.New(file)
			tr.Mode = parse.SkipFuncCheck
			trees = map[string]*parse.Tree{}
			if _, err := tr.Parse(string(raw), "", "", trees); err != nil {
				t.Fatalf("%s: %v", file, err)
			}
		}
		okName := func(n string) bool {
			return n == "section-"+typ || strings.HasPrefix(n, "plugin/table_booking/")
		}
		for name, tree := range trees {
			if name != file && !okName(name) {
				t.Errorf("%s defines %q", file, name)
			}
			walkTemplates(tree.Root, func(n string) {
				if !okName(n) {
					t.Errorf("%s calls %q", file, n)
				}
			})
		}
	}
}

func walkTemplates(n parse.Node, f func(string)) {
	switch n := n.(type) {
	case *parse.ListNode:
		if n == nil {
			return
		}
		for _, c := range n.Nodes {
			walkTemplates(c, f)
		}
	case *parse.TemplateNode:
		f(n.Name)
	case *parse.IfNode:
		walkTemplates(n.List, f)
		walkTemplates(n.ElseList, f)
	case *parse.RangeNode:
		walkTemplates(n.List, f)
		walkTemplates(n.ElseList, f)
	case *parse.WithNode:
		walkTemplates(n.List, f)
		walkTemplates(n.ElseList, f)
	}
}
