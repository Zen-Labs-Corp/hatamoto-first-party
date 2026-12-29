package main

import (
	"testing"
	"time"
)

// TestEndOrderRevokesCertificatePG runs sqlEndOrder on a real database: the
// certificate of a refunded order is marked, one of a member whose enrolment
// is a comp (no order enrolment to revoke) is not, and a second end changes nothing.
func TestEndOrderRevokesCertificatePG(t *testing.T) {
	e := openPG(t)
	at := time.Date(2026, 3, 5, 10, 0, 0, 0, time.UTC)
	seed(t, e, `INSERT INTO course_map (entity_id, key, slug, title) VALUES ('e1', 'basics', 'basics', 'Basics')`)
	seed(t, e, `INSERT INTO course_offers (kind, title, courses, amount) SELECT 'course', 'Basics', ARRAY[id], 1000 FROM course_map WHERE key = 'basics'`)
	for _, who := range []string{"bought", "comped"} {
		seed(t, e, `INSERT INTO members (email, status, source, added_by) VALUES ($1, 'active', '', 'form')`, who+"@example.com")
		seed(t, e, `INSERT INTO course_orders (offer_id, member_id, email, name, courses, amount, currency, status, paid_at) `+
			`SELECT f.id, m.id, m.email, 'N', f.courses, 1000, 'EUR', 'paid', now() FROM course_offers f, members m WHERE m.email = $1`, who+"@example.com")
		seed(t, e, `INSERT INTO course_enrolments (member_id, course_id, source, order_id) SELECT m.id, c.id, 'order', o.id FROM members m, course_map c, course_orders o `+
			`WHERE m.email = $1 AND c.key = 'basics' AND o.member_id = m.id`, who+"@example.com")
		seed(t, e, `INSERT INTO course_certificates (code, member_id, course_id, name, title) SELECT $2, m.id, c.id, 'N', 'Basics' FROM members m, course_map c WHERE m.email = $1 AND c.key = 'basics'`,
			who+"@example.com", map[string]string{"bought": "ABCD2345", "comped": "ABCD2346"}[who])
	}
	seed(t, e, `UPDATE course_enrolments SET source = 'comp', order_id = NULL WHERE member_id IN (SELECT id FROM members WHERE email = 'comped@example.com')`)

	for _, who := range []string{"bought", "comped"} {
		var id int64
		if err := dbJSON(`SELECT o.id FROM course_orders o JOIN members m ON m.id = o.member_id WHERE m.email = $1`, &id, who+"@example.com"); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if _, _, err := endOrder(id, "refunded", 1000, at); err != nil {
				t.Fatalf("%s: %v", who, err)
			}
		}
	}
	for code, revoked := range map[string]bool{"ABCD2345": true, "ABCD2346": false} {
		var got *time.Time
		if err := dbJSON(`SELECT revoked_at FROM course_certificates WHERE code = $1`, &got, code); err != nil {
			t.Fatal(err)
		}
		if (got != nil) != revoked || (got != nil && !got.Equal(at)) {
			t.Errorf("%s: revoked_at %v, want revoked %v", code, got, revoked)
		}
	}
}
