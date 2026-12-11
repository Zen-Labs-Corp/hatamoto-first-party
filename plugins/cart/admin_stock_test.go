package main

import (
	"encoding/json"
	"fmt"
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
	h.answer = func(c call) (string, error) {
		if c.sql == sqlZones {
			return `[]`, nil
		}
		return stockCells, nil
	}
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
		if len(h.listArgs) != 2 || h.listArgs[1]["cursor"] != "c2" || h.listArgs[0]["cursor"] != nil || len(h.calls) != 2 {
			t.Errorf("%s: %d list calls, %d db calls, want 2 and 2 (list args %v)", role, len(h.listArgs), len(h.calls), h.listArgs)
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
		if r := rows["p-tea/small"]; r["in_carts"] != float64(7) || r["sku"] != "TEA-S" || r["reserved"] != float64(2) || r["on_hand"] != float64(10) {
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
	// A cart in checkout is counted by reserved (1), not again by its lines (4).
	seed(t, e, `INSERT INTO carts (id, created_at, updated_at) VALUES (repeat('c', 32), now(), '2027-01-01T11:00:00Z')`)
	seed(t, e, `INSERT INTO cart_lines (cart_id, product_id, variant_key, qty, price_seen, added_at) VALUES (repeat('c', 32), 'p-pot', '', 4, 100, now())`)
	seed(t, e, `INSERT INTO orders (token, cart_id, status, hold_state, hold_until, method, currency, items_total, shipping_total, total, created_at, updated_at)
  VALUES (repeat('c', 32), repeat('c', 32), 'pending', 'held', now() + interval '30 minutes', 'delivery', 'GBP', 100, 0, 100, now(), now())`)
	resp := serveAdmin(adminRequest("GET", "/admin/stock", "owner"))
	r := stockRows(t, resp.Body)["p-pot/"]
	if resp.Status != 200 || r["on_hand"] != float64(5) || r["in_carts"] != float64(3) {
		t.Errorf("status %d row %v body %s", resp.Status, r, resp.Body)
	}
}

func stockPost(t *testing.T, role, body string) (int, map[string]any) {
	t.Helper()
	code, m, _ := adminCall(t, "POST", "/admin/stock", role, 0, nil, body)
	return code, m
}

func stockDB(t *testing.T, e *pgEnvT, p, v string) (onHand, reserved int64, tracked bool) {
	t.Helper()
	onHand = count(t, e, `SELECT on_hand FROM stock WHERE product_id = $1 AND variant_key = $2`, p, v)
	reserved = count(t, e, `SELECT reserved FROM stock WHERE product_id = $1 AND variant_key = $2`, p, v)
	tracked = count(t, e, `SELECT count(*) FROM stock WHERE product_id = $1 AND variant_key = $2 AND tracked`, p, v) == 1
	return
}

func TestSetStockSQLGuard(t *testing.T) { assertGuardWords(t, setStockSQL) }

// Each save that changes the count of a tracked row writes one count move with
// the staff id and the difference. A stale save, a save that changes nothing,
// and stopping tracking write none.
func TestPGStockSaveWritesCountMoves(t *testing.T) {
	e := openPG(t)
	moves := func() int64 { return count(t, e, `SELECT count(*) FROM stock_moves`) }
	if code, m := stockPost(t, "owner", `{"product_id":"p1","variant_key":"red","on_hand":5,"was":null,"track":true}`); code != 200 {
		t.Fatalf("insert: %d %v", code, m)
	}
	if n := count(t, e, `SELECT count(*) FROM stock_moves WHERE variant_key = 'red' AND delta = 5 AND reason = 'count' AND ref = '' AND actor = 'u1'`); n != 1 {
		t.Errorf("insert moves = %d, want 1 (+5)", n)
	}
	if code, m := stockPost(t, "editor", `{"product_id":"p1","variant_key":"red","on_hand":8,"was":5,"track":true}`); code != 200 {
		t.Fatalf("save: %d %v", code, m)
	}
	if n := count(t, e, `SELECT count(*) FROM stock_moves WHERE variant_key = 'red' AND delta = 3 AND actor = 'u1'`); n != 1 {
		t.Errorf("5 to 8 moves = %d, want 1 (+3)", n)
	}
	before := moves()
	if code, _ := stockPost(t, "owner", `{"product_id":"p1","variant_key":"red","on_hand":1,"was":5,"track":true}`); code != 409 {
		t.Errorf("stale save = %d, want 409", code)
	}
	if code, _ := stockPost(t, "owner", `{"product_id":"p1","variant_key":"red","on_hand":8,"was":8,"track":true}`); code != 200 {
		t.Errorf("unchanged save = %d", code)
	}
	if code, _ := stockPost(t, "owner", `{"product_id":"p1","variant_key":"red","on_hand":0,"was":8,"track":false}`); code != 200 {
		t.Errorf("untrack = %d", code)
	}
	if moves() != before {
		t.Errorf("moves = %d, want %d: a stale, unchanged or untracking save wrote one", moves(), before)
	}
	got, err := readMoves("p1")
	if err != nil || len(got["red"]) != 2 || got["red"][0].Delta != 3 || got["red"][1].Delta != 5 || got["red"][0].Actor != "u1" {
		t.Errorf("readMoves = %+v %v", got, err)
	}
	if got, err := readMoves("none"); err != nil || len(got) != 0 {
		t.Errorf("readMoves of nothing = %+v %v", got, err)
	}
}

func TestPGReadMovesKeepsTheNewest20(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO stock_moves (product_id, variant_key, delta, reason, actor, at)
  SELECT 'p1', 'a', g, 'count', 'u1', now() + g * interval '1 minute' FROM generate_series(1, 25) g`)
	got, err := readMoves("p1")
	if err != nil || len(got["a"]) != 20 || got["a"][0].Delta != 25 || got["a"][19].Delta != 6 {
		t.Errorf("readMoves = %d moves, err %v", len(got["a"]), err)
	}
}

func TestStockCountMoveIsInTheStatement(t *testing.T) {
	for _, want := range []string{"INSERT INTO stock_moves", "'count'", "$7"} {
		if !strings.Contains(setStockSQL, want) {
			t.Errorf("setStockSQL lacks %q", want)
		}
	}
	if strings.Contains(setStockSQL, ";") {
		t.Error("setStockSQL is not a single statement")
	}
	assertGuardWords(t, sqlMoves)
}

func TestStockPostPassesTheUserID(t *testing.T) {
	h := newFakeHost(t)
	answerWith(h, `{"done":true,"existed":true,"on_hand":5,"reserved":0}`)
	if code, _ := stockPost(t, "owner", `{"product_id":"p1","variant_key":"","on_hand":6,"was":5,"track":true}`); code != 200 {
		t.Fatalf("status %d", code)
	}
	if len(h.calls) != 1 || len(h.calls[0].args) != 7 || h.calls[0].args[6] != "u1" {
		t.Errorf("calls = %+v", h.calls)
	}
}

func TestStockPostSetsAndRefuses(t *testing.T) {
	e := openPG(t)
	h := &logCatcher{}
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnLog {
			h.logs = append(h.logs, args)
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })

	// no row yet: was null inserts it
	code, m := stockPost(t, "editor", `{"product_id":"p1","variant_key":"","on_hand":10,"was":null,"track":true}`)
	if code != 200 || m["on_hand"] != float64(10) || m["tracked"] != true {
		t.Fatalf("insert: %d %v", code, m)
	}
	if o, r, tr := stockDB(t, e, "p1", ""); o != 10 || r != 0 || !tr {
		t.Fatalf("row = %d %d %v", o, r, tr)
	}
	// a second insert for the same variant sees the row: refused
	code, m = stockPost(t, "owner", `{"product_id":"p1","variant_key":"","on_hand":3,"was":null,"track":true}`)
	if code != 409 || !strings.HasPrefix(m["error"].(string), "Stock changed to 10") || m["on_hand"] != float64(10) {
		t.Errorf("insert twice: %d %v", code, m)
	}
	// below the held units: 409, row unchanged, no database error logged
	seed(t, e, `UPDATE stock SET reserved = 3 WHERE product_id = 'p1'`)
	code, m = stockPost(t, "owner", `{"product_id":"p1","variant_key":"","on_hand":2,"was":10,"track":true}`)
	if code != 409 || m["error"] != "3 are held in open checkouts" || m["reserved"] != float64(3) {
		t.Errorf("below reserved: %d %v", code, m)
	}
	if o, r, _ := stockDB(t, e, "p1", ""); o != 10 || r != 3 {
		t.Errorf("row changed: %d %d", o, r)
	}
	// untrack with units held: refused
	code, m = stockPost(t, "owner", `{"product_id":"p1","variant_key":"","on_hand":10,"was":10,"track":false}`)
	if code != 409 || m["error"] != "3 are held in open checkouts" {
		t.Errorf("untrack held: %d %v", code, m)
	}
	// exactly the held units is fine
	if code, m = stockPost(t, "owner", `{"product_id":"p1","variant_key":"","on_hand":3,"was":10,"track":true}`); code != 200 {
		t.Errorf("equal to reserved: %d %v", code, m)
	}
	// a stale count is refused with the current one
	code, m = stockPost(t, "owner", `{"product_id":"p1","variant_key":"","on_hand":8,"was":10,"track":true}`)
	if code != 409 || !strings.HasPrefix(m["error"].(string), "Stock changed to 3") {
		t.Errorf("stale: %d %v", code, m)
	}
	// untrack with nothing held keeps the count
	seed(t, e, `UPDATE stock SET reserved = 0 WHERE product_id = 'p1'`)
	code, m = stockPost(t, "owner", `{"product_id":"p1","variant_key":"","on_hand":0,"was":3,"track":false}`)
	if code != 200 || m["tracked"] != false || m["on_hand"] != float64(3) {
		t.Errorf("untrack: %d %v", code, m)
	}
	if o, _, tr := stockDB(t, e, "p1", ""); o != 3 || tr {
		t.Errorf("untracked row = %d %v", o, tr)
	}
	// track again with a new count
	code, m = stockPost(t, "owner", `{"product_id":"p1","variant_key":"","on_hand":5,"was":3,"track":true}`)
	if code != 200 {
		t.Errorf("retrack: %d %v", code, m)
	}
	if o, _, tr := stockDB(t, e, "p1", ""); o != 5 || !tr {
		t.Errorf("retracked row = %d %v", o, tr)
	}
	// a new variant row inserted untracked
	if code, m = stockPost(t, "owner", `{"product_id":"p1","variant_key":"red","on_hand":0,"was":null,"track":false}`); code != 200 {
		t.Errorf("insert untracked: %d %v", code, m)
	}
	if _, _, tr := stockDB(t, e, "p1", "red"); tr {
		t.Error("untracked insert is tracked")
	}
	if len(h.logs) > 0 {
		t.Errorf("logged: %v", h.logs)
	}
}

type logCatcher struct{ logs []any }

func TestStockPostValidation(t *testing.T) {
	newFakeHost(t) // no answers: a refused request makes no host call
	for _, body := range []string{
		`{"product_id":"p 1","variant_key":"","on_hand":1,"track":true}`,
		`{"product_id":"p1","variant_key":"Bad Key","on_hand":1,"track":true}`,
		`{"product_id":"p1","variant_key":"","on_hand":-1,"track":true}`,
		`{"product_id":"p1","variant_key":"","on_hand":100000,"track":true}`,
		`{"product_id":"p1","variant_key":"","track":true}`,
		`{"product_id":"p1","variant_key":"","on_hand":1,"track":true,"extra":1}`,
		`{`,
	} {
		if code, m := stockPost(t, "owner", body); code != 400 {
			t.Errorf("%s: %d %v", body, code, m)
		}
	}
	if code, _ := stockPost(t, "", `{}`); code != 403 {
		t.Errorf("no user: %d", code)
	}
}

func TestStockPostCheckBackstop(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: `database: new row for relation "stock" violates check constraint "stock_check"`}
	}
	code, m := stockPost(t, "owner", `{"product_id":"p1","variant_key":"","on_hand":1,"was":4,"track":true}`)
	if code != 409 || m["ok"] != false {
		t.Errorf("%d %v", code, m)
	}
}

func TestStockNoWeightFlag(t *testing.T) {
	const weighted = `{"items":[
 {"id":"p-a","schema_slug":"product","name":"A","status":"published","attributes":{"weight_g":300,"variants":[{"key":"x","label":"X"},{"key":"y","label":"Y","weight_g":0}]}},
 {"id":"p-b","schema_slug":"product","name":"B","status":"published","attributes":{"variants":[{"key":"x","label":"X","weight_g":50},{"key":"y","label":"Y"}]}}
],"next_cursor":null}`
	run := func(zones string, zonesErr error) map[string]map[string]any {
		h := newFakeHost(t)
		h.list = func(map[string]any) (string, error) { return weighted, nil }
		h.answer = func(c call) (string, error) {
			if c.sql == sqlZones {
				return zones, zonesErr
			}
			return `{"stock":[],"carts":[]}`, nil
		}
		resp := serveAdmin(adminRequest("GET", "/admin/stock", "owner"))
		if resp.Status != 200 {
			t.Fatalf("status %d: %s", resp.Status, resp.Body)
		}
		return stockRows(t, resp.Body)
	}
	byWeight := `[{"id":1,"name":"UK","countries":["GB"],"rates":[{"key":"w","name":"By weight","kind":"weight","amount":0,"bands":[{"from":0,"to":0,"price":500}]}]}]`
	rows := run(byWeight, nil)
	for k, want := range map[string]bool{"p-a/x": false, "p-a/y": false, "p-b/x": false, "p-b/y": true} {
		if got := rows[k]["no_weight"]; got != want {
			t.Errorf("%s no_weight = %v, want %v", k, got, want)
		}
	}
	flat := `[{"id":1,"name":"UK","countries":["GB"],"rates":[{"key":"f","name":"Flat","amount":300}]}]`
	for name, rows := range map[string]map[string]map[string]any{"flat only": run(flat, nil), "zones error": run("", fmt.Errorf("db down"))} {
		for k, r := range rows {
			if r["no_weight"] != false {
				t.Errorf("%s: %s no_weight = %v, want false", name, k, r["no_weight"])
			}
		}
	}
}
