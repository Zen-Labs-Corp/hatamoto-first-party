package main

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const validRule = `{"name":"Weekend deposit","priority":10,"party_min":4,"party_max":null,"service_id":null,"weekdays":[6,5,5],
"first_day":"2027-01-01","last_day":"2027-12-31","kind":"deposit","per_guest_cents":1500,"cancel_hours":48,"online":true}`

func TestSaveRuleValidation(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"id":3}`, nil }
	if code, body := postKind(t, "rules", validRule); code != 200 || body["id"] != 3.0 {
		t.Fatalf("valid rule = %d %v", code, body)
	}
	c := h.calls[0]
	if !strings.HasPrefix(c.sql, "WITH r AS (INSERT INTO tb_payment_rules") {
		t.Errorf("sql = %.60q", c.sql)
	}
	want := []any{"Weekend deposit", 10, 4, (*int)(nil), (*int64)(nil), "[5,6]", "2027-01-01", "2027-12-31", "deposit", int64(1500), ptr(48), true}
	if !reflect.DeepEqual(c.args, want) {
		t.Errorf("args = %#v, want %#v", c.args, want)
	}
	assertGuardWords(t, c.sql)

	h.calls = nil
	if code, _ := postKind(t, "rules", strings.Replace(validRule, `{"name"`, `{"id":9,"name"`, 1)); code != 200 {
		t.Fatalf("update = %d", code)
	}
	if !strings.HasPrefix(h.calls[0].sql, "WITH r AS (UPDATE tb_payment_rules") || h.calls[0].args[0] != int64(9) {
		t.Errorf("update call = %.60q %v", h.calls[0].sql, h.calls[0].args[:1])
	}
	assertGuardWords(t, h.calls[0].sql)

	h.calls = nil
	for name, tc := range map[string]struct{ from, to string }{
		"kind":          {`"deposit"`, `"fee"`},
		"empty kind":    {`"kind":"deposit"`, `"kind":""`},
		"amount zero":   {`"per_guest_cents":1500`, `"per_guest_cents":0`},
		"amount huge":   {`"per_guest_cents":1500`, `"per_guest_cents":100000000`},
		"party max low": {`"party_max":null`, `"party_max":3`},
		"party min 0":   {`"party_min":4`, `"party_min":0`},
		"day order":     {`"last_day":"2027-12-31"`, `"last_day":"2026-12-31"`},
		"bad day":       {`"first_day":"2027-01-01"`, `"first_day":"01/01/2027"`},
		"weekday 8":     {`[6,5,5]`, `[6,8]`},
		"weekday 0":     {`[6,5,5]`, `[0]`},
		"name blank":    {`"Weekend deposit"`, `"  "`},
		"priority":      {`"priority":10`, `"priority":1000`},
		"cancel hours":  {`"cancel_hours":48`, `"cancel_hours":721`},
		"service id":    {`"service_id":null`, `"service_id":0`},
		"unknown key":   {`"online":true`, `"online":true,"price":5`},
		"not an object": {validRule, `[1]`},
	} {
		if code, _ := postKind(t, "rules", strings.Replace(validRule, tc.from, tc.to, 1)); code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d database calls for refused rules", len(h.calls))
	}
}

// An empty weekday list is every day and an empty day string is no date.
func TestSaveRuleOpenEnded(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"id":1}`, nil }
	body := strings.NewReplacer(`[6,5,5]`, `[]`, `"2027-01-01"`, `""`, `"2027-12-31"`, `null`).Replace(validRule)
	if code, resp := postKind(t, "rules", body); code != 200 {
		t.Fatalf("open rule = %d %v", code, resp)
	}
	a := h.calls[0].args
	if a[5] != "[]" || a[6] != nil || a[7] != nil {
		t.Errorf("args = %#v", a)
	}
}

func TestRulesSaveOwnerOnly(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"id":1,"deleted":true}`, nil }
	if code, _ := adminPost(t, "/admin/setup/{kind}", map[string]string{"kind": "rules"}, asEditor, validRule); code != http.StatusForbidden {
		t.Errorf("editor save = %d, want 403", code)
	}
	if code, _ := adminPost(t, "/admin/setup/{kind}/{id}/delete", map[string]string{"kind": "rules", "id": "1"}, asEditor, ""); code != http.StatusForbidden {
		t.Errorf("editor delete = %d, want 403", code)
	}
	if len(h.calls) != 0 {
		t.Fatalf("%d database calls for an editor", len(h.calls))
	}
	h.answer = func(call) (string, error) { return `[]`, nil }
	code, _ := adminRequestKind(t, "GET", "rules", asEditor)
	if code != http.StatusOK {
		t.Errorf("editor list = %d, want 200", code)
	}
	h.answer = func(call) (string, error) { return `{"id":1,"deleted":true}`, nil }
	if code, _ := adminPost(t, "/admin/setup/{kind}", map[string]string{"kind": "rules"}, asOwner, validRule); code != http.StatusOK {
		t.Errorf("owner save = %d, want 200", code)
	}
	if code, _ := adminPost(t, "/admin/setup/{kind}/{id}/delete", map[string]string{"kind": "rules", "id": "1"}, asOwner, ""); code != http.StatusOK {
		t.Errorf("owner delete = %d, want 200", code)
	}
	// Other kinds stay open to editors.
	if code, _ := adminPost(t, "/admin/setup/{kind}", map[string]string{"kind": "areas"}, asEditor, `{"name":"Inside","code":"inside"}`); code != http.StatusOK {
		t.Errorf("editor area save = %d, want 200", code)
	}
}

func TestRuleListSQLPassesGuard(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `[]`, nil }
	for _, kind := range []string{"rules", "experiences"} {
		adminRequestKind(t, "GET", kind, asOwner)
	}
	if len(h.calls) != 2 {
		t.Fatalf("%d list calls", len(h.calls))
	}
	for _, c := range h.calls {
		assertGuardWords(t, c.sql)
	}
}

// adminRequestKind lists one setup kind through the plugin.
func adminRequestKind(t *testing.T, method, kind string, user *sdk.HTTPUser) (int, map[string]any) {
	t.Helper()
	return adminRequest(t, sdk.HTTPRequest{Method: method, Path: "/admin/setup/" + kind, Pattern: "/admin/setup/{kind}", PathValues: map[string]string{"kind": kind}, User: user})
}
