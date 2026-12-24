package main

import (
	"testing"
)

// These tests need a real Postgres (CART_TEST_DATABASE_URL, see pghost_test.go)
// and skip without one.

func TestPGAccountOrdersMatch(t *testing.T) {
	e := openPG(t)
	bySubject, _ := seedOrder(t, e, seedOrd{Email: "someone@example.org"})
	byCheckoutEmail, _ := seedOrder(t, e, seedOrd{Email: "someone@example.org"})
	byEmail, _ := seedOrder(t, e, seedOrd{Email: "Member@Example.com"})
	other, _ := seedOrder(t, e, seedOrd{Email: "other@example.org"})
	anonymised, _ := seedOrder(t, e, seedOrd{Email: "member@example.com"})
	unpaid, _ := seedOrder(t, e, seedOrd{Email: "member@example.com", Status: "pending", Hold: "held"})
	otherSubject, _ := seedOrder(t, e, seedOrd{Email: "other@example.org"})
	seed(t, e, `UPDATE orders SET subject = 'sub-1' WHERE id = $1`, bySubject)
	seed(t, e, `UPDATE orders SET checkout_email = 'MEMBER@example.com' WHERE id = $1`, byCheckoutEmail)
	seed(t, e, `UPDATE orders SET anonymised_at = now(), email = '' WHERE id = $1`, anonymised)
	seed(t, e, `UPDATE orders SET subject = 'sub-2' WHERE id = $1`, otherSubject)
	_ = other

	rows, err := loadAccountOrders(visitor{Subject: "sub-1", Email: "member@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]bool{}
	for _, r := range rows {
		got[r.ID] = true
	}
	if len(rows) != 3 || !got[bySubject] || !got[byCheckoutEmail] || !got[byEmail] {
		t.Errorf("rows = %+v, want the orders by subject, checkout email and email", rows)
	}
	for _, id := range []int64{other, anonymised, unpaid, otherSubject} {
		if got[id] {
			t.Errorf("order %d is listed", id)
		}
	}
	// A subject without a shared address matches the subject only.
	if rows, err = loadAccountOrders(visitor{Subject: "sub-1"}); err != nil || len(rows) != 1 || rows[0].ID != bySubject {
		t.Errorf("subject only: %+v %v", rows, err)
	}
	// Empty values never match the orders without a subject or an address.
	if rows, err = loadAccountOrders(visitor{}); err != nil || len(rows) != 0 {
		t.Errorf("empty visitor: %+v %v", rows, err)
	}
}

func TestPGAccountOrdersNewestFirstAndCapped(t *testing.T) {
	e := openPG(t)
	var ids []int64
	for range 12 {
		id, _ := seedOrder(t, e, seedOrd{Email: "member@example.com"})
		ids = append(ids, id)
	}
	for i, id := range ids {
		seed(t, e, `UPDATE orders SET paid_at = now() - ($2::int * interval '1 day') WHERE id = $1`, id, 12-i)
	}
	rows, err := loadAccountOrders(visitor{Subject: "sub-1", Email: "member@example.com"})
	if err != nil || len(rows) != 11 {
		t.Fatalf("rows = %d, %v, want 11 (10 shown and one that says more)", len(rows), err)
	}
	if rows[0].ID != ids[11] || rows[10].ID != ids[1] {
		t.Errorf("order = %d ... %d, want newest first", rows[0].ID, rows[10].ID)
	}
}
