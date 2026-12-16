package main

import (
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// kitFields is a field list shaped like the jobs kit's post-a-job form.
func kitFields() []any {
	f := func(attr, kind, label string, req bool, extra map[string]any) map[string]any {
		m := map[string]any{"attr": attr, "kind": kind, "label": label, "required": req}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	return []any{
		f("employment_type", "select", "Type", true, map[string]any{"options": []any{"full_time", map[string]any{"value": "part_time", "label": "Part time"}}}),
		f("summary", "text", "Summary", false, nil),
		f("body", "textarea", "Description", true, nil),
		f("salary_min", "number", "Salary from", true, map[string]any{"max": 1000000}),
		f("salary_currency", "select", "Currency", true, map[string]any{"options": []any{"GBP", "EUR"}}),
		f("start_date", "date", "Start", false, nil),
		f("apply_url", "url", "Apply link", false, nil),
		f("remote", "bool", "Remote", false, nil),
		f("remote_regions", "multi", "Regions", false, nil),
		f("tags", "multi", "Tags", false, map[string]any{"options": []any{"a", "b", "c"}}),
	}
}

func specBlock(content map[string]any) sdk.Block {
	return sdk.Block{Type: "listing_submit", Content: content}
}

func TestParsePostSpec(t *testing.T) {
	sp, ok := parsePostSpec(specBlock(map[string]any{"fields": kitFields(), "fixed": map[string]any{"status": "open"}, "signin_path": "/employers"}))
	if !ok || len(sp.Fields) != 10 || sp.Days != 30 || sp.DaysAttr != "valid_through" || sp.SigninPath != "/employers" || sp.Fixed["status"] != "open" {
		t.Fatalf("kit spec: %+v %v", sp, ok)
	}
	if sp.Fields[0].Options[0].Label != "full_time" || sp.Fields[0].Options[1].Label != "Part time" {
		t.Errorf("options: %+v", sp.Fields[0].Options)
	}
	if sp2, _ := parsePostSpec(specBlock(map[string]any{"fields": kitFields(), "days": 14.0})); sp2.Days != 14 || sp2.SigninPath != defaultSignin {
		t.Errorf("days/signin: %+v", sp2)
	}
	one := func(m map[string]any) []any { return []any{m} }
	many := make([]any, 25)
	for i := range many {
		many[i] = map[string]any{"attr": fmt.Sprintf("a%d", i), "kind": "text", "label": "L"}
	}
	for name, c := range map[string]map[string]any{
		"no fields":      {},
		"empty fields":   {"fields": []any{}},
		"name":           {"fields": one(map[string]any{"attr": "name", "kind": "text", "label": "L"})},
		"bad kind":       {"fields": one(map[string]any{"attr": "a", "kind": "color", "label": "L"})},
		"rule field":     {"fields": one(map[string]any{"attr": "status", "kind": "text", "label": "L"})},
		"valid_through":  {"fields": one(map[string]any{"attr": "valid_through", "kind": "date", "label": "L"})},
		"image":          {"fields": one(map[string]any{"attr": "logo", "kind": "text", "label": "L"})},
		"no label":       {"fields": one(map[string]any{"attr": "a", "kind": "text"})},
		"select no opts": {"fields": one(map[string]any{"attr": "a", "kind": "select", "label": "L"})},
		"bad attr":       {"fields": one(map[string]any{"attr": "A-b", "kind": "text", "label": "L"})},
		"25 fields":      {"fields": many},
		"duplicate":      {"fields": []any{map[string]any{"attr": "a", "kind": "text", "label": "L"}, map[string]any{"attr": "a", "kind": "text", "label": "M"}}},
		"fixed object":   {"fields": kitFields(), "fixed": map[string]any{"x": map[string]any{}}},
		"fixed name":     {"fields": kitFields(), "fixed": map[string]any{"name": "x"}},
		"fixed clash":    {"fields": kitFields(), "fixed": map[string]any{"summary": "x"}},
		"days_attr":      {"fields": kitFields(), "days_attr": "other"},
		"days 0":         {"fields": kitFields(), "days": 0.0},
		"signin path":    {"fields": kitFields(), "signin_path": "https://x.example"},
		"fields string":  {"fields": "x"},
	} {
		if _, ok := parsePostSpec(specBlock(c)); ok {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSpecCache(t *testing.T) {
	h := newFakeHost(t)
	_ = h
	sp, _ := parsePostSpec(specBlock(map[string]any{"fields": kitFields()}))
	hash := storeSpec(sp)
	if !specHashRe.MatchString(hash) || hash != specHash(sp) {
		t.Fatalf("hash %q", hash)
	}
	got, ok := loadSpec(hash)
	if !ok || !reflect.DeepEqual(specHash(got), hash) {
		t.Errorf("loadSpec: %v", ok)
	}
	if storeSpec(sp) != hash {
		t.Error("second store changed the hash")
	}
	if _, ok := loadSpec(strings.Repeat("0", 32)); ok {
		t.Error("miss accepted")
	}
	if _, ok := loadSpec("../x"); ok {
		t.Error("malformed hash accepted")
	}
}

func TestReadPostForm(t *testing.T) {
	sp, _ := parsePostSpec(specBlock(map[string]any{"fields": kitFields(), "fixed": map[string]any{"status": "open"}}))
	base := func() url.Values {
		return url.Values{"name": {"Senior designer"}, "f_employment_type": {"full_time"}, "f_body": {"a<b\n\nc"},
			"f_salary_min": {"50000"}, "f_salary_currency": {"GBP"}, "f_junk": {"x"}, "f_status": {"closed"}}
	}
	name, attrs, urls, msg, field := readPostForm(sp, base())
	if msg != "" || name != "Senior designer" || attrs["body"] != "<p>a&lt;b</p><p>c</p>" || attrs["salary_min"] != 50000.0 || attrs["status"] != "open" {
		t.Fatalf("ok form: %q %v %q %q", name, attrs, msg, field)
	}
	if _, has := attrs["junk"]; has || len(urls) != 0 {
		t.Errorf("unknown key kept: %v %v", attrs, urls)
	}
	with := func(k string, v ...string) url.Values {
		f := base()
		f[k] = v
		return f
	}
	for _, c := range []struct {
		label string
		form  url.Values
		msg   string
		field string
	}{
		{"missing name", with("name", ""), "field_missing", "name"},
		{"short name", with("name", "x"), "field_missing", "name"},
		{"required select", with("f_employment_type", ""), "field_missing", "Type"},
		{"bad select", with("f_employment_type", "other"), "field_invalid", "Type"},
		{"nan", with("f_salary_min", "NaN"), "field_invalid", "Salary from"},
		{"inf", with("f_salary_min", "+Inf"), "field_invalid", "Salary from"},
		{"over max", with("f_salary_min", "2000000"), "field_invalid", "Salary from"},
		{"bad date", with("f_start_date", "2026-13-40"), "field_invalid", "Start"},
		{"js url", with("f_apply_url", "javascript:alert(1)"), "field_invalid", "Apply link"},
		{"url space", with("f_apply_url", "https://a.example/x y"), "field_invalid", "Apply link"},
		{"bad multi opt", with("f_tags", "a", "z"), "field_invalid", "Tags"},
		{"long text", with("f_summary", strings.Repeat("x", 201)), "too_long", "Summary"},
		{"long textarea", with("f_body", strings.Repeat("x", 5001)), "too_long", "Description"},
	} {
		if _, _, _, msg, field := readPostForm(sp, c.form); msg != c.msg || field != c.field {
			t.Errorf("%s: %q/%q, want %q/%q", c.label, msg, field, c.msg, c.field)
		}
	}
	f := base()
	f["f_remote_regions"] = []string{"UK, EU,,"}
	f["f_tags"] = []string{"a", "c", "a"}
	f["f_remote"] = []string{"on"}
	f["f_apply_url"] = []string{"https://jobs.example/apply"}
	f["f_start_date"] = []string{"2027-01-05"}
	_, attrs, urls, msg, _ = readPostForm(sp, f)
	if msg != "" || !reflect.DeepEqual(attrs["remote_regions"], []string{"UK", "EU"}) || !reflect.DeepEqual(attrs["tags"], []string{"a", "c"}) ||
		attrs["remote"] != true || attrs["start_date"] != "2027-01-05" || !reflect.DeepEqual(urls, []string{"apply_url"}) {
		t.Errorf("optional values: %v %v %q", attrs, urls, msg)
	}
	if _, has := attrs["summary"]; has {
		t.Error("empty optional stored")
	}
	if got := richText("one\ntwo\n\n\n three "); got != "<p>one<br>two</p><p>three</p>" {
		t.Errorf("richText = %q", got)
	}
}
