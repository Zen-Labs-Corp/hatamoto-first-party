package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const stockPage1 = `{"items":[
 {"id":"p-tea","schema_slug":"product","name":"Tea","status":"published","attributes":{"sku":"TEA","quantity_step":6,"max_per_order":10,
   "variants":[{"key":"small","label":"Small","sku":"TEA-S"},{"key":"large","label":"Large"},{"key":"bad key","label":"Bad"}]}},
 {"id":"p-draft","schema_slug":"product","name":"Draft mug","status":"draft","attributes":{}}
],"next_cursor":"c2"}`

const stockPage2 = `{"items":[
 {"id":"p-pot","schema_slug":"product","name":"Pot","status":"published","attributes":{"price":"12.00"}},
 {"id":"p-free","schema_slug":"product","name":"Free","status":"published","attributes":{}}
],"next_cursor":null}`

const stockCells = `{"stock":[
 {"p":"p-tea","v":"small","on_hand":10,"reserved":2,"tracked":true},
 {"p":"p-tea","v":"large","on_hand":3,"reserved":0,"tracked":true},
 {"p":"p-pot","v":"","on_hand":4,"reserved":4,"tracked":true},
 {"p":"p-free","v":"","on_hand":0,"reserved":0,"tracked":false},
 {"p":"gone","v":"","on_hand":1,"reserved":0,"tracked":true}],
 "carts":[{"p":"p-tea","v":"small","q":3},{"p":"p-tea","v":"small","q":2}]}`

func stockHost(t *testing.T, settings string) *fakeHost {
	h := newFakeHost(t)
	h.settings = settings
	h.list = func(a map[string]any) (string, error) {
		if a["cursor"] == "c2" {
			return stockPage2, nil
		}
		return stockPage1, nil
	}
	h.answer = func(c call) (string, error) { return stockCells, nil }
	return h
}

func stockRows(t *testing.T, body string) map[string]map[string]any {
	t.Helper()
	var m struct {
		Rows []map[string]any `json:"rows"`
	}
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]any{}
	for _, r := range m.Rows {
		out[r["product_id"].(string)+"/"+r["variant_key"].(string)] = r
	}
	return out
}

func TestStockGetRowsAndStates(t *testing.T) {
	h := stockHost(t, `{"low_stock_threshold":3}`)
	for _, role := range []string{"editor", "owner"} {
		h.calls, h.listArgs = nil, nil
		resp := serveAdmin(adminRequest("GET", "/admin/stock", role))
		if resp.Status != 200 {
			t.Fatalf("%s: status %d: %s", role, resp.Status, resp.Body)
		}
		rows := stockRows(t, resp.Body)
		if len(h.listArgs) != 2 || h.listArgs[1]["cursor"] != "c2" || h.listArgs[0]["cursor"] != nil || len(h.calls) != 1 {
			t.Errorf("%s: %d list calls, %d db calls, want 2 and 1 (list args %v)", role, len(h.listArgs), len(h.calls), h.listArgs)
		}
		want := map[string]string{
			"p-tea/small": "ok", "p-tea/large": "low", "p-pot/": "sold out", "p-free/": "untracked",
			"p-draft/": "sold out", "gone/": "low",
		}
		for k, state := range want {
			if r := rows[k]; r == nil || r["state"] != state {
				t.Errorf("%s: row %s = %v, want state %q", role, k, r, state)
			}
		}
		if _, bad := rows["p-tea/bad key"]; bad || len(rows) != len(want) {
			t.Errorf("%s: %d rows, want %d: %s", role, len(rows), len(want), resp.Body)
		}
		if r := rows["p-tea/small"]; r["in_carts"] != float64(5) || r["sku"] != "TEA-S" || r["reserved"] != float64(2) || r["on_hand"] != float64(10) {
			t.Errorf("%s: small row = %v", role, r)
		}
		if r := rows["p-tea/large"]; r["sku"] != "TEA" || r["rules_conflict"] != true {
			t.Errorf("%s: large row = %v (sku inherits, step 6 max 10 conflicts)", role, r)
		}
		if r := rows["p-pot/"]; r["rules_conflict"] != false {
			t.Errorf("%s: pot row = %v", role, r)
		}
		if r := rows["gone/"]; r["product"] != "(removed)" {
			t.Errorf("%s: orphan = %v", role, r)
		}
	}
	var last map[string]any
	_ = json.Unmarshal([]byte(serveAdmin(adminRequest("GET", "/admin/stock", "owner")).Body), &last)
	if last["low"] != float64(3) || last["threshold"] != float64(3) || last["hour"] != "08:00" || last["new_product_stock"] != "sold_out" {
		t.Errorf("summary = %v", last)
	}
	// the draft product sorts after the first two rows of the listing and the orphan is last
	var ordered struct {
		Rows []struct {
			ProductID string `json:"product_id"`
		} `json:"rows"`
	}
	_ = json.Unmarshal([]byte(serveAdmin(adminRequest("GET", "/admin/stock", "owner")).Body), &ordered)
	if n := len(ordered.Rows); n == 0 || ordered.Rows[n-1].ProductID != "gone" {
		t.Errorf("orphan is not last: %+v", ordered.Rows)
	}
}

func TestStockGetNewProductsUntracked(t *testing.T) {
	stockHost(t, `{"new_product_stock":"untracked"}`)
	resp := serveAdmin(adminRequest("GET", "/admin/stock", "owner"))
	r := stockRows(t, resp.Body)["p-draft/"]
	if r["state"] != "unset" || r["tracked"] != false || r["on_hand"] != nil {
		t.Errorf("row without stock = %v", r)
	}
}

func TestStockGetListFailure(t *testing.T) {
	h := stockHost(t, `{}`)
	h.list = func(map[string]any) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "too large"}
	}
	resp := serveAdmin(adminRequest("GET", "/admin/stock", "owner"))
	if resp.Status != 503 || strings.Contains(resp.Body, "too large") {
		t.Errorf("status %d body %s", resp.Status, resp.Body)
	}
}

func TestStockSQLGuard(t *testing.T) { assertGuardWords(t, sqlAdminStock) }

func TestStockGetPostgres(t *testing.T) {
	e := openPG(t)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnEntitiesList {
			return json.Unmarshal([]byte(stockPage2), out)
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	seed(t, e, `INSERT INTO stock (product_id, variant_key, on_hand, reserved, tracked, updated_at) VALUES ('p-pot', '', 5, 1, true, now())`)
	seed(t, e, `INSERT INTO carts (id, created_at, updated_at) VALUES (repeat('a', 32), now(), '2027-01-01T11:00:00Z'), (repeat('b', 32), now(), '2026-10-01T00:00:00Z')`)
	seed(t, e, `INSERT INTO cart_lines (cart_id, product_id, variant_key, qty, price_seen, added_at) VALUES (repeat('a', 32), 'p-pot', '', 2, 100, now()), (repeat('b', 32), 'p-pot', '', 7, 100, now())`)
	resp := serveAdmin(adminRequest("GET", "/admin/stock", "owner"))
	r := stockRows(t, resp.Body)["p-pot/"]
	if resp.Status != 200 || r["on_hand"] != float64(5) || r["in_carts"] != float64(2) {
		t.Errorf("status %d row %v body %s", resp.Status, r, resp.Body)
	}
}
