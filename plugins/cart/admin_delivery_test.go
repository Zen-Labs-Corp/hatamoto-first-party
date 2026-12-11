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

func pickupBody(name string, active bool) string {
	b, _ := json.Marshal(map[string]any{"name": name, "address": "1 Test Street", "hours": "Mon-Fri 9-5",
		"instructions": "Ring the bell", "ready_text": "Bring your order number", "active": active})
	return string(b)
}

func pickupPost(t *testing.T, role, body string) (int, map[string]any) {
	t.Helper()
	code, m, _ := adminCall(t, "POST", "/admin/pickups", role, 0, nil, body)
	return code, m
}

func TestPickupsCapAndPositions(t *testing.T) {
	e := openPG(t)
	var ids []int64
	for i := 1; i <= 3; i++ {
		code, m := pickupPost(t, "owner", pickupBody(fmt.Sprint("Place ", i), true))
		if code != 200 {
			t.Fatalf("place %d: %d %v", i, code, m)
		}
		ids = append(ids, int64(m["id"].(float64)))
	}
	code, m := pickupPost(t, "owner", pickupBody("Place 4", true))
	if code != 409 || m["error"] != "At most 3 pickup places" {
		t.Errorf("4th place: %d %v", code, m)
	}
	pos := func(id int64) int64 { return count(t, e, `SELECT position FROM pickup_locations WHERE id = $1`, id) }
	if pos(ids[0]) != 1 || pos(ids[1]) != 2 || pos(ids[2]) != 3 {
		t.Errorf("positions %d %d %d", pos(ids[0]), pos(ids[1]), pos(ids[2]))
	}

	// deleting the second frees position 2 for the next new place
	if code, _ := pickupPost(t, "owner", fmt.Sprintf(`{"id":%d,"delete":true}`, ids[1])); code != 200 {
		t.Fatalf("delete: %d", code)
	}
	code, m = pickupPost(t, "owner", pickupBody("Replacement", true))
	if code != 200 || pos(int64(m["id"].(float64))) != 2 {
		t.Errorf("replacement: %d %v", code, m)
	}

	// an update keeps the position and can switch the place off
	b, _ := json.Marshal(map[string]any{"id": ids[2], "name": "Renamed", "active": false})
	if code, m := pickupPost(t, "owner", string(b)); code != 200 || pos(ids[2]) != 3 {
		t.Errorf("update: %d %v pos %d", code, m, pos(ids[2]))
	}
	if n := count(t, e, `SELECT count(*) FROM pickup_locations WHERE name = 'Renamed' AND NOT active`); n != 1 {
		t.Errorf("renamed rows: %d", n)
	}
	got, err := loadPickups()
	if err != nil || len(got) != 2 || got[0].Name != "Place 1" || got[1].Name != "Replacement" {
		t.Errorf("loadPickups = %+v, %v", got, err)
	}
	_, list, _ := adminCall(t, "GET", "/admin/pickups", "owner", 0, nil, "")
	if ps, _ := list["pickups"].([]any); len(ps) != 3 {
		t.Errorf("GET pickups lists %d, want all 3", len(ps))
	}
	b, _ = json.Marshal(map[string]any{"id": 987654, "name": "Nobody"})
	if code, _ := pickupPost(t, "owner", string(b)); code != 404 {
		t.Errorf("update of a missing place: %d", code)
	}
}

func TestPickupsRefusalsAndRoles(t *testing.T) {
	e := openPG(t)
	long := func(n int) string { return strings.Repeat("x", n) }
	for _, body := range []string{
		`{"name":""}`, `{"name":"` + long(81) + `"}`,
		`{"name":"A","address":"` + long(301) + `"}`, `{"name":"A","hours":"` + long(201) + `"}`,
		`{"name":"A","instructions":"` + long(501) + `"}`, `{"name":"A","ready_text":"` + long(121) + `"}`,
		`{"name":"A","position":2}`, `{`, `{"delete":true}`,
	} {
		if code, m := pickupPost(t, "owner", body); code != 400 {
			t.Errorf("%.60s: %d %v", body, code, m)
		}
	}
	if code, _ := pickupPost(t, "owner", `{"name":"A","instructions":"line one\nline two"}`); code != 200 {
		t.Error("multi-line instructions refused")
	}
	if n := count(t, e, `SELECT count(*) FROM pickup_locations WHERE instructions LIKE E'%\n%'`); n != 1 {
		t.Errorf("line break lost: %d", n)
	}
	for _, role := range []string{"editor", "viewer", ""} {
		if code, _ := pickupPost(t, role, pickupBody("A", true)); code != 403 {
			t.Errorf("POST as %q: %d", role, code)
		}
		if code, _, _ := adminCall(t, "GET", "/admin/pickups", role, 0, nil, ""); code != 403 {
			t.Errorf("GET as %q: %d", role, code)
		}
	}
	r := adminRequest("POST", "/admin/pickups", "editor")
	if servePickups(r).Status != 403 || servePickupsPost(r).Status != 403 {
		t.Error("a handler let an editor in")
	}
}

func TestPickupSQLGuard(t *testing.T) {
	for _, s := range []string{sqlAdminPickups, insertPickupSQL, updatePickupSQL, deletePickupSQL} {
		assertGuardWords(t, s)
	}
}

// A rate added after another was removed takes the first free key, not the
// one of its position.
func TestZonesNewRateTakesFirstFreeKey(t *testing.T) {
	openPG(t)
	code, m := zonePost(t, "owner", zoneBody(func(m map[string]any) {
		m["rates"] = []map[string]any{
			{"name": "Standard", "amount": 495, "days_min": 2, "days_max": 4},
			{"name": "Express", "amount": 995, "days_min": 1, "days_max": 2}}
	}))
	if code != 200 {
		t.Fatalf("save: %d %v", code, m)
	}
	id := int64(m["id"].(float64))
	// Standard (rate-1) is removed, Express keeps rate-2, a new rate is added.
	code, m = zonePost(t, "owner", zoneBody(func(m map[string]any) {
		m["id"] = id
		m["rates"] = []map[string]any{
			{"key": "rate-2", "name": "Express", "amount": 995, "days_min": 1, "days_max": 2},
			{"name": "Pickup point", "amount": 300, "days_min": 3, "days_max": 5}}
	}))
	if code != 200 {
		t.Fatalf("add after remove: %d %v", code, m)
	}
	zs, err := loadZones()
	if err != nil || len(zs) != 1 || len(zs[0].Rates) != 2 || zs[0].Rates[0].Key != "rate-2" || zs[0].Rates[1].Key != "rate-1" {
		t.Errorf("rates = %+v, %v", zs, err)
	}
}

// savedRates posts a zone to a fake host and returns the rates jsonb sent to the insert.
func savedRates(t *testing.T, body string) string {
	t.Helper()
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return "7", nil }
	if code, m := zonePost(t, "owner", body); code != 200 {
		t.Fatalf("save: %d %v", code, m)
	}
	for _, c := range h.calls {
		if c.sql == insertZoneSQL {
			return fmt.Sprint(c.args[2])
		}
	}
	t.Fatalf("no insert in %v", h.calls)
	return ""
}

func TestZonesOldRateKeepsItsJSON(t *testing.T) {
	for name, body := range map[string]string{
		"0.1 rate":      zoneBody(nil),
		"explicit flat": zoneBody(func(m map[string]any) { m["rates"] = []map[string]any{{"name": "Std", "amount": 100, "kind": "flat"}} }),
	} {
		raw := savedRates(t, body)
		for _, key := range []string{"kind", "bands", "postcodes", "min_order"} {
			if strings.Contains(raw, key) {
				t.Errorf("%s stores %q: %s", name, key, raw)
			}
		}
	}
}

func TestZonesRateKindRefusals(t *testing.T) {
	newFakeHost(t)
	rate := func(r map[string]any) func(m map[string]any) {
		r["name"] = "Rate"
		return func(m map[string]any) { m["rates"] = []map[string]any{r} }
	}
	band := func(from, to, price int) map[string]any {
		return map[string]any{"from": from, "to": to, "price": price}
	}
	nine := make([]map[string]any, 9)
	for i := range nine {
		nine[i] = band(i, i+1, 1)
	}
	nine[8]["to"] = 0
	pcs := make([]string, 201)
	for i := range pcs {
		pcs[i] = fmt.Sprintf("A%c%c%d", 'A'+i%26, 'A'+i/26%26, i/676)
	}
	for _, c := range []struct {
		name string
		mod  func(m map[string]any)
		want string
	}{
		{"9 bands", rate(map[string]any{"kind": "weight", "bands": nine}), "1 to 8 bands"},
		{"no bands", rate(map[string]any{"kind": "value"}), "1 to 8 bands"},
		{"first from", rate(map[string]any{"kind": "weight", "bands": []any{band(5, 0, 1)}}), "starts at 0"},
		{"gap", rate(map[string]any{"kind": "weight", "bands": []any{band(0, 10, 1), band(12, 0, 1)}}), "gaps or overlaps"},
		{"overlap", rate(map[string]any{"kind": "weight", "bands": []any{band(0, 10, 1), band(8, 0, 1)}}), "gaps or overlaps"},
		{"open middle", rate(map[string]any{"kind": "weight", "bands": []any{band(0, 0, 1), band(10, 0, 1)}}), "Only the last band"},
		{"closed last", rate(map[string]any{"kind": "weight", "bands": []any{band(0, 1000, 1), band(1000, 30000, 2)}}), "last band has no upper limit"},
		{"flat with bands", rate(map[string]any{"bands": []any{band(0, 0, 1)}}), "only for weight or order value"},
		{"unknown kind", rate(map[string]any{"kind": "volume"}), "choose flat, weight or order value"},
		{"201 postcodes", rate(map[string]any{"amount": 1, "postcodes": pcs}), "at most 200"},
		{"bad prefix", rate(map[string]any{"amount": 1, "postcodes": []string{"LS!"}}), "postcode prefix"},
		{"min order", rate(map[string]any{"amount": 1, "min_order": maxMoney + 1}), "minimum order"},
		{"negative min order", rate(map[string]any{"amount": 1, "min_order": -1}), "minimum order"},
	} {
		code, m := zonePost(t, "owner", zoneBody(c.mod))
		if msg, _ := m["error"].(string); code != 400 || !strings.Contains(msg, "Rate 1: ") || !strings.Contains(msg, c.want) {
			t.Errorf("%s: %d %v, want an error with %q", c.name, code, m, c.want)
		}
	}
	ok := rate(map[string]any{"kind": "weight", "bands": []any{band(0, 1000, 300), band(1000, 0, 600)}, "postcodes": []string{"ls1", " LS 2", "LS1"}, "min_order": 1500})
	raw := savedRates(t, zoneBody(ok))
	var rs []rateRow
	if err := json.Unmarshal([]byte(raw), &rs); err != nil {
		t.Fatal(err)
	}
	if len(rs) != 1 || rs[0].Kind != "weight" || len(rs[0].Bands) != 2 || strings.Join(rs[0].Postcodes, ",") != "LS1,LS2" || rs[0].MinOrder != 1500 {
		t.Errorf("stored rates = %s", raw)
	}
}
