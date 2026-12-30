package main

import (
	"encoding/csv"
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func TestCSVCell(t *testing.T) {
	for in, want := range map[string]string{
		"=1+1": "'=1+1", "+44 20 7946 0000": "'+44 20 7946 0000", "-5": "'-5", "@sum": "'@sum",
		"\tx": "'\tx", "\rx": "'\rx", "\nx": "'\nx", "Test Customer": "Test Customer", "": "", "a=b": "a=b", "5 Elm Road": "5 Elm Road",
	} {
		if got := csvCell(in); got != want {
			t.Errorf("csvCell(%q) = %q, want %q", in, got, want)
		}
	}
}

func sampleCSVOrder() csvOrder {
	return csvOrder{
		ID: 7, Number: 1042, Created: time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC), Status: "paid", Method: "delivery",
		Name: "Test Customer", Email: "buyer@example.com", Phone: "+44 20 7946 0000", Line1: "1 Test Street", City: "Testville",
		Postal: "T1 1TT", Country: "GB", Items: "SKU-1 x2; Tea tin x1", Subtotal: 2900, Delivery: 395, Tax: 0, Total: 3295, Refunded: 500,
		Currency: "GBP", Note: "=HYPERLINK(\"https://x.example\")", Region: "GB-EDH", AddressCheck: true,
	}
}

func TestOrdersCSVShape(t *testing.T) {
	out, fits, err := ordersCSV("HL-", []csvOrder{sampleCSVOrder()}, noLimit)
	if err != nil || !fits {
		t.Fatalf("fits %v err %v", fits, err)
	}
	if !strings.HasPrefix(out, csvBOM) {
		t.Error("no byte order mark")
	}
	recs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(out, csvBOM))).ReadAll()
	if err != nil || len(recs) != 2 {
		t.Fatalf("records %d err %v", len(recs), err)
	}
	if strings.Join(recs[0], ",") != strings.Join(csvHeader, ",") || len(recs[1]) != len(csvHeader) {
		t.Errorf("header %v", recs[0])
	}
	row := map[string]string{}
	for i, h := range recs[0] {
		row[h] = recs[1][i]
	}
	for k, want := range map[string]string{
		"number": "HL-1042", "created_utc": "2027-01-02T03:04:05Z", "status": "paid", "method": "delivery", "name": "Test Customer",
		"phone": "'+44 20 7946 0000", "address_line1": "1 Test Street", "postal_code": "T1 1TT", "country": "GB",
		"items": "SKU-1 x2; Tea tin x1", "subtotal": "29.00", "delivery": "3.95", "tax": "0.00", "total": "32.95", "refunded": "5.00",
		"currency": "GBP", "note": `'=HYPERLINK("https://x.example")`, "region": "GB-EDH", "address_check": "yes",
	} {
		if row[k] != want {
			t.Errorf("%s = %q, want %q", k, row[k], want)
		}
	}
	// A formula in any text cell is neutralised.
	o := sampleCSVOrder()
	o.Name, o.Items, o.City = "=cmd|' /C calc'!A0", "@SUM(A1)", "-2+3"
	out, _, _ = ordersCSV("", []csvOrder{o}, noLimit)
	recs, _ = csv.NewReader(strings.NewReader(strings.TrimPrefix(out, csvBOM))).ReadAll()
	for _, cell := range recs[1] {
		if cell != "" && strings.ContainsRune("=+-@\t\r\n", rune(cell[0])) {
			t.Errorf("cell %q starts with a formula character", cell)
		}
	}
	// Too large: not a cut file.
	if _, fits, err := ordersCSV("", []csvOrder{o, o, o}, 400); fits || err != nil {
		t.Errorf("over the limit: fits %v err %v", fits, err)
	}
}

func TestOrdersCSVStatementPassesGuard(t *testing.T) { assertGuardWords(t, sqlOrdersCSV) }

func TestAdminOrdersCSV(t *testing.T) {
	e, _ := adminShop(t, nil)
	id, tok := seedOrder(t, e, seedOrd{Note: "=HYPERLINK(\"https://x.example\")", Lines: []seedLine{{"p1", "", 2, true, 0}}})
	seed(t, e, `UPDATE orders SET phone = '+44 20 7946 0000', ship_line1 = '1 Test Street', ship_country = 'GB' WHERE id = $1`, id)
	seedOrder(t, e, seedOrd{Status: "pending", Hold: "held"}) // no number: not exported
	seedOrder(t, e, seedOrd{Method: "collection"})

	if code, _, _ := adminCall(t, "GET", "/admin/orders.csv", "editor", 0, nil, ""); code != 403 {
		t.Errorf("editor = %d, want 403", code)
	}
	resp, err := serve(adminRequest("GET", "/admin/orders.csv", "owner"))
	if err != nil || resp.Status != 200 {
		t.Fatalf("csv = %d %v: %s", resp.Status, err, resp.Body)
	}
	for k := range resp.Headers {
		if k != "Content-Type" && k != "Cache-Control" && k != "Content-Disposition" {
			t.Errorf("header %s is not allowed", k)
		}
	}
	if !strings.HasPrefix(resp.Headers["Content-Type"], "text/csv") {
		t.Errorf("content type %q", resp.Headers["Content-Type"])
	}
	body := resp.Body
	// No payment, session or link secret, and no setting secret, is in the file.
	for _, bad := range []string{tok, "pi_test_", "cs_test_", coKey, coHook, "sk_test_", "payment_intent", "stripe"} {
		if strings.Contains(body, bad) {
			t.Errorf("the export holds %q", bad)
		}
	}
	recs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(body, csvBOM))).ReadAll()
	if err != nil || len(recs) != 3 {
		t.Fatalf("records %d err %v", len(recs), err)
	}
	row := map[string]string{}
	for i, h := range recs[0] {
		row[h] = recs[1][i]
	}
	if row["number"] != "HL-1001" || row["items"] != "SKU-p1 x2" || row["phone"] != "'+44 20 7946 0000" || row["note"] != `'=HYPERLINK("https://x.example")` ||
		row["total"] != "24.95" || row["region"] != "GB-EDH" {
		t.Errorf("row = %v", row)
	}
}

func TestAdminOrdersCSVBatches(t *testing.T) {
	e, _ := adminShop(t, nil)
	seed(t, e, `INSERT INTO orders (token, cart_id, status, hold_state, hold_until, method, currency, items_total, shipping_total, total, number, created_at, updated_at)
  SELECT md5(g::text), md5(g::text), 'paid', 'sold', now(), 'delivery', 'GBP', 100, 0, 100, nextval('order_no'), now(), now() FROM generate_series(1, 1203) g`)
	resp, _ := serve(adminRequest("GET", "/admin/orders.csv", "owner"))
	recs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(resp.Body, csvBOM))).ReadAll()
	if resp.Status != 200 || err != nil || len(recs) != 1204 {
		t.Fatalf("status %d, %d records, err %v", resp.Status, len(recs), err)
	}
	seen := map[string]bool{}
	for _, r := range recs[1:] {
		if seen[r[0]] {
			t.Fatalf("order %s exported twice", r[0])
		}
		seen[r[0]] = true
	}
}

// TestAdminOrdersCSV3000 exports 3000 realistic orders (names, addresses, notes,
// 1-3 lines each, mixed status, 120 days) in one file, and checks the peak heap
// of the export stays near the size of the file. The probe reads the live heap
// after a GC, in the same process as the fake host and pgx, which add about
// 1.5 MB of their own. Measured on a 665314-byte file, peak live heap above the
// start (lowest of three exports, repeated): the export that kept every order
// and made three copies of the file 3.2-3.3 MB (4.7-5.0x); the streaming export
// 2.2-2.5 MB (3.4-3.7x). The bound sits between the two. It is a proxy: the
// native run has no wasm memory cap.
func TestAdminOrdersCSV3000(t *testing.T) {
	e, _ := adminShop(t, nil)
	seed(t, e, `INSERT INTO orders (token, cart_id, status, hold_state, hold_until, method, currency, items_total, shipping_total, total, number, created_at, updated_at,
  name, email, phone, ship_line1, ship_line2, ship_city, ship_postal_code, ship_country, note)
  SELECT md5(g::text), md5(g::text), (ARRAY['paid','paid','shipped','refunded'])[1 + g % 4], 'sold', now(), 'delivery', 'GBP', 2400 + g, 395, 2795 + g,
    nextval('order_no'), now() - (g % 120) * interval '1 day', now(),
    'Customer ' || g, 'buyer' || g || '@example.com', '+44 20 7946 ' || lpad(g::text, 4, '0'), g || ' Test Street', 'Flat ' || (g % 9),
    'Testville', 'AB1 ' || (g % 9) || 'CD', 'GB', CASE WHEN g % 5 = 0 THEN 'Please leave with the neighbour, thank you' ELSE '' END
  FROM generate_series(1, 3000) g`)
	seed(t, e, `INSERT INTO order_lines (order_id, pos, product_id, name, sku, unit_amount, qty, tracked)
  SELECT o.id, p, 'prod-' || p, 'Product ' || p || ' in a long descriptive name', 'SKU-' || o.id || '-' || p, 800 + p, 1 + p % 2, false
  FROM orders o, generate_series(1, 3) p WHERE p <= 1 + o.id % 3`)
	inner := callHost
	var probe *heapProbe
	callHost = func(fn string, args, out any) error {
		probe.sample()
		err := inner(fn, args, out)
		probe.sample()
		return err
	}
	t.Cleanup(func() { callHost = inner })
	// The lowest of three runs: one run now and then catches a transient peak
	// of the fake host.
	var resp sdk.HTTPResponse
	peak := uint64(math.MaxUint64)
	for i := 0; i < 3; i++ {
		probe = startHeapProbe(t)
		resp, _ = serve(adminRequest("GET", "/admin/orders.csv", "owner"))
		peak = min(peak, probe.end())
	}
	t.Logf("file %d bytes, peak live heap +%d bytes (%.1fx)", len(resp.Body), peak, float64(peak)/float64(len(resp.Body)))
	recs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(resp.Body, csvBOM))).ReadAll()
	if resp.Status != 200 || err != nil || len(recs) != 3001 {
		t.Fatalf("status %d, %d records, err %v", resp.Status, len(recs), err)
	}
	seen := map[string]bool{}
	for _, r := range recs[1:] {
		if seen[r[0]] {
			t.Fatalf("order %s exported twice", r[0])
		}
		seen[r[0]] = true
	}
	if bound := len(resp.Body) * 44 / 10; peak > uint64(bound) {
		t.Errorf("peak live heap +%d bytes, want at most %d", peak, bound)
	}
}

func TestAdminSlip(t *testing.T) {
	e, _ := adminShop(t, nil)
	id, tok := seedOrder(t, e, seedOrd{Note: "Gift wrap", Lines: []seedLine{{"p1", "", 2, true, 0}}})
	seed(t, e, `UPDATE orders SET ship_name = 'Test Customer', ship_line1 = '1 Test Street', ship_city = 'Testville', ship_country = 'GB' WHERE id = $1`, id)
	pickup, _ := seedOrder(t, e, seedOrd{Method: "collection"})
	held, _ := seedOrder(t, e, seedOrd{Status: "pending", Hold: "held"})

	code, m, body := adminCall(t, "GET", "/admin/orders/{id}/slip", "editor", id, nil, "")
	slip, _ := m["slip"].(map[string]any)
	if code != 200 || slip["ref"] != "HL-1001" || slip["note"] != "Gift wrap" || slip["totals"] == nil || slip["ship"].(map[string]any)["line1"] != "1 Test Street" {
		t.Fatalf("slip = %d %s", code, body)
	}
	if l := slip["lines"].([]any)[0].(map[string]any); l["unit"] != 1000.0 || l["qty"] != 2.0 || l["sku"] != "SKU-p1" {
		t.Errorf("line = %v", l)
	}
	// Without prices there is no price key anywhere.
	_, _, body = adminCall(t, "GET", "/admin/orders/{id}/slip", "editor", id, map[string]string{"hide_prices": "1"}, "")
	for _, k := range []string{`"unit"`, `"totals"`, `"total"`, `"shipping"`, `"currency"`} {
		if strings.Contains(body, k) {
			t.Errorf("slip without prices holds %s: %s", k, body)
		}
	}
	for _, secret := range []string{tok, "pi_test_", "cs_test_", "buyer@example.com"} {
		if strings.Contains(body, secret) {
			t.Errorf("slip holds %q", secret)
		}
	}
	_, m, _ = adminCall(t, "GET", "/admin/orders/{id}/slip", "owner", pickup, nil, "")
	if p := m["slip"].(map[string]any)["pickup"].(map[string]any); p["name"] != "Test Shop" || m["slip"].(map[string]any)["ship"] != nil {
		t.Errorf("pickup slip = %v", m)
	}
	if code, _, _ := adminCall(t, "GET", "/admin/orders/{id}/slip", "owner", held, nil, ""); code != 409 {
		t.Errorf("unpaid checkout = %d, want 409", code)
	}
	if code, _, _ := adminCall(t, "GET", "/admin/orders/{id}/slip", "owner", 987654, nil, ""); code != 404 {
		t.Errorf("unknown = %d, want 404", code)
	}
	if code, _, _ := adminCall(t, "GET", "/admin/orders/{id}/slip", "owner", id, map[string]string{"hide_prices": "yes"}, ""); code != 400 {
		t.Errorf("bad flag = %d, want 400", code)
	}
}

const seedCSVOrders = `INSERT INTO orders (token, cart_id, status, hold_state, hold_until, method, currency, items_total, shipping_total, total, number, created_at, updated_at)
  SELECT md5(g::text || clock_timestamp()::text), md5(g::text || clock_timestamp()::text), 'paid', 'sold', now(), 'delivery', 'GBP', 100, 0, 100, nextval('order_no'), now(), now() FROM generate_series(1, $1::int) g`

// TestAdminOrdersCSVRowCap: exactly maxCSVRows orders export, one more is a 413 reply.
func TestAdminOrdersCSVRowCap(t *testing.T) {
	e, _ := adminShop(t, nil)
	seed(t, e, seedCSVOrders, maxCSVRows)
	resp, err := serve(adminRequest("GET", "/admin/orders.csv", "owner"))
	if err != nil {
		t.Fatal(err)
	}
	recs, rerr := csv.NewReader(strings.NewReader(strings.TrimPrefix(resp.Body, csvBOM))).ReadAll()
	if resp.Status != 200 || rerr != nil || len(recs) != maxCSVRows+1 {
		t.Fatalf("at the cap: status %d, %d records, err %v", resp.Status, len(recs), rerr)
	}
	seed(t, e, seedCSVOrders, 1)
	resp, err = serve(adminRequest("GET", "/admin/orders.csv", "owner"))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != 413 || !strings.Contains(resp.Body, "5000 at most") || !strings.Contains(resp.Body, "All tab") {
		t.Errorf("over the cap: status %d, body %q", resp.Status, resp.Body)
	}
	if resp.Headers["Content-Disposition"] != "" {
		t.Errorf("a refusal carries a file name: %v", resp.Headers)
	}
}

// TestAdminOrdersCSVFilter: the export takes the All tab's search; a bad value is a 400.
func TestAdminOrdersCSVFilter(t *testing.T) {
	e, _ := adminShop(t, nil)
	seed(t, e, seedCSVOrders, 4)
	seed(t, e, `UPDATE orders SET created_at = '2026-01-10T12:00:00Z' WHERE id IN (SELECT id FROM orders ORDER BY id LIMIT 2)`)
	seed(t, e, `UPDATE orders SET status = 'shipped' WHERE id = (SELECT min(id) FROM orders)`)
	rows := func(q map[string]string) (int, int) {
		code, _, body := adminCall(t, "GET", "/admin/orders.csv", "owner", 0, q, "")
		if code != 200 {
			return code, 0
		}
		recs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(body, csvBOM))).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		return code, len(recs) - 1
	}
	for _, c := range []struct {
		q    map[string]string
		want int
	}{
		{nil, 4},
		{map[string]string{"from": "2026-02-01"}, 2},
		{map[string]string{"to": "2026-01-10"}, 2},
		{map[string]string{"status": "shipped"}, 1},
		{map[string]string{"status": "paid", "to": "2026-01-10"}, 1},
	} {
		if code, n := rows(c.q); code != 200 || n != c.want {
			t.Errorf("%v: status %d, %d rows, want %d", c.q, code, n, c.want)
		}
	}
	for _, q := range []map[string]string{{"from": "01/02/2026"}, {"status": "nope"}, {"code": "a b"}} {
		if code, _ := rows(q); code != 400 {
			t.Errorf("%v = %d, want 400", q, code)
		}
	}
}

// TestAdminOrdersCSVAnswerCap fills the file with quote-heavy names, which double in the CSV
// and again in the JSON answer, to just under and just over maxOrdersCSVBytes.
func TestAdminOrdersCSVAnswerCap(t *testing.T) {
	e, _ := adminShop(t, nil)
	const orders = 6
	for i := 0; i < orders; i++ {
		seedOrder(t, e, seedOrd{})
	}
	encoded := func(quotes int) (int, int) {
		per := quotes / orders
		seed(t, e, `UPDATE orders SET name = repeat('"', $1::int)`, per)
		seed(t, e, `UPDATE orders SET name = repeat('"', $1::int) WHERE id = (SELECT min(id) FROM orders)`, quotes-per*(orders-1))
		resp, err := serve(adminRequest("GET", "/admin/orders.csv", "owner"))
		if err != nil {
			t.Fatal(err)
		}
		enc, _ := json.Marshal(resp.Body)
		return resp.Status, len(enc)
	}
	_, base := encoded(0)
	// Each quote costs 2 bytes in the CSV and 2 more in the JSON; a quoted field adds 2 quotes.
	// Six quoted fields add 4*6 bytes of their own.
	under := (maxOrdersCSVBytes - base - 4*orders) / 4
	if code, size := encoded(under); code != 200 || size > maxOrdersCSVBytes || maxOrdersCSVBytes-size > 4*orders+4 {
		t.Errorf("just under: status %d, encoded %d of %d", code, size, maxOrdersCSVBytes)
	}
	if code, size := encoded(under + orders); code != 413 {
		t.Errorf("just over: status %d, encoded %d of %d", code, size, maxOrdersCSVBytes)
	}
}
