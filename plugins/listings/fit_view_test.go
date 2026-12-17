package main

import (
	"net/url"
	"testing"
)

func fitViewSpec(t *testing.T) searchSpec {
	t.Helper()
	return parseSpec(map[string]any{"filters": []any{
		map[string]any{"key": "type", "kind": "multi", "attr": "regions", "label": "Regions", "options": []any{"uk", "eu", "us"}},
		map[string]any{"key": "f5", "kind": "range_at_least", "attr": "lo", "attr_max": "hi", "label": "At least"},
		map[string]any{"key": "f6", "kind": "within_days", "label": "Posted", "options": []any{1.0, 7.0}},
	}}, defaultSettings())
}

func fitChoices(t *testing.T, val string) []map[string]any {
	t.Helper()
	spec := fitViewSpec(t)
	q := readQuery(map[string]string{"type": val}, spec, nil)
	return filterViews(spec, q, nil)[0]["options"].([]map[string]any)
}

func choiceList(o []map[string]any) [][3]any {
	var out [][3]any
	for _, c := range o {
		out = append(out, [3]any{c["v"], c["l"], c["sel"]})
	}
	return out
}

func TestFitViewMultiChoices(t *testing.T) {
	for name, tc := range map[string]struct {
		val  string
		want [][3]any
	}{
		"none": {"", [][3]any{{"uk", "Uk", false}, {"eu", "Eu", false}, {"us", "Us", false}}},
		"one":  {"eu", [][3]any{{"eu", "Eu", true}, {"uk,eu", "Eu + Uk", false}, {"eu,us", "Eu + Us", false}}},
		"two": {"uk,us", [][3]any{
			{"uk,us", "Uk, Us", true}, {"us", "Uk, Us \u2212 Uk", false}, {"uk,eu,us", "Uk, Us + Eu", false}, {"uk", "Uk, Us \u2212 Us", false}}},
	} {
		got := choiceList(fitChoices(t, tc.val))
		if len(got) != len(tc.want) {
			t.Errorf("%s: choices = %v, want %v", name, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("%s: choice %d = %v, want %v", name, i, got[i], tc.want[i])
			}
		}
	}
}

func TestFitViewKindsAndRoundTrip(t *testing.T) {
	spec := fitViewSpec(t)
	q := readQuery(map[string]string{"type": "uk,eu", "f5": "40000", "f6": "7"}, spec, nil)
	f := filterViews(spec, q, nil)
	if f[0]["kind_select"] != true || f[1]["kind_number"] != true || f[2]["kind_select"] != true {
		t.Errorf("kinds = %v", f)
	}
	href := hrefFor("/p", spec, q, "")
	u, err := url.Parse(href)
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Query().Get("type"); got != "uk,eu" {
		t.Errorf("href %q lost the comma list: %q", href, got)
	}
	back := readQuery(map[string]string{"type": u.Query().Get("type"), "f5": u.Query().Get("f5"), "f6": u.Query().Get("f6")}, spec, nil)
	if back.Vals["type"] != "uk,eu" || back.Vals["f5"] != "40000" || back.Vals["f6"] != "7" {
		t.Errorf("round trip = %v", back.Vals)
	}
}
