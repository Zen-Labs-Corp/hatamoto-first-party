package main

import (
	"testing"
	"time"
)

// anonFixture is a customer with a paid pack (credits left), a checkout link
// and a future booking.
func anonFixture(t *testing.T, e *pgEnvT) (cust, purchase int64) {
	t.Helper()
	withBookHost(t)
	cust = addCustomer(t, e, true)
	seed(t, e, `UPDATE cb_customers SET name = 'Lea', phone = '+49 30 1234', stripe_customer_id = 'cus_test' WHERE id = $1`, cust)
	purchase = seedCredits(t, e, cust, 3, "", "all")
	seed(t, e, `UPDATE cb_purchases SET checkout_url = 'https://pay.example.test/x' WHERE id = $1`, purchase)
	future := bookFixture(t, e, 5)
	if res := mustBook(t, args(future, cust)); res.Reason != "booked" {
		t.Fatalf("%+v", res)
	}
	return cust, purchase
}

func TestPGAnonymiseOwner(t *testing.T) {
	e := openPG(t)
	cust, purchase := anonFixture(t, e)
	out, err := anonymiseCustomer(cust, "owner", "7")
	if err != nil || out.Done != 1 || out.Cancelled != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_customers WHERE id = $1 AND name = '' AND phone IS NULL AND stripe_customer_id IS NULL
		AND email = 'deleted-' || id || '@invalid' AND anonymised_at IS NOT NULL`, cust); n != 1 {
		t.Error("the customer row is not anonymised")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND amount_cents = 1000 AND currency = 'EUR' AND checkout_url IS NULL`, purchase); n != 1 {
		t.Error("the purchase amount changed or the checkout link stayed")
	}
	if n := balance(t, e, cust); n != 2 { // 3 bought, 1 spent on the future booking, which is cancelled without a credit back here
		t.Errorf("ledger balance %d, want it untouched at 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE actor_role = 'owner' AND actor_id = '7' AND action = 'customer_anonymised' AND ref_kind = 'customer' AND ref_id = $1 AND detail = ''`, cust); n != 1 {
		t.Errorf("%d audit rows, want 1", n)
	}
}

func TestPGAnonymiseSelfNoAudit(t *testing.T) {
	e := openPG(t)
	cust, _ := anonFixture(t, e)
	if out, err := anonymiseCustomer(cust, "", ""); err != nil || out.Done != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit`); n != 0 {
		t.Errorf("self-delete wrote %d audit rows", n)
	}
}

func TestPGAnonymiseTwice(t *testing.T) {
	e := openPG(t)
	cust, _ := anonFixture(t, e)
	if out, err := anonymiseCustomer(cust, "owner", "7"); err != nil || out.Done != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	if out, err := anonymiseCustomer(cust, "owner", "7"); err != nil || out.Done != 0 {
		t.Fatalf("second call %+v %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit`); n != 1 {
		t.Errorf("%d audit rows after two calls, want 1", n)
	}
}

func TestPGAnonymiseEmailKey(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	intro := seedProduct(t, e, "intro", "all", 0, "")
	used, fresh := addCustomer(t, e, true), addCustomer(t, e, true)
	seed(t, e, `UPDATE cb_customers SET email_key = 'key-' || id WHERE id IN ($1, $2)`, used, fresh)
	seed(t, e, `INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, paid_at, checkout_url)
		VALUES ($1, $2, 3900, 'EUR', 'cash', 'paid', now(), 'https://pay.example.test/y')`, used, intro)
	pick := anonymiseSQL(`SELECT id FROM cb_customers WHERE id IN ($3::bigint, $4::bigint)`)
	var out anonymised
	if err := dbJSON(pick, &out, "system", "", used, fresh); err != nil || out.Done != 2 {
		t.Fatalf("%+v %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_customers WHERE id = $1 AND email_key = 'key-' || id`, used); n != 1 {
		t.Error("the customer who used the intro lost the email key")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_customers WHERE id = $1 AND email_key IS NULL`, fresh); n != 1 {
		t.Error("the customer who did not use the intro kept the email key")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE checkout_url IS NOT NULL`); n != 0 {
		t.Error("a checkout link stayed")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE actor_role = 'system' AND action = 'customer_anonymised'`); n != 2 {
		t.Errorf("%d audit rows, want 2", n)
	}
}

// TestPGAnonymiseDropsAttendees: the attendees of every booking of the
// customer, past ones too, and the saved attendees go; another customer's stay.
func TestPGAnonymiseDropsAttendees(t *testing.T) {
	e := openPG(t)
	cust, _ := anonFixture(t, e)
	other := addCustomer(t, e, true)
	past := seedSession(t, e, "c1", 5, time.Now().Add(-48*time.Hour))
	for _, c := range []int64{cust, other} {
		seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source, attendee_count)
			SELECT id, $2, starts_at, ends_at, 'attended', 'desk', 2 FROM cb_sessions WHERE id = $1`, past, c)
		b := count(t, e, `SELECT max(id) FROM cb_bookings`)
		seed(t, e, `INSERT INTO cb_attendees (booking_id, position, first_name, dob) VALUES ($1, 1, 'Ana', '2010-01-01'), ($1, 2, 'Bo', '2011-02-02')`, b)
		seed(t, e, `INSERT INTO cb_saved_attendees (customer_id, first_name, dob) VALUES ($1, 'Ana', '2010-01-01')`, c)
	}
	if _, err := anonymiseCustomer(cust, "owner", "7"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_attendees a JOIN cb_bookings b ON b.id = a.booking_id WHERE b.customer_id = $1`, cust); n != 0 {
		t.Errorf("%d attendee rows left", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_saved_attendees WHERE customer_id = $1`, cust); n != 0 {
		t.Errorf("%d saved attendees left", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_attendees a JOIN cb_bookings b ON b.id = a.booking_id WHERE b.customer_id = $1`, other); n != 2 {
		t.Errorf("another customer has %d attendee rows, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_saved_attendees WHERE customer_id = $1`, other); n != 1 {
		t.Errorf("another customer has %d saved attendees, want 1", n)
	}
}

// TestPGAnonymiseDropsRegisterMarks: the register marks of the customer's
// bookings go, attendee-level and booking-level; another customer's stay.
func TestPGAnonymiseDropsRegisterMarks(t *testing.T) {
	e := openPG(t)
	cust, _ := anonFixture(t, e)
	other := addCustomer(t, e, true)
	past := seedSession(t, e, "c1", 5, time.Now().Add(-48*time.Hour))
	for _, c := range []int64{cust, other} {
		seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source, attendee_count)
			SELECT id, $2, starts_at, ends_at, 'attended', 'desk', 1 FROM cb_sessions WHERE id = $1`, past, c)
		b := count(t, e, `SELECT max(id) FROM cb_bookings`)
		seed(t, e, `INSERT INTO cb_register (session_id, booking_id, mark) VALUES ($1, $2, 'present')`, past, b)
		seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source, attendee_count)
			SELECT id, $2, starts_at, ends_at, 'attended', 'desk', 1 FROM cb_sessions WHERE id = $1`, past, c)
		b = count(t, e, `SELECT max(id) FROM cb_bookings`)
		seed(t, e, `INSERT INTO cb_attendees (booking_id, position, first_name, dob) VALUES ($1, 1, 'Ana', '2010-01-01')`, b)
		seed(t, e, `INSERT INTO cb_register (session_id, booking_id, attendee_id, mark) SELECT $1, $2, id, 'late' FROM cb_attendees WHERE booking_id = $2`, past, b)
	}
	seed(t, e, `INSERT INTO cb_register (session_id, walkin_name, mark) VALUES ($1, 'Sam K.', 'present')`, past)
	if _, err := anonymiseCustomer(cust, "owner", "7"); err != nil {
		t.Fatal(err)
	}
	const mine = `SELECT count(*) FROM cb_register r JOIN cb_bookings b ON b.id = r.booking_id WHERE b.customer_id = $1`
	if n := count(t, e, mine, cust); n != 0 {
		t.Errorf("%d register rows left", n)
	}
	if n := count(t, e, mine, other); n != 2 {
		t.Errorf("another customer has %d register rows, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_register WHERE walkin_name IS NOT NULL`); n != 1 {
		t.Error("a walk-in was removed by a customer's anonymisation")
	}
}
