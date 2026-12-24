package main

import (
	"encoding/csv"
	"strings"
	"testing"
)

func customersList(t *testing.T, role string, q map[string]string) (int, map[string]any) {
	t.Helper()
	code, m, _ := adminCall(t, "GET", "/admin/customers", role, 0, q, "")
	return code, m
}

func emailsOf(m map[string]any) []string {
	var out []string
	for _, r := range m["rows"].([]any) {
		out = append(out, r.(map[string]any)["email"].(string))
	}
	return out
}

func TestPGCustomersAggregate(t *testing.T) {
	e, _ := adminShop(t, nil)
	seedOrder(t, e, seedOrd{Email: "Sam.Hill@Example.org"})
	last, _ := seedOrder(t, e, seedOrd{Email: "sam.hill@example.org", Refunded: 495})
	seedOrder(t, e, seedOrd{Email: "kim@example.com"})
	seedOrder(t, e, seedOrd{Email: "pat@example.com", Status: "pending", Hold: "held"}) // no number: not a customer yet
	gone, _ := seedOrder(t, e, seedOrd{Email: "gone@example.com"})
	seed(t, e, `UPDATE orders SET email = '', anonymised_at = now() WHERE id = $1`, gone)
	seed(t, e, `UPDATE orders SET created_at = now() + interval '1 hour' WHERE id = $1`, last)

	code, m := customersList(t, "editor", nil)
	if code != 200 {
		t.Fatalf("customers = %d %v", code, m)
	}
	if got := emailsOf(m); len(got) != 2 || got[0] != "sam.hill@example.org" || got[1] != "kim@example.com" {
		t.Fatalf("customers = %v, want the two addresses merged, newest first", got)
	}
	sam := m["rows"].([]any)[0].(map[string]any)
	if sam["orders"] != 2.0 || sam["spent"] != 2495.0*2-495 || sam["currency"] != "GBP" || sam["last_order"] == nil {
		t.Errorf("sam = %v", sam)
	}
	if flags, ok := sam["flags"].([]any); !ok || len(flags) != 0 {
		t.Errorf("flags = %v, want []", sam["flags"])
	}
	for _, k := range []string{"phone", "ship_line1", "name", "token", "lines"} {
		if _, has := sam[k]; has {
			t.Errorf("a customer row has %s", k)
		}
	}
	if _, m := customersList(t, "owner", map[string]string{"q": "KIM"}); len(emailsOf(m)) != 1 {
		t.Errorf("search = %v", emailsOf(m))
	}
	if _, m := customersList(t, "owner", map[string]string{"q": "%"}); len(emailsOf(m)) != 0 {
		t.Errorf("a LIKE character matched: %v", emailsOf(m))
	}
	if code, _ := customersList(t, "owner", map[string]string{"page": "-1"}); code != 400 {
		t.Errorf("page -1 = %d, want 400", code)
	}
}

func TestPGCustomersPaging(t *testing.T) {
	e, _ := adminShop(t, nil)
	for i := range 52 {
		seedOrder(t, e, seedOrd{Email: "c" + string(rune('a'+i/26)) + string(rune('a'+i%26)) + "@example.com"})
	}
	_, m := customersList(t, "owner", nil)
	if len(emailsOf(m)) != 50 || m["next"] != 1.0 {
		t.Fatalf("page 0 = %d rows, next %v", len(emailsOf(m)), m["next"])
	}
	_, m = customersList(t, "owner", map[string]string{"page": "1"})
	if len(emailsOf(m)) != 2 || m["next"] != 0.0 {
		t.Errorf("page 1 = %d rows, next %v", len(emailsOf(m)), m["next"])
	}
}

func exportCall(t *testing.T, role, body string) (int, map[string]any, string) {
	t.Helper()
	return adminCall(t, "POST", "/admin/customers/export", role, 0, nil, body)
}

func TestPGCustomerExportJSONCSV(t *testing.T) {
	e, _ := adminShop(t, nil)
	a, tokA := seedOrder(t, e, seedOrd{Email: "Sam@Example.org"})
	seedOrder(t, e, seedOrd{Email: "sam@example.org"})
	seedOrder(t, e, seedOrd{Email: "other@example.org"})
	seed(t, e, `UPDATE orders SET name = '=HYPERLINK("https://x.example")' WHERE id = $1`, a)
	other := count(t, e, `SELECT id FROM orders WHERE email = 'other@example.org'`)
	seed(t, e, `INSERT INTO order_events (order_id, at, actor, kind, text) VALUES
  ($1, now(), 'u1', 'note', 'Sam wants a call'), ($1, now(), 'u1', 'status', 'shipped'), ($2, now(), 'u1', 'note', 'Not Sam')`, a, other)

	code, m, body := exportCall(t, "owner", `{"email":" SAM@example.org "}`)
	if code != 200 || m["ok"] != true {
		t.Fatalf("export = %d %s", code, body)
	}
	if orders := m["orders"].([]any); len(orders) != 2 || orders[0].(map[string]any)["ref"] != "HL-1001" {
		t.Errorf("orders = %v", orders)
	}
	if notes, _ := m["notes"].([]any); len(notes) != 1 || notes[0].(map[string]any)["text"] != "Sam wants a call" || notes[0].(map[string]any)["ref"] != "HL-1001" || strings.Contains(body, "Not Sam") || strings.Contains(body, `"actor"`) {
		t.Errorf("notes = %v", m["notes"])
	}
	if c := m["customer"].(map[string]any); c["email"] != "sam@example.org" || c["orders"] != 2.0 {
		t.Errorf("customer = %v", c)
	}
	text := strings.TrimPrefix(m["csv"].(string), csvBOM)
	recs, err := csv.NewReader(strings.NewReader(text)).ReadAll()
	if err != nil || len(recs) != 3 {
		t.Fatalf("csv = %d records, %v", len(recs), err)
	}
	if !strings.Contains(m["csv"].(string), `'=HYPERLINK`) || strings.Contains(text, "other@example.org") {
		t.Errorf("csv = %s", text)
	}
	for _, secret := range []string{tokA, "pi_test_", "cs_test_", "payment_intent", "cart_id", "token"} {
		if strings.Contains(body, secret) {
			t.Errorf("export holds %q", secret)
		}
	}
	if code, _, _ := exportCall(t, "owner", `{"email":"nobody@example.org"}`); code != 404 {
		t.Errorf("unknown address = %d, want 404", code)
	}
	// An erased person has nothing left to export.
	if code, _, _ := adminCall(t, "POST", "/admin/customers/erase", "owner", 0, nil, `{"email":"sam@example.org","confirm":"sam@example.org"}`); code != 200 {
		t.Fatal("erase")
	}
	if code, _, _ := exportCall(t, "owner", `{"email":"sam@example.org"}`); code != 404 {
		t.Errorf("export after erase = %d, want 404", code)
	}
}

// Editors list customers but cannot export or erase; nothing is queried.
func TestCustomerExportEditor403(t *testing.T) {
	h := newFakeHost(t)
	for _, c := range []struct{ pattern, body string }{
		{"/admin/customers/export", `{"email":"sam@example.org"}`},
		{"/admin/customers/erase", `{"email":"sam@example.org","confirm":"sam@example.org"}`},
	} {
		for _, role := range []string{"editor", "viewer", ""} {
			if code, _, _ := adminCall(t, "POST", c.pattern, role, 0, nil, c.body); code != 403 {
				t.Errorf("%s as %q = %d, want 403", c.pattern, role, code)
			}
		}
		// The handler checks the role itself as well as the route table.
		r := adminRequest("POST", c.pattern, "editor")
		r.Body = c.body
		code := serveCustomerErase(r).Status
		if c.pattern == "/admin/customers/export" {
			code = serveCustomerExport(r).Status
		}
		if code != 403 {
			t.Errorf("%s handler as editor = %d, want 403", c.pattern, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("refused requests ran %d queries", len(h.calls))
	}
}

func TestEraseConfirmMismatch400(t *testing.T) {
	h := newFakeHost(t)
	for _, body := range []string{
		`{"email":"sam@example.org","confirm":""}`, `{"email":"sam@example.org","confirm":"sam@example.com"}`,
		`{"email":"","confirm":""}`, `{"email":"sam@example.org"}`, `{"email":"a b@example.org","confirm":"a b@example.org"}`,
		`{"email":"sam@example.org","confirm":"sam@example.org","all":true}`,
	} {
		if code, _, _ := adminCall(t, "POST", "/admin/customers/erase", "owner", 0, nil, body); code != 400 {
			t.Errorf("erase %s = %d, want 400", body, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("a refused erase ran %d queries", len(h.calls))
	}
}

// Erase and the retention run clear the same columns: both orders pass the one check.
func TestPGEraseMatchesRetentionColumns(t *testing.T) {
	e := openPG(t)
	e.settings = `{"retention_years":6}`
	byRetention := seedOldOrder(t, e, "ffffffffffffffffffffffffffffffff", "7 years")
	byErase := seedOldOrder(t, e, "11111111111111111111111111111111", "1 year")
	other := seedOldOrder(t, e, "22222222222222222222222222222222", "1 year")
	seed(t, e, `UPDATE orders SET email = 'Sam@Example.ORG' WHERE id = $1`, byErase)
	seed(t, e, `UPDATE orders SET email = 'kim@example.org' WHERE id = $1`, other)
	if err := retainOrders(never); err != nil {
		t.Fatal(err)
	}
	var res struct {
		Count int `json:"count"`
	}
	if err := dbJSON(sqlEraseOrders, &res, "sam@example.org", stamp(now())); err != nil || res.Count != 1 {
		t.Fatalf("erase = %+v %v", res, err)
	}
	assertAnonymised(t, e, byRetention)
	assertAnonymised(t, e, byErase)
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND anonymised_at IS NULL AND email = 'kim@example.org'`, other); n != 1 {
		t.Error("erase touched another person")
	}
	if n := count(t, e, `SELECT count(*) FROM fulfilments WHERE order_id = $1 AND tracking_url <> ''`, other); n != 1 {
		t.Error("erase cleared the parcel link of another person")
	}
	// Run again: nothing is left to do.
	if err := dbJSON(sqlEraseOrders, &res, "sam@example.org", stamp(now())); err != nil || res.Count != 0 {
		t.Errorf("second erase = %+v %v", res, err)
	}
}

func TestPGEraseRoute(t *testing.T) {
	e, _ := adminShop(t, nil)
	a, _ := seedOrder(t, e, seedOrd{Email: "Sam@Example.org"})
	b, _ := seedOrder(t, e, seedOrd{Email: "sam@example.org"})
	k, _ := seedOrder(t, e, seedOrd{Email: "kim@example.org"})
	code, m, _ := adminCall(t, "POST", "/admin/customers/erase", "owner", 0, nil, `{"email":"sam@example.org","confirm":"SAM@example.org"}`)
	if code != 200 || m["count"] != 2.0 {
		t.Fatalf("erase = %d %v", code, m)
	}
	for _, id := range []int64{a, b} {
		if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND anonymised_at IS NOT NULL AND email = ''`, id); n != 1 {
			t.Errorf("order %d not erased", id)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND anonymised_at IS NULL`, k); n != 1 {
		t.Error("another customer was erased")
	}
	_, list := customersList(t, "owner", nil)
	if got := emailsOf(list); len(got) != 1 || got[0] != "kim@example.org" {
		t.Errorf("customers after erase = %v", got)
	}
}

func TestCustomerStatementsPassGuardWords(t *testing.T) {
	for _, s := range []string{sqlCustomers, sqlCustomerOrdersCSV, sqlCustomerNotes, sqlRetainOrders, sqlEraseOrders, sqlEraseStripeCustomers} {
		assertGuardWords(t, s)
	}
}

// An unpaid checkout holds the address only in checkout_email: erase clears it
// and the export lists it.
func TestPGEraseAndExportMatchCheckoutEmail(t *testing.T) {
	e, _ := adminShop(t, nil)
	seedOrder(t, e, seedOrd{Email: "sam@example.org"})
	id, _ := seedOrder(t, e, seedOrd{Status: "pending", Hold: "released", Paid: -1, Email: "x"})
	seed(t, e, `UPDATE orders SET email = '', checkout_email = 'Sam@Example.org' WHERE id = $1`, id)

	code, m, body := exportCall(t, "owner", `{"email":"sam@example.org"}`)
	if code != 200 || len(m["orders"].([]any)) != 2 {
		t.Fatalf("export = %d %s", code, body)
	}
	var res struct {
		Count int `json:"count"`
	}
	if err := dbJSON(sqlEraseOrders, &res, "sam@example.org", stamp(now())); err != nil || res.Count != 2 {
		t.Fatalf("erase = %+v %v", res, err)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND checkout_email = '' AND anonymised_at IS NOT NULL`, id); n != 1 {
		t.Error("the unpaid checkout keeps its address")
	}
}

// Erasing a person deletes the Stripe customer mappings of their member subjects
// and clears the subject, and leaves another person's mapping.
func TestPGEraseDeletesStripeCustomers(t *testing.T) {
	e, _ := adminShop(t, nil)
	a, _ := seedOrder(t, e, seedOrd{Email: "sam@example.org"})
	k, _ := seedOrder(t, e, seedOrd{Email: "kim@example.org"})
	seed(t, e, `UPDATE orders SET subject = 'sub-sam' WHERE id = $1`, a)
	seed(t, e, `UPDATE orders SET subject = 'sub-kim' WHERE id = $1`, k)
	seed(t, e, `INSERT INTO stripe_customers (subject, live, customer_id, created_at) VALUES
('sub-sam', true, 'cus_S1', now()), ('sub-sam', false, 'cus_S2', now()), ('sub-kim', true, 'cus_K1', now())`)
	code, m, _ := adminCall(t, "POST", "/admin/customers/erase", "owner", 0, nil, `{"email":"sam@example.org","confirm":"sam@example.org"}`)
	if code != 200 || m["count"] != 1.0 {
		t.Fatalf("erase = %d %v", code, m)
	}
	if n := count(t, e, `SELECT count(*) FROM stripe_customers WHERE subject = 'sub-sam'`); n != 0 {
		t.Errorf("%d mappings left for the erased person", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stripe_customers WHERE subject = 'sub-kim'`); n != 1 {
		t.Error("another person's mapping was deleted")
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND subject = ''`, a); n != 1 {
		t.Error("the subject stayed on the erased order")
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND subject = 'sub-kim'`, k); n != 1 {
		t.Error("another person's subject was cleared")
	}
}
