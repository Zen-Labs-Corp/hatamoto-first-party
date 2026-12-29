package main

import (
	"slices"
	"testing"
	"time"
)

// TestCoursePrunePG runs the member, pending and order prune statements on a
// real database: the keep rules for enrolments, orders and certificates, the
// blanking of a deleted member's orders next to the foreign key that clears
// its member link, and the orders step.
func TestCoursePrunePG(t *testing.T) {
	e := openPG(t)
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	cutoff := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	orderCutoff := time.Date(2016, 1, 1, 0, 0, 0, 0, time.UTC)
	inside := time.Date(2020, 6, 1, 0, 0, 0, 0, time.UTC)
	past := time.Date(2018, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, email := range []string{"plain", "enrolled", "ended", "revoked", "ordered", "abandoned", "certified", "oldcert", "pending-plain", "pending-enrolled"} {
		status := "unsubscribed"
		if email[:4] == "pend" {
			status = "pending"
		}
		seed(t, e, `INSERT INTO members (email, status, source, added_by, last_active_at, created_at) VALUES ($1, $2, '', 'form', $3, $3)`,
			email+"@example.com", status, old)
	}
	seed(t, e, `INSERT INTO course_map (entity_id, key, slug, title) VALUES ('e1', 'basics', 'basics', 'Basics')`)
	seed(t, e, `INSERT INTO course_offers (kind, title, courses, amount) SELECT 'course', 'Basics', ARRAY[id], 1000 FROM course_map WHERE key = 'basics'`)
	enrol := func(email string, ends *time.Time, revoked *time.Time) {
		seed(t, e, `INSERT INTO course_enrolments (member_id, course_id, source, ends_at, revoked_at) SELECT m.id, c.id, 'comp', $2, $3 FROM members m, course_map c `+
			`WHERE m.email = $1 AND c.key = 'basics'`, email+"@example.com", ends, revoked)
	}
	enrol("enrolled", nil, nil)
	enrol("pending-enrolled", nil, nil)
	enrol("ended", &past, nil)
	enrol("revoked", nil, &past)
	order := func(email string, at time.Time) {
		seed(t, e, `INSERT INTO course_orders (offer_id, member_id, email, name, courses, amount, currency, status, paid_at, created_at) `+
			`SELECT f.id, m.id, m.email, 'Name', f.courses, 1000, 'EUR', 'paid', $2, $2 FROM course_offers f, members m WHERE m.email = $1`, email+"@example.com", at)
	}
	order("ordered", inside)
	order("plain", past) // inside the order retention (2016 on): keeps "plain"
	// A checkout that was never paid (open or expired, no paid_at) must not keep its member.
	seed(t, e, `INSERT INTO course_orders (offer_id, member_id, email, name, courses, amount, currency, status, created_at) `+
		`SELECT f.id, m.id, m.email, 'Name', f.courses, 1000, 'EUR', 'expired', $2 FROM course_offers f, members m WHERE m.email = $1`, "abandoned@example.com", inside)
	order("ended", time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC))
	seed(t, e, `INSERT INTO course_certificates (code, member_id, course_id, name, title) SELECT 'ABCD2345', m.id, c.id, 'N', 'Basics' FROM members m, course_map c `+
		`WHERE m.email = 'certified@example.com' AND c.key = 'basics'`)
	// A certificate older than the order retention no longer keeps its student.
	seed(t, e, `INSERT INTO course_certificates (code, member_id, course_id, name, title, issued_at) SELECT 'ABCD2346', m.id, c.id, 'N', 'Basics', '2010-01-01' FROM members m, course_map c `+
		`WHERE m.email = 'oldcert@example.com' AND c.key = 'basics'`)

	left := func() []string {
		var out []string
		if err := dbJSON(`SELECT coalesce(jsonb_agg(email ORDER BY email), '[]'::jsonb) FROM members`, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	for _, q := range []string{sqlPruneMembers, sqlPrunePending} {
		if err := dbExec(q, timeArg(cutoff), 100, timeArg(orderCutoff)); err != nil {
			t.Fatalf("%.40s: %v", q, err)
		}
	}
	want := []string{"certified@example.com", "enrolled@example.com", "ordered@example.com", "pending-enrolled@example.com", "plain@example.com"}
	if got := left(); !slices.Equal(got, want) {
		t.Fatalf("members left %v, want %v", got, want)
	}
	// "ended", "revoked" and "abandoned" went; their orders stay for now, with
	// its member link and contact data removed.
	var blank int
	if err := dbJSON(`SELECT count(*) FROM course_orders WHERE member_id IS NULL AND email = '' AND name = ''`, &blank); err != nil || blank != 2 {
		t.Errorf("blanked orders %d, %v", blank, err)
	}
	var kept int
	if err := dbJSON(`SELECT count(*) FROM course_orders WHERE member_id IS NOT NULL AND email <> ''`, &kept); err != nil || kept != 2 {
		t.Errorf("orders of kept members %d, %v", kept, err)
	}
	if err := dbExec(sqlPruneOrders, timeArg(orderCutoff), 100, timeArg(orderCutoff)); err != nil {
		t.Fatal(err)
	}
	var orders int
	if err := dbJSON(`SELECT count(*) FROM course_orders`, &orders); err != nil || orders != 3 {
		t.Errorf("orders after the orders step %d, %v", orders, err)
	}
}

// TestPruneUnpaidOrdersPG proves the orders step drops a Checkout nobody paid
// after the unpaid window, and keeps every order that has a payment date and
// an open order that has a Checkout session (it may have been paid).
func TestPruneUnpaidOrdersPG(t *testing.T) {
	e := openPG(t)
	at := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	seed(t, e, `INSERT INTO course_map (entity_id, key, slug, title) VALUES ('e1', 'basics', 'basics', 'Basics')`)
	seed(t, e, `INSERT INTO course_offers (kind, title, courses, amount) SELECT 'course', 'Basics', ARRAY[id], 1000 FROM course_map WHERE key = 'basics'`)
	order := func(status string, ageDays int, paid bool, session ...string) {
		created := at.AddDate(0, 0, -ageDays)
		var paidAt *time.Time
		if paid {
			paidAt = &created
		}
		var sid *string
		if len(session) > 0 {
			sid = &session[0]
		}
		seed(t, e, `INSERT INTO course_orders (offer_id, email, name, courses, amount, currency, status, paid_at, created_at, stripe_session_id) `+
			`SELECT f.id, 'buyer@example.com', 'Name', f.courses, 1000, 'EUR', $1, $2, $3, $4 FROM course_offers f`, status, paidAt, created, sid)
	}
	order("expired", 40, false)
	order("open", 40, false)
	order("open", 31, false, "cs_test_open")
	order("expired", 40, false, "cs_test_expired")
	order("expired", 10, false)
	order("paid", 40, true)
	order("held", 40, true)
	order("refunded", 40, true)
	if err := dbExec(sqlPruneOrders, timeArg(at.AddDate(-10, 0, 0)), 100, timeArg(at.Add(-unpaidOrderTTL))); err != nil {
		t.Fatal(err)
	}
	var left []string
	if err := dbJSON(`SELECT coalesce(jsonb_agg(status ORDER BY id), '[]'::jsonb) FROM course_orders`, &left); err != nil {
		t.Fatal(err)
	}
	if want := []string{"open", "expired", "paid", "held", "refunded"}; !slices.Equal(left, want) {
		t.Errorf("orders left %v, want %v", left, want)
	}
}
