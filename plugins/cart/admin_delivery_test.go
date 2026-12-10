package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
)

func zoneBody(mod func(m map[string]any)) string {
	m := map[string]any{
		"name": "United Kingdom", "countries": []string{"GB"}, "position": 1, "active": true,
		"rates": []map[string]any{{"name": "Standard", "amount": 495, "free_over": 5000, "days_min": 2, "days_max": 4}},
		"regions": []map[string]string{
			{"kind": "subdivision", "code": "GB-EDH", "mode": "exclude"}, {"kind": "subdivision", "code": "gb-abd", "mode": "exclude"},
			{"kind": "postcode", "code": "ze 1", "mode": "exclude"}},
	}
	if mod != nil {
		mod(m)
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func zonePost(t *testing.T, role, body string) (int, map[string]any) {
	t.Helper()
	code, m, _ := adminCall(t, "POST", "/admin/zones", role, 0, nil, body)
	return code, m
}

func TestZonesSaveAndReadBack(t *testing.T) {
	e := openPG(t)
	code, m := zonePost(t, "owner", zoneBody(nil))
	if code != 200 || m["id"] == nil {
		t.Fatalf("save: %d %v", code, m)
	}
	id := int64(m["id"].(float64))
	zs, err := loadZones()
	if err != nil || len(zs) != 1 {
		t.Fatalf("loadZones = %v, %v", zs, err)
	}
	z := zs[0]
	want := []cartmath.Region{
		{Kind: "subdivision", Code: "GB-EDH", Mode: "exclude"}, {Kind: "subdivision", Code: "GB-ABD", Mode: "exclude"},
		{Kind: "postcode", Code: "ZE1", Mode: "exclude"}}
	if z.ID != id || z.Name != "United Kingdom" || len(z.Rates) != 1 || z.Rates[0].Key != "rate-1" || z.Rates[0].FreeOver != 5000 ||
		fmt.Sprint(z.Regions) != fmt.Sprint(want) || fmt.Sprint(z.Countries) != "[GB]" {
		t.Errorf("zone = %+v", z)
	}

	// the screen lists inactive zones; the shop does not
	code, m = zonePost(t, "owner", zoneBody(func(m map[string]any) {
		m["id"], m["name"], m["active"] = id, "Home", false
	}))
	if code != 200 {
		t.Fatalf("update: %d %v", code, m)
	}
	if zs, _ := loadZones(); len(zs) != 0 {
		t.Errorf("inactive zone is served: %v", zs)
	}
	_, got, _ := adminCall(t, "GET", "/admin/zones", "owner", 0, nil, "")
	list, _ := got["zones"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["name"] != "Home" {
		t.Errorf("GET zones = %v", got)
	}
	if code, _ := zonePost(t, "owner", zoneBody(func(m map[string]any) { m["id"] = id + 99 })); code != 404 {
		t.Errorf("update of a missing zone: %d", code)
	}

	code, _ = zonePost(t, "owner", fmt.Sprintf(`{"id":%d,"delete":true}`, id))
	if n := count(t, e, `SELECT count(*) FROM zones`); code != 200 || n != 0 {
		t.Errorf("delete: %d, %d zones left", code, n)
	}
	if code, _ := zonePost(t, "owner", fmt.Sprintf(`{"id":%d,"delete":true}`, id)); code != 404 {
		t.Errorf("second delete: %d", code)
	}
}

func TestZonesRefusals(t *testing.T) {
	e := openPG(t)
	regions := func(rs ...map[string]string) func(m map[string]any) {
		return func(m map[string]any) { m["regions"] = rs }
	}
	many := make([]map[string]string, 51)
	for i := range many {
		many[i] = map[string]string{"kind": "postcode", "code": "AB" + fmt.Sprint(i%10), "mode": "include"}
	}
	rates := make([]map[string]any, 6)
	for i := range rates {
		rates[i] = map[string]any{"name": "Rate", "amount": 1}
	}
	for _, c := range []struct {
		name string
		mod  func(m map[string]any)
		want string
	}{
		{"51 regions", regions(many...), "at most 50 region rules"},
		{"long subdivision", regions(map[string]string{"kind": "subdivision", "code": "GB-ZZZZ", "mode": "include"}), "GB-ZZZZ"},
		{"other country", regions(map[string]string{"kind": "subdivision", "code": "US-CA", "mode": "include"}), "US-CA is not in GB"},
		{"empty postcode", regions(map[string]string{"kind": "postcode", "code": "", "mode": "include"}), "postcode is 1 to 10"},
		{"long postcode", regions(map[string]string{"kind": "postcode", "code": "12345678901", "mode": "include"}), "postcode is 1 to 10"},
		{"mode", regions(map[string]string{"kind": "postcode", "code": "AB1", "mode": "maybe"}), "include or exclude"},
		{"kind", regions(map[string]string{"kind": "city", "code": "AB1", "mode": "include"}), "state or postcode"},
		{"6 rates", func(m map[string]any) { m["rates"] = rates }, "1 to 5 delivery rates"},
		{"no rates", func(m map[string]any) { m["rates"] = []any{} }, "1 to 5 delivery rates"},
		{"no countries", func(m map[string]any) { m["countries"] = []string{} }, "1 to 50 countries"},
		{"bad country", func(m map[string]any) { m["countries"] = []string{"GBR"} }, "two-letter"},
		{"duplicate country", func(m map[string]any) { m["countries"] = []string{"GB", "GB"}; m["regions"] = []any{} }, "GB is listed twice"},
		{"blank name", func(m map[string]any) { m["name"] = "  " }, "zone name"},
		{"days", func(m map[string]any) {
			m["rates"] = []map[string]any{{"name": "Fast", "amount": 1, "days_min": 5, "days_max": 2}}
		}, "delivery days"},
		{"negative price", func(m map[string]any) { m["rates"] = []map[string]any{{"name": "Fast", "amount": -1}} }, "price"},
	} {
		code, m := zonePost(t, "owner", zoneBody(c.mod))
		if msg, _ := m["error"].(string); code != 400 || !strings.Contains(msg, c.want) {
			t.Errorf("%s: %d %v, want an error with %q", c.name, code, m, c.want)
		}
	}
	// two countries with a state rule: one error per extra country, naming it
	code, m := zonePost(t, "owner", zoneBody(func(m map[string]any) { m["countries"] = []string{"GB", "IE"} }))
	errs, _ := m["errors"].([]any)
	if code != 400 || len(errs) != 1 || !strings.Contains(errs[0].(string), "move IE to its own zone") {
		t.Errorf("GB+IE: %d %v", code, m)
	}
	// without a state rule two countries are fine
	if code, m := zonePost(t, "owner", zoneBody(func(m map[string]any) {
		m["countries"] = []string{"GB", "IE"}
		m["regions"] = []map[string]string{{"kind": "postcode", "code": "BT", "mode": "exclude"}}
	})); code != 200 {
		t.Errorf("GB+IE postcode: %d %v", code, m)
	}
	for _, body := range []string{`{`, `{"name":"x","bogus":1}`, `{"delete":true}`, `{"id":-1}`} {
		if code, _ := zonePost(t, "owner", body); code != 400 {
			t.Errorf("%s: %d", body, code)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM zones`); n != 1 {
		t.Errorf("%d zones stored, want only the valid GB+IE one", n)
	}
}

func TestZonesCapAndRoles(t *testing.T) {
	e := openPG(t)
	for i := 0; i < maxZones; i++ {
		if code, m := zonePost(t, "owner", zoneBody(func(m map[string]any) { m["name"] = fmt.Sprint("Zone ", i) })); code != 200 {
			t.Fatalf("zone %d: %d %v", i, code, m)
		}
	}
	code, m := zonePost(t, "owner", zoneBody(nil))
	if code != 409 || m["error"] != "At most 10 zones" {
		t.Errorf("11th zone: %d %v", code, m)
	}
	if n := count(t, e, `SELECT count(*) FROM zones`); n != 10 {
		t.Errorf("%d zones", n)
	}
	for _, role := range []string{"editor", "viewer", ""} {
		if code, _ := zonePost(t, role, zoneBody(nil)); code != 403 {
			t.Errorf("POST as %q: %d", role, code)
		}
		if code, _, _ := adminCall(t, "GET", "/admin/zones", role, 0, nil, ""); code != 403 {
			t.Errorf("GET as %q: %d", role, code)
		}
	}
	// the handlers check the role themselves, whatever the table did
	r := adminRequest("POST", "/admin/zones", "editor")
	if serveZones(r).Status != 403 || serveZonesPost(r).Status != 403 {
		t.Error("a handler let an editor in")
	}
}

func TestZoneSQLGuard(t *testing.T) {
	for _, s := range []string{sqlAdminZones, insertZoneSQL, updateZoneSQL, deleteZoneSQL} {
		assertGuardWords(t, s)
	}
}
