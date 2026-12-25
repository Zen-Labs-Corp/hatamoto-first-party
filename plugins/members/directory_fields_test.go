package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestNormaliseFields(t *testing.T) {
	f := func(key, kind, vis string, filter bool) directoryField {
		return directoryField{Key: key, Label: strings.ToUpper(key), Kind: kind, Visibility: vis, Filter: filter}
	}
	t.Run("third filter ignored", func(t *testing.T) {
		d := normaliseFields([]directoryField{f("a", "select", "public", true), f("b", "select", "public", true), f("c", "select", "public", true)})
		if d.F1 == nil || d.F1.Key != "a" || d.F2 == nil || d.F2.Key != "b" {
			t.Fatalf("slots %+v %+v", d.F1, d.F2)
		}
		if d.All[2].Filter || len(d.Problems) != 1 || d.Problems[0] != "A third filter field is ignored: C." {
			t.Errorf("problems %q, filter %v", d.Problems, d.All[2].Filter)
		}
	})
	t.Run("members filter ignored", func(t *testing.T) {
		d := normaliseFields([]directoryField{f("a", "select", "members", true), f("b", "select", "public", true)})
		if d.F1 == nil || d.F1.Key != "b" || d.F2 != nil || d.All[0].Filter || len(d.Problems) != 1 {
			t.Errorf("%+v %q", d.F1, d.Problems)
		}
	})
	t.Run("bad key, kind and duplicate", func(t *testing.T) {
		d := normaliseFields([]directoryField{f("Bad Key", "text", "", false), f("a", "nope", "", false), f("a", "text", "", false), f("a", "text", "", false)})
		if len(d.All) != 1 || d.All[0].Key != "a" || len(d.Problems) != 3 {
			t.Errorf("%+v %q", d.All, d.Problems)
		}
		if d.All[0].Visibility != "public" {
			t.Errorf("visibility %q, want public by default", d.All[0].Visibility)
		}
	})
	t.Run("seventeen entries", func(t *testing.T) {
		var in []directoryField
		for i := range 17 {
			in = append(in, f(fmt.Sprintf("k%d", i), "text", "public", false))
		}
		d := normaliseFields(in)
		if len(d.All) != 16 || len(d.Problems) != 1 {
			t.Errorf("%d fields, problems %q", len(d.All), d.Problems)
		}
	})
	t.Run("options only on selects, cleaned", func(t *testing.T) {
		sel := f("s", "select", "public", false)
		sel.Options = []string{" a ", "", "a", "b"}
		txt := f("t", "text", "public", false)
		txt.Options = []string{"x"}
		d := normaliseFields([]directoryField{sel, txt})
		if !slices.Equal(d.All[0].Options, []string{"a", "b"}) || d.All[1].Options != nil {
			t.Errorf("%+v", d.All)
		}
	})
	t.Run("empty", func(t *testing.T) {
		if d := normaliseFields(nil); len(d.All) != 0 || d.F1 != nil || len(d.Problems) != 0 {
			t.Errorf("%+v", d)
		}
	})
}

func TestDirectoryVisibleKeys(t *testing.T) {
	d := normaliseFields([]directoryField{
		{Key: "site", Kind: "url", Visibility: "public"},
		{Key: "mail", Kind: "email", Visibility: "public"},
		{Key: "tel", Kind: "phone", Visibility: "members"},
		{Key: "notes", Kind: "long_text", Visibility: "members"},
	})
	for _, c := range []struct {
		name               string
		current, anonymous bool
		want               []string
	}{
		{"anonymous", false, true, []string{"site"}},
		{"free sign-up", false, false, []string{"site", "mail"}},
		{"current member", true, false, []string{"site", "mail", "tel", "notes"}},
	} {
		if got := d.visibleKeys(c.current, c.anonymous); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestSuggestedFieldsAreValid(t *testing.T) {
	d := normaliseFields(suggestedFields)
	if len(d.All) != len(suggestedFields) || len(d.Problems) != 0 || d.F1.Key != "sector" || d.F2.Key != "region" {
		t.Errorf("%+v %q", d.All, d.Problems)
	}
}
