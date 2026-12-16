package main

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

const validExperience = `{"code":"tasting-menu","name":"Tasting menu","service_id":2,"area_id":null,"weekdays":[6,5,6],"times":["19:30","18:00"],"online":true}`

func TestSaveExperienceValidation(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"id":5}`, nil }
	if code, body := postKind(t, "experiences", validExperience); code != 200 || body["id"] != 5.0 {
		t.Fatalf("valid experience = %d %v", code, body)
	}
	c := h.calls[0]
	if !strings.HasPrefix(c.sql, "WITH r AS (INSERT INTO tb_experiences") {
		t.Errorf("sql = %.60q", c.sql)
	}
	want := []any{"tasting-menu", "Tasting menu", int64(2), (*int64)(nil), "[5,6]", `["18:00","19:30"]`, true}
	if !reflect.DeepEqual(c.args, want) {
		t.Errorf("args = %#v, want %#v", c.args, want)
	}
	assertGuardWords(t, c.sql)

	h.calls = nil
	if code, _ := postKind(t, "experiences", strings.Replace(validExperience, `{"code"`, `{"id":4,"code"`, 1)); code != 200 {
		t.Fatalf("update = %d", code)
	}
	if !strings.HasPrefix(h.calls[0].sql, "WITH r AS (UPDATE tb_experiences") {
		t.Errorf("update sql = %.60q", h.calls[0].sql)
	}
	assertGuardWords(t, h.calls[0].sql)

	h.calls = nil
	for name, tc := range map[string]struct{ from, to string }{
		"code upper":     {`"tasting-menu"`, `"Tasting"`},
		"code dash":      {`"tasting-menu"`, `"-tasting"`},
		"code long":      {`"tasting-menu"`, `"` + strings.Repeat("a", 41) + `"`},
		"code empty":     {`"tasting-menu"`, `""`},
		"name blank":     {`"Tasting menu"`, `" "`},
		"no service":     {`"service_id":2`, `"service_id":0`},
		"no times":       {`["19:30","18:00"]`, `[]`},
		"time 25:00":     {`"19:30"`, `"25:00"`},
		"time no zero":   {`"19:30"`, `"9:30"`},
		"duplicate time": {`"19:30"`, `"18:00"`},
		"25 times":       {`["19:30","18:00"]`, `["` + strings.Join(manyTimes(25), `","`) + `"]`},
		"no weekdays":    {`[6,5,6]`, `[]`},
		"weekday 8":      {`[6,5,6]`, `[8]`},
		"unknown key":    {`"online":true`, `"online":true,"price":5`},
	} {
		if code, _ := postKind(t, "experiences", strings.Replace(validExperience, tc.from, tc.to, 1)); code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d database calls for refused experiences", len(h.calls))
	}
}

func manyTimes(n int) []string {
	var out []string
	for i := range n {
		out = append(out, "00:"+string(rune('0'+i/10))+string(rune('0'+i%10)))
	}
	return out
}

// Editors keep the experiences form: only the rules are owner only.
func TestExperiencesOpenToEditors(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"id":1}`, nil }
	if code, _ := adminPost(t, "/admin/setup/{kind}", map[string]string{"kind": "experiences"}, asEditor, validExperience); code != http.StatusOK {
		t.Errorf("editor save = %d, want 200", code)
	}
}
