package main

import (
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"
)

func listCustomers(t *testing.T, q, after string) map[string]any {
	t.Helper()
	query := map[string][]string{"q": {q}}
	if after != "" {
		query["after"] = []string{after}
	}
	code, body := adminGet(t, "/admin/customers", nil, asEditor, query)
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	return body
}

func names(body map[string]any) []string {
	var out []string
	for _, v := range body["customers"].([]any) {
		out = append(out, v.(map[string]any)["name"].(string))
	}
	return out
}

func named(t *testing.T, e *pgEnvT, name, email string) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO cb_customers (email, name) VALUES ($1, $2)`, email, name)
	return count(t, e, `SELECT max(id) FROM cb_customers`)
}

func TestPGCustomersList(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	session := bookFixture(t, e, 10)
	ann := named(t, e, "Ann", "ann@example.test")
	ben := named(t, e, "ben", "ben@example.test")
	named(t, e, "Cy", "cy@example.test")
	// Ann attended a class, then a booked one in the future: the last visit is the attended one.
	past := seedSession(t, e, "c9", 5, time.Now().Add(-72*time.Hour).Truncate(time.Minute))
	seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source)
		SELECT id, $2, starts_at, ends_at, 'attended', 'desk' FROM cb_sessions WHERE id = $1`, past, ann)
	seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source)
		SELECT id, $2, starts_at, ends_at, 'booked', 'desk' FROM cb_sessions WHERE id = $1`, session, ann)
	seedCredits(t, e, ann, 4, "", "all")
	seedMembership(t, e, ben, 0, "", "all")

	body := listCustomers(t, "", "")
	if got := names(body); fmt.Sprint(got) != "[Ann ben Cy]" || body["more"] != false || body["label_customer"] != "Client" {
		t.Fatalf("%v %v", got, body)
	}
	rows := body["customers"].([]any)
	a, b, c := rows[0].(map[string]any), rows[1].(map[string]any), rows[2].(map[string]any)
	if a["credits"] != 4.0 || a["last_visit"] == nil || a["membership"] != nil {
		t.Errorf("Ann: %v", a)
	}
	if at, err := time.Parse(time.RFC3339, a["last_visit"].(string)); err != nil || time.Since(at) < 71*time.Hour || time.Since(at) > 73*time.Hour {
		t.Errorf("last visit %v is not the attended class of 72 hours ago", a["last_visit"])
	}
	if m, _ := b["membership"].(map[string]any); m["status"] != "active" || m["product"] != "Sample" || b["last_visit"] != nil {
		t.Errorf("ben: %v", b)
	}
	if c["credits"] != 0.0 || c["last_visit"] != nil || c["membership"] != nil || c["email"] != "cy@example.test" {
		t.Errorf("Cy: %v", c)
	}

	// Search: name and address, case-insensitive; % and _ are literal.
	named(t, e, "A_B Smith", "ab@example.test")
	named(t, e, "AxB Jones", "axb@example.test")
	if got := names(listCustomers(t, "a_b", "")); fmt.Sprint(got) != "[A_B Smith]" {
		t.Errorf("a_b matched %v", got)
	}
	if got := names(listCustomers(t, "%", "")); len(got) != 0 {
		t.Errorf("a lone %% matched %v", got)
	}
	if got := names(listCustomers(t, "BEN@EXAMPLE", "")); fmt.Sprint(got) != "[ben]" {
		t.Errorf("an address search matched %v", got)
	}
	if got := names(listCustomers(t, "' OR 1=1 --", "")); len(got) != 0 {
		t.Errorf("an injection string matched %v", got)
	}
}

func TestPGCustomersPaging(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_customers (email, name) SELECT 'p' || g || '@example.test', 'Name ' || lpad(g::text, 3, '0') FROM generate_series(1, 120) g`)
	seen := map[string]bool{}
	after, pages := "", 0
	for {
		body := listCustomers(t, "", after)
		pages++
		rows := body["customers"].([]any)
		for _, v := range rows {
			n := v.(map[string]any)["name"].(string)
			if seen[n] {
				t.Fatalf("%s is on two pages", n)
			}
			seen[n] = true
		}
		if len(rows) > 50 {
			t.Fatalf("%d rows on a page", len(rows))
		}
		if body["more"] != true {
			break
		}
		after = fmt.Sprint(int64(rows[len(rows)-1].(map[string]any)["id"].(float64)))
		if pages > 5 {
			t.Fatal("too many pages")
		}
	}
	if len(seen) != 120 || pages != 3 {
		t.Errorf("%d customers over %d pages, want 120 over 3", len(seen), pages)
	}
}

func addCustomerRoute(t *testing.T, body string) (int, map[string]any) {
	t.Helper()
	return adminPost(t, "/admin/customers", nil, asEditor, body)
}

// TestPGCustomerAddTwice (ISC-2): ten clicks make one row and one audit row.
func TestPGCustomerAddTwice(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	var mu sync.Mutex
	fresh, existing := 0, 0
	ids := map[float64]bool{}
	startTogether(10, func(int) {
		code, body := addCustomerRoute(t, `{"name":"Lea Example","email":"Lea@Example.test","phone":"+49 30 1234"}`)
		mu.Lock()
		defer mu.Unlock()
		if code != http.StatusOK {
			t.Errorf("%d %v", code, body)
			return
		}
		ids[body["id"].(float64)] = true
		if body["existing"] == true {
			existing++
		} else {
			fresh++
		}
	})
	if fresh != 1 || existing != 9 || len(ids) != 1 {
		t.Errorf("%d fresh, %d existing, ids %v", fresh, existing, ids)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_customers WHERE email = 'lea@example.test' AND name = 'Lea Example' AND phone = '+49 30 1234' AND email_key IS NOT NULL`); n != 1 {
		t.Error("the customer row is not as expected")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE action = 'customer_add' AND actor_role = 'editor' AND actor_id = 'u-editor' AND ref_kind = 'customer' AND detail = ''`); n != 1 {
		t.Errorf("%d audit rows, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue`) + count(t, e, `SELECT count(*) FROM cb_signin_tokens`); n != 0 {
		t.Error("adding a customer sent a mail or made a sign-in link")
	}
}

// TestPGCustomerAddFillsStub: a sign-in stub without a name gets the name; a
// named customer keeps theirs.
func TestPGCustomerAddFillsStub(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_customers (email) VALUES ('stub@example.test')`)
	if code, body := addCustomerRoute(t, `{"name":"Stub Person","email":"stub@example.test"}`); code != http.StatusOK || body["existing"] != true {
		t.Fatalf("%d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_customers WHERE email = 'stub@example.test' AND name = 'Stub Person' AND phone IS NULL`); n != 1 {
		t.Error("the stub was not named")
	}
	addCustomerRoute(t, `{"name":"Other Name","email":"stub@example.test","phone":"123"}`)
	if n := count(t, e, `SELECT count(*) FROM cb_customers WHERE email = 'stub@example.test' AND name = 'Stub Person' AND phone = '123'`); n != 1 {
		t.Error("a named customer was renamed, or the phone was not filled")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE action = 'customer_add'`); n != 0 {
		t.Errorf("%d audit rows for existing customers", n)
	}
}

func TestPGCustomerDetail(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, currency, applies_to, credits) VALUES
		('10 pack', 'pack', 18000, 'EUR', 'all', 10), ('Intro', 'intro', 3900, 'EUR', 'all', 3), ('Monthly', 'membership', 9000, 'EUR', 'all', NULL),
		('Drop-in', 'drop-in', 2200, 'EUR', 'all', 1), ('Room pack', 'pack', 5000, 'EUR', 'room:1', 5), ('Old pack', 'pack', 100, 'EUR', 'all', 1)`)
	seed(t, e, `UPDATE cb_products SET active = false WHERE name = 'Old pack'`)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20)`)
	id := addCustomer(t, e, true)
	seed(t, e, `UPDATE cb_customers SET name = 'Lea', phone = '+49 30 1234' WHERE id = $1`, id)
	seedCredits(t, e, id, 3, "", "all")
	for i := range 25 {
		past := seedSession(t, e, fmt.Sprintf("d%d", i), 5, time.Now().Add(-time.Duration(i+1)*24*time.Hour).Truncate(time.Minute))
		seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source)
			SELECT id, $2, starts_at, ends_at, 'attended', 'desk' FROM cb_sessions WHERE id = $1`, past, id)
	}
	code, body := adminGet(t, "/admin/customers/{id}", map[string]string{"id": fmt.Sprint(id)}, asEditor, nil)
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	c := body["customer"].(map[string]any)
	if c["name"] != "Lea" || c["phone"] != "+49 30 1234" || c["credits"] != 3.0 || c["last_visit"] == nil {
		t.Errorf("customer %v", c)
	}
	lots := body["lots"].([]any)
	if len(lots) != 1 || lots[0].(map[string]any)["left"] != 3.0 || lots[0].(map[string]any)["credits"] != 3.0 {
		t.Errorf("lots %v", lots)
	}
	if n := len(body["bookings"].([]any)); n != 20 {
		t.Errorf("%d bookings, want the last 20", n)
	}
	if n := len(body["purchases"].([]any)); n != 1 {
		t.Errorf("%d purchases, want 1", n)
	}
	sellable := map[string]bool{}
	for _, v := range body["sellable"].([]any) {
		sellable[v.(map[string]any)["name"].(string)] = true
	}
	// "Sample" is the pack the credits above were bought with.
	if len(sellable) != 3 || !sellable["10 pack"] || !sellable["Intro"] || !sellable["Sample"] {
		t.Errorf("sellable %v, want only the active pack and intro offers", sellable)
	}
	if code, _ := adminGet(t, "/admin/customers/{id}", map[string]string{"id": "99999"}, asEditor, nil); code != http.StatusNotFound {
		t.Errorf("unknown customer: %d, want 404", code)
	}
}

func TestPGCustomerAnonymisedHidden(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	id := named(t, e, "Gone Person", "gone@example.test")
	named(t, e, "Stays", "stays@example.test")
	if _, err := anonymiseCustomer(id, "owner", "1"); err != nil {
		t.Fatal(err)
	}
	if got := names(listCustomers(t, "", "")); fmt.Sprint(got) != "[Stays]" {
		t.Errorf("list %v", got)
	}
	if got := names(listCustomers(t, "invalid", "")); len(got) != 0 {
		t.Errorf("search found %v", got)
	}
	if code, _ := adminGet(t, "/admin/customers/{id}", map[string]string{"id": fmt.Sprint(id)}, asEditor, nil); code != http.StatusNotFound {
		t.Errorf("anonymised customer: %d, want 404", code)
	}
}
