package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const taxRowsJSON = `[{"country":"ES","region":"","class":"standard","rate_bp":2100,"shipping_taxed":true},
{"country":"ES","region":"","class":"reduced","rate_bp":1000,"shipping_taxed":true},
{"country":"ES","region":"","class":"zero","rate_bp":0,"shipping_taxed":true},
{"country":"ES","region":"CN","class":"standard","rate_bp":700,"shipping_taxed":false},
{"country":"xx","region":"","class":"standard","rate_bp":700,"shipping_taxed":false},
{"country":"FR","region":"","class":"standard","rate_bp":20000,"shipping_taxed":false}]`

func taxHost(t *testing.T, settings, rows string) *fakeHost {
	h := newFakeHost(t)
	h.settings = settings
	h.answer = func(c call) (string, error) {
		if c.sql == sqlTaxRates {
			return rows, nil
		}
		return "null", nil
	}
	return h
}

func TestAdminTaxGetGroupsRows(t *testing.T) {
	taxHost(t, `{"tax_mode":"table","prices_include_tax":false,"tax_id_collection":true}`, taxRowsJSON)
	code, m, _ := adminCall(t, "GET", "/admin/tax", "owner", 0, nil, "")
	if code != 200 || m["mode"] != "table" || m["virtual"] != false || m["tax_id_collection"] != true || m["prices_include_tax"] != false {
		t.Fatalf("GET: %d %v", code, m)
	}
	got, _ := json.Marshal(m["places"])
	want := `[{"country":"ES","region":"","standard":2100,"reduced":1000,"zero":0,"shipping_taxed":true},` +
		`{"country":"ES","region":"CN","standard":700,"reduced":0,"zero":0,"shipping_taxed":false}]`
	if !sameJSON(got, want) {
		t.Errorf("places = %s\nwant     %s", got, want)
	}
}

func TestAdminTaxGetVirtualRow(t *testing.T) {
	taxHost(t, `{"tax_mode":"table","shop_country":"DE","tax_rate_percent":19}`, `[]`)
	_, m, _ := adminCall(t, "GET", "/admin/tax", "owner", 0, nil, "")
	got, _ := json.Marshal(m["places"])
	if m["virtual"] != true || !sameJSON(got, `[{"country":"DE","region":"","standard":1900,"reduced":0,"zero":0,"shipping_taxed":true}]`) {
		t.Errorf("virtual = %v places = %s", m["virtual"], got)
	}
	// flat mode with an empty table shows nothing
	taxHost(t, `{"tax_rate_percent":19}`, `[]`)
	_, m, _ = adminCall(t, "GET", "/admin/tax", "owner", 0, nil, "")
	if m["virtual"] != false || string(mustJSON(m["places"])) != `[]` {
		t.Errorf("flat mode: %v", m)
	}
}

// sameJSON compares two JSON documents whatever their key order.
func sameJSON(a []byte, b string) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal([]byte(b), &y) == nil && reflect.DeepEqual(x, y)
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

func taxPost(t *testing.T, role, body string) (int, map[string]any) {
	t.Helper()
	code, m, _ := adminCall(t, "POST", "/admin/tax", role, 0, nil, body)
	return code, m
}

func TestAdminTaxPostReplacesTable(t *testing.T) {
	h := taxHost(t, `{}`, `[]`)
	code, m := taxPost(t, "owner", `{"places":[
{"country":"es","region":"ES-CN","standard":700,"reduced":300,"zero":500,"shipping_taxed":false},
{"country":"FR","region":"","standard":2000,"reduced":550,"zero":0,"shipping_taxed":true}]}`)
	if code != 200 || m["ok"] != true {
		t.Fatalf("POST: %d %v", code, m)
	}
	if len(h.calls) != 1 || h.calls[0].sql != replaceTaxSQL || len(h.calls[0].args) != 1 {
		t.Fatalf("calls = %+v", h.calls)
	}
	var rows []taxRow
	if err := json.Unmarshal([]byte(h.calls[0].args[0].(string)), &rows); err != nil || len(rows) != 6 {
		t.Fatalf("arg = %v, %v", h.calls[0].args[0], err)
	}
	want := []taxRow{{"ES", "CN", "standard", 700, false}, {"ES", "CN", "reduced", 300, false}, {"ES", "CN", "zero", 0, false},
		{"FR", "", "standard", 2000, true}, {"FR", "", "reduced", 550, true}, {"FR", "", "zero", 0, true}}
	if fmt.Sprint(rows) != fmt.Sprint(want) {
		t.Errorf("rows = %v\nwant   %v", rows, want)
	}
	assertGuardWords(t, replaceTaxSQL)
}

func TestAdminTaxPostRefusals(t *testing.T) {
	place := func(c, r string, bp int) string {
		return fmt.Sprintf(`{"country":%q,"region":%q,"standard":%d,"reduced":0,"zero":0,"shipping_taxed":true}`, c, r, bp)
	}
	var many []string
	for i := range 101 {
		many = append(many, place(string(rune('A'+i/26%26))+string(rune('A'+i%26)), "", 100))
	}
	for name, body := range map[string]string{
		"bad country": `{"places":[` + place("ESP", "", 100) + `]}`,
		"duplicate":   `{"places":[` + place("ES", "", 100) + `,` + place("ES", "", 200) + `]}`,
		"dup region":  `{"places":[` + place("ES", "CN", 100) + `,` + place("ES", "ES-CN", 200) + `]}`,
		"101 places":  `{"places":[` + strings.Join(many, ",") + `]}`,
		"rate high":   `{"places":[` + place("ES", "", 10001) + `]}`,
		"rate low":    `{"places":[` + place("ES", "", -1) + `]}`,
		"bad region":  `{"places":[` + place("ES", "toolong", 100) + `]}`,
	} {
		h := taxHost(t, `{}`, `[]`)
		if code, m := taxPost(t, "owner", body); code != 400 || m["ok"] != false || m["error"] == nil {
			t.Errorf("%s: %d %v", name, code, m)
		}
		if len(h.calls) != 0 {
			t.Errorf("%s: wrote to the database", name)
		}
	}
	taxHost(t, `{}`, `[]`)
	if code, _ := taxPost(t, "owner", `{"places":[],"extra":1}`); code != 400 {
		t.Errorf("unknown key: %d", code)
	}
}

func TestAdminTaxHundredPlacesFitBody(t *testing.T) {
	var places []string
	for i := range 100 {
		places = append(places, fmt.Sprintf(`{"country":"%c%c","region":"","standard":2000,"reduced":1000,"zero":0,"shipping_taxed":true}`,
			'A'+i/26, 'A'+i%26))
	}
	body := `{"places":[` + strings.Join(places, ",") + `]}`
	if len(body) > maxBodyBytes {
		t.Fatalf("100 places are %d bytes, cap %d", len(body), maxBodyBytes)
	}
	h := taxHost(t, `{}`, `[]`)
	if code, m := taxPost(t, "owner", body); code != 200 {
		t.Errorf("POST: %d %v", code, m)
	}
	if len(h.calls) != 1 {
		t.Errorf("calls = %d", len(h.calls))
	}
}

func TestAdminTaxOwnerOnly(t *testing.T) {
	h := taxHost(t, `{}`, `[]`)
	for _, role := range []string{"editor", "viewer"} {
		if code, _, _ := adminCall(t, "GET", "/admin/tax", role, 0, nil, ""); code != 403 {
			t.Errorf("%s GET: %d", role, code)
		}
		if code, _ := taxPost(t, role, `{"places":[]}`); code != 403 {
			t.Errorf("%s POST: %d", role, code)
		}
	}
	if len(h.calls) != 0 {
		t.Error("a refused request reached the database")
	}
}
