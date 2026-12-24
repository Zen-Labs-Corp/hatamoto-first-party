package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// seedPrivacyOrders adds ada and bob, an offer, and the orders the erase and
// export statements are checked against. It returns ada's member id.
func seedPrivacyOrders(t *testing.T, e *pgEnv) int64 {
	t.Helper()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, email := range []string{"ada", "bob"} {
		seed(t, e, `INSERT INTO members (email, status, source, added_by) VALUES ($1, 'active', 'enrol', 'form')`, email+"@example.com")
	}
	seed(t, e, `INSERT INTO course_map (entity_id, key, slug, title) VALUES ('e1', 'basics', 'basics', 'Basics')`)
	seed(t, e, `INSERT INTO course_offers (kind, title, courses, amount) SELECT 'course', 'Basics', ARRAY[id], 1000 FROM course_map WHERE key = 'basics'`)
	order := func(member, email, status string) {
		seed(t, e, `INSERT INTO course_orders (offer_id, member_id, email, name, courses, amount, currency, status, created_at) `+
			`SELECT f.id, (SELECT id FROM members WHERE email = nullif($1, '')), $2, 'Some Name', f.courses, 1000, 'EUR', $3, $4 FROM course_offers f`,
			member, email, status, at)
	}
	order("ada@example.com", "ada@example.com", "paid")
	order("", "Ada@Example.com", "expired")
	order("", "ada@example.com", "open")
	order("", "bob@example.com", "expired")
	var id int64
	if err := dbJSON(`SELECT id FROM members WHERE email = 'ada@example.com'`, &id); err != nil {
		t.Fatal(err)
	}
	return id
}

func countOrders(t *testing.T, where string) int {
	t.Helper()
	var n int
	if err := dbJSON(`SELECT count(*) FROM course_orders WHERE `+where, &n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestEraseOrdersByAddressPG proves the erase statement blanks every order
// that holds the member's address, linked or not, and no one else's.
func TestEraseOrdersByAddressPG(t *testing.T) {
	e := openPG(t)
	ada := seedPrivacyOrders(t, e)
	if err := dbExec(sqlEraseOrders, ada, ""); err != nil {
		t.Fatal(err)
	}
	if n := countOrders(t, `email = '' AND name = ''`); n != 1 {
		t.Fatalf("an empty address blanks only the linked order, got %d", n)
	}
	if err := dbExec(sqlEraseOrders, ada, "ada@example.com"); err != nil {
		t.Fatal(err)
	}
	if n := countOrders(t, `email = '' AND name = ''`); n != 3 {
		t.Errorf("ada's orders blanked: %d, want 3", n)
	}
	if n := countOrders(t, `email = 'bob@example.com' AND name = 'Some Name'`); n != 1 {
		t.Errorf("bob's order must stay, got %d", n)
	}
}

// TestExportMeUnlinkedOrdersPG proves the member's export lists unlinked orders
// of a proven address only, and never an address or a name.
func TestExportMeUnlinkedOrdersPG(t *testing.T) {
	e := openPG(t)
	ada := seedPrivacyOrders(t, e)
	orders := func() int {
		t.Helper()
		var doc struct {
			Orders json.RawMessage `json:"orders"`
		}
		if err := dbJSON(sqlExportMe, &doc, ada); err != nil {
			t.Fatal(err)
		}
		var list []map[string]any
		if err := json.Unmarshal(doc.Orders, &list); err != nil {
			t.Fatal(err)
		}
		if s := strings.ToLower(string(doc.Orders)); strings.Contains(s, "example.com") || strings.Contains(s, "some name") {
			t.Errorf("orders leak contact data: %s", s)
		}
		return len(list)
	}
	if n := orders(); n != 3 {
		t.Errorf("verified address: %d orders, want 3 (two of ada's unlinked ones and the linked one)", n)
	}
	seed(t, e, `UPDATE members SET checkout_ref = 'x' WHERE id = $1`, ada)
	if n := orders(); n != 1 {
		t.Errorf("unproven address: %d orders, want 1", n)
	}
}
