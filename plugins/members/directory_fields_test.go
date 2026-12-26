package main

import (
	"fmt"
	"net/url"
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

func TestNormaliseRegistrationFields(t *testing.T) {
	d := normaliseFields([]directoryField{
		{Key: "town", Kind: "text", Visibility: "public", Filter: true},
		{Key: "shirt", Kind: "select", Options: []string{"S", "M"}, Scope: "each_person", Visibility: "public", Filter: true},
		{Key: "allergy", Kind: "long_text", Scope: "each_person", Sensitive: true, OfficeOnly: true},
		{Key: "phone2", Kind: "phone", Scope: "payer"},
		{Key: "bad", Kind: "text", Scope: "team"},
		{Key: "flagged", Kind: "text", Sensitive: true, OfficeOnly: true},
		{Key: "region", Kind: "text", Visibility: "public", Filter: true},
	})
	keys := func(fs []directoryField) []string {
		var out []string
		for _, f := range fs {
			out = append(out, f.Key)
		}
		return out
	}
	if got := keys(d.listing()); !slices.Equal(got, []string{"town", "flagged", "region"}) {
		t.Errorf("listing %v", got)
	}
	if got := keys(d.registration("each_person")); !slices.Equal(got, []string{"shirt", "allergy"}) {
		t.Errorf("each_person %v", got)
	}
	if got := keys(d.registration("payer")); !slices.Equal(got, []string{"phone2"}) {
		t.Errorf("payer %v", got)
	}
	if len(d.registration("")) != 0 {
		t.Error("an empty scope is not a registration scope")
	}
	if len(d.All) != 6 || slices.Contains(keys(d.All), "bad") {
		t.Errorf("all %v", keys(d.All))
	}
	if d.F1 == nil || d.F1.Key != "town" || d.F2 == nil || d.F2.Key != "region" {
		t.Errorf("filter slots %+v %+v: scoped fields take none", d.F1, d.F2)
	}
	for _, f := range d.All {
		if f.Key == "flagged" && (f.Sensitive || f.OfficeOnly) {
			t.Error("flags kept on a listing field")
		}
		if f.Key == "allergy" && !(f.Sensitive && f.OfficeOnly) {
			t.Error("flags lost on a registration question")
		}
	}
	if len(d.Problems) != 3 {
		t.Errorf("problems %q", d.Problems)
	}
}

func TestDirectoryScopedFieldsNeverListed(t *testing.T) {
	const secret = "scoped-answer-4417"
	d := normaliseFields([]directoryField{
		{Key: "town", Kind: "text", Visibility: "public"},
		{Key: "shirt", Kind: "text", Scope: "each_person", Visibility: "public"},
		{Key: "contact", Kind: "text", Scope: "payer", Visibility: "public"},
	})
	if got := d.visibleKeys(true, false); !slices.Equal(got, []string{"town"}) {
		t.Errorf("visibleKeys %v", got)
	}
	for name, v := range map[string]dirViewer{"anonymous": {Anonymous: true}, "current": {MemberID: 3, Current: true}} {
		h := directoryHost(t, 1, `[]`)
		s := settings{DirectoryEnabled: true, DirectoryMode: "public"}
		var asked []string
		h.db[sqlDirectoryValues] = func(a []any) (string, int64, error) {
			asked = append(asked, fmt.Sprint(a[1]))
			return `[{"member_id":1,"key":"shirt","value":"` + secret + `"},{"member_id":1,"key":"contact","value":"` + secret + `"},{"member_id":1,"key":"town","value":"Leeds"}]`, 0, nil
		}
		h.db[sqlDirectoryProfile] = func([]any) (string, int64, error) {
			return `[{"member_id":1,"slug":"m-1","name":"Member 1","since":2020,"tier":"pro"}]`, 0, nil
		}
		list := directoryContent(dirQuery{}, v, d, s)
		profile := profileContent("m-1", v, d, s)
		seen := mustJSON(list) + mustJSON(profile) + renderSection(t, directoryType, list) + renderSection(t, profileType, profile)
		if strings.Contains(seen, secret) {
			t.Errorf("%s: a scoped answer reached the page", name)
		}
		if !strings.Contains(seen, "Leeds") {
			t.Errorf("%s: the listing field is missing", name)
		}
		for _, k := range asked {
			if strings.Contains(k, "shirt") || strings.Contains(k, "contact") {
				t.Errorf("%s: scoped keys requested: %s", name, k)
			}
		}
	}
	form := url.Values{"v_town": {"Leeds"}, "v_shirt": {"M"}}
	got, ok := listingValues(form, d)
	if !ok || len(got) != 1 || got[0].Key != "town" {
		t.Errorf("listing form values %+v %v", got, ok)
	}
}
