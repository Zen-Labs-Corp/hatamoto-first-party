package main

import (
	"testing"
	"time"
)

// TestRepurchaseRestoresCertificatePG: a refund withdraws the certificate; a new
// paid order, a held order that is attached, or a comp enrolment brings the
// enrolment back and the certificate with it, under its old code.
func TestRepurchaseRestoresCertificatePG(t *testing.T) {
	e := openPG(t)
	at := time.Date(2026, 3, 5, 10, 0, 0, 0, time.UTC)
	seed(t, e, `INSERT INTO course_map (entity_id, key, slug, title) VALUES ('e1', 'basics', 'basics', 'Basics')`)
	seed(t, e, `INSERT INTO course_offers (kind, title, courses, amount) SELECT 'course', 'Basics', ARRAY[id], 1000 FROM course_map WHERE key = 'basics'`)
	seed(t, e, `INSERT INTO members (email, status, source, added_by) VALUES ('a@example.com', 'active', '', 'form')`)
	var member int64
	if err := dbJSON(`SELECT id FROM members`, &member); err != nil {
		t.Fatal(err)
	}
	newOrder := func(status string) int64 {
		seed(t, e, `INSERT INTO course_orders (offer_id, member_id, email, name, courses, amount, currency, status) `+
			`SELECT f.id, $1, 'a@example.com', 'N', f.courses, 1000, 'EUR', $2 FROM course_offers f`, member, status)
		var id int64
		if err := dbJSON(`SELECT max(id) FROM course_orders`, &id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	refund := func(id int64) {
		seed(t, e, `UPDATE course_orders SET status = 'paid' WHERE id = $1`, id)
		if _, _, err := endOrder(id, "refunded", 1000, at); err != nil {
			t.Fatal(err)
		}
	}
	valid := func(step string) {
		t.Helper()
		var k *time.Time
		if err := dbJSON(`SELECT revoked_at FROM course_certificates WHERE code = 'ABCD2345'`, &k); err != nil || k != nil {
			t.Errorf("%s: revoked_at %v, %v", step, k, err)
		}
	}
	grant := func(id int64) {
		var res struct{ Granted, Courses int }
		if err := dbJSON(sqlGrantOrder, &res, id, member, "cs_"+time.Now().Format("150405.000000"), "", 1000, 0, timeArg(at), "open"); err != nil || res.Courses != 1 {
			t.Fatalf("grant %v, %v", res, err)
		}
	}

	first := newOrder("paid")
	seed(t, e, `INSERT INTO course_enrolments (member_id, course_id, source, order_id) SELECT $1, c.id, 'order', $2 FROM course_map c`, member, first)
	seed(t, e, `INSERT INTO course_certificates (code, member_id, course_id, name, title) SELECT 'ABCD2345', $1, c.id, 'N', 'Basics' FROM course_map c`, member)
	revoked := func() {
		t.Helper()
		var k *time.Time
		if err := dbJSON(`SELECT revoked_at FROM course_certificates`, &k); err != nil || k == nil {
			t.Fatalf("not withdrawn: %v, %v", k, err)
		}
	}

	refund(first)
	revoked()
	second := newOrder("open")
	grant(second)
	valid("paid order")

	refund(second)
	revoked()
	third := newOrder("held")
	var ids []int64
	if err := dbJSON(sqlAttachHeld, &ids, member, timeArg(at)); err != nil || len(ids) != 1 || ids[0] != third {
		t.Fatalf("attach %v, %v", ids, err)
	}
	valid("held order")

	refund(third)
	revoked()
	var keys []string
	var course int64
	if err := dbJSON(`SELECT id FROM course_map`, &course); err != nil {
		t.Fatal(err)
	}
	if err := dbJSON(sqlEnrol, &keys, member, course, timeArg(at), nil); err != nil || len(keys) != 1 {
		t.Fatalf("enrol %v, %v", keys, err)
	}
	valid("comp")
}
