package main

import (
	"fmt"
	"net/http"
	"testing"
)

// rosterOf answers the roster rows of a session by booking id.
func rosterOf(t *testing.T, session int64) (map[string]any, map[int64]map[string]any) {
	t.Helper()
	code, body := adminGet(t, "/admin/sessions/{id}/roster", map[string]string{"id": fmt.Sprint(session)}, asEditor, nil)
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	rows := map[int64]map[string]any{}
	for _, v := range body["rows"].([]any) {
		row := v.(map[string]any)
		rows[int64(row["booking_id"].(float64))] = row
	}
	return body, rows
}

// TestPGRoster: four bookings like the brief's mock-up and a cancelled one.
func TestPGRoster(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	e.settings = `{"currency":"EUR"}`
	seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, currency, applies_to) VALUES ('Drop-in', 'drop-in', 2200, 'EUR', 'all')`)
	session := bookFixture(t, e, 10)

	book := func(cust int64, source string) int64 {
		seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source, first_class)
			SELECT id, $2, starts_at, ends_at, 'booked', $3, false FROM cb_sessions WHERE id = $1`, session, cust, source)
		return count(t, e, `SELECT max(id) FROM cb_bookings`)
	}
	named := func(name string) int64 {
		c := addCustomer(t, e, true)
		seed(t, e, `UPDATE cb_customers SET name = $2 WHERE id = $1`, c, name)
		return c
	}
	// A pack of ten with four left.
	packer := named("Ann")
	pack := seedCredits(t, e, packer, 10, "", "all")
	seed(t, e, `UPDATE cb_products SET name = '10 pack' WHERE id = (SELECT product_id FROM cb_purchases WHERE id = $1)`, pack)
	seed(t, e, `UPDATE cb_purchases SET credits = 10 WHERE id = $1`, pack)
	seed(t, e, `INSERT INTO cb_credits (customer_id, delta, reason, purchase_id) VALUES ($1, -6, 'booking', $2)`, packer, pack)
	packBooking := book(packer, "credit")
	seed(t, e, `UPDATE cb_bookings SET purchase_id = $2 WHERE id = $1`, packBooking, pack)
	// A member.
	member := named("Ben")
	seedMembership(t, e, member, 0, "", "all")
	memberBooking := book(member, "membership")
	seed(t, e, `UPDATE cb_bookings SET membership_id = (SELECT id FROM cb_memberships WHERE customer_id = $2) WHERE id = $1`, memberBooking, member)
	// A first class at the desk, unpaid, and one paid in cash.
	newbie := named("Cy")
	deskBooking := book(newbie, "desk")
	seed(t, e, `UPDATE cb_bookings SET first_class = true WHERE id = $1`, deskBooking)
	payer := named("Di")
	paidBooking := book(payer, "desk")
	paidPurchase := seedCredits(t, e, payer, 1, "", "all")
	seed(t, e, `UPDATE cb_bookings SET purchase_id = $2 WHERE id = $1`, paidBooking, paidPurchase)
	// Cancelled, and an anonymised customer.
	gone := named("Eve")
	cancelled := book(gone, "desk")
	seed(t, e, `UPDATE cb_bookings SET status = 'cancelled' WHERE id = $1`, cancelled)
	erased := named("Fay")
	erasedBooking := book(erased, "desk")
	if _, err := anonymiseCustomer(erased, "owner", "1"); err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE cb_bookings SET status = 'attended' WHERE id = $1`, erasedBooking) // anonymising cancelled it; a past class stays

	body, rows := rosterOf(t, session)
	if body["label_customer"] != "Client" || len(rows) != 5 {
		t.Fatalf("label %v, %d rows: %v", body["label_customer"], len(rows), rows)
	}
	for id, want := range map[int64]string{
		packBooking: "10 pack 4/10", memberBooking: "Membership", deskBooking: "Pay at desk EUR 22", paidBooking: "Paid at desk (cash)", erasedBooking: "Pay at desk EUR 22",
	} {
		if got := rows[id]["pays_with"]; got != want {
			t.Errorf("booking %d: %q, want %q", id, got, want)
		}
	}
	if rows[deskBooking]["first_class"] != true || rows[packBooking]["first_class"] != false {
		t.Error("first_class flag")
	}
	if _, listed := rows[cancelled]; listed {
		t.Error("a cancelled booking is listed")
	}
	if rows[erasedBooking]["name"] != "" || rows[erasedBooking]["email"] != "" {
		t.Errorf("an anonymised customer shows %v", rows[erasedBooking])
	}
	if rows[packBooking]["email"] == "" || rows[packBooking]["name"] != "Ann" {
		t.Errorf("row %v", rows[packBooking])
	}
}

// TestPGRosterDeskPriceMatchesPay: two drop-ins, one cheaper but for a
// category and one tying it: the roster's desk price is pay's lowestDropIn.
func TestPGRosterDeskPriceMatchesPay(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, currency, applies_to) VALUES
		('Room drop-in', 'drop-in', 900, 'EUR', 'room:1'),
		('Inactive', 'drop-in', 1000, 'EUR', 'all'),
		('Drop-in B', 'drop-in', 1800, 'EUR', 'category:yoga'),
		('Drop-in A', 'drop-in', 1800, 'EUR', 'all'),
		('Pack', 'pack', 100, 'EUR', 'all')`)
	seed(t, e, `UPDATE cb_products SET active = false WHERE name = 'Inactive'`)
	products, err := loadProducts()
	if err != nil {
		t.Fatal(err)
	}
	pay := lowestDropIn(products)
	session := bookFixture(t, e, 5)
	body, _ := rosterOf(t, session)
	got, _ := body["desk_price"].(map[string]any)
	if pay == nil || got["cents"] != float64(pay.PriceCents) || got["currency"] != pay.Currency || pay.PriceCents != 1800 {
		t.Errorf("desk price %v, pay's lowest drop-in %+v", got, pay)
	}
	if want := count(t, e, `SELECT id FROM cb_products WHERE name = 'Drop-in B'`); pay.ID != want {
		t.Errorf("pay picked product %d, want the lowest id %d", pay.ID, want)
	}
}

// TestPGRosterDeskPriceOfTheNamedProduct: a desk booking that names the 39.00
// intro shows that price per row, one that names nothing shows the lowest drop-in.
func TestPGRosterDeskPriceOfTheNamedProduct(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, currency, applies_to) VALUES
		('Drop-in', 'drop-in', 2200, 'EUR', 'all'), ('Intro', 'intro', 3900, 'EUR', 'all')`)
	intro := count(t, e, `SELECT id FROM cb_products WHERE name = 'Intro'`)
	session := bookFixture(t, e, 5)
	named, unnamed := addCustomer(t, e, true), addCustomer(t, e, true)
	a := args(session, named)
	a.DeskProduct = intro
	namedBooking := mustBook(t, a).BookingID
	unnamedBooking := mustBook(t, args(session, unnamed)).BookingID
	_, rows := rosterOf(t, session)
	if got := rows[namedBooking]["pays_with"]; got != "Pay at desk EUR 39" {
		t.Errorf("named intro: %q", got)
	}
	if got := rows[unnamedBooking]["pays_with"]; got != "Pay at desk EUR 22" {
		t.Errorf("no product named: %q", got)
	}
}

// TestPGRosterListsDeskProducts: an editor gets the products a walk-in can owe.
func TestPGRosterListsDeskProducts(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, credits, currency, applies_to) VALUES
		('Archived', 'drop-in', 1000, 1, 'EUR', 'all'),
		('Pack', 'pack', 18000, 10, 'EUR', 'all'),
		('Monthly', 'membership', 9000, NULL, 'EUR', 'all'),
		('Intro', 'intro', 3900, 3, 'EUR', 'all')`)
	seed(t, e, `UPDATE cb_products SET active = false WHERE name = 'Archived'`)
	session := bookFixture(t, e, 5)
	body, _ := rosterOf(t, session)
	list, _ := body["desk_products"].([]any)
	var names []string
	for _, v := range list {
		names = append(names, v.(map[string]any)["name"].(string))
	}
	if fmt.Sprint(names) != "[Intro Pack]" {
		t.Errorf("desk_products %v, want [Intro Pack]", names)
	}
	if want := count(t, e, `SELECT id FROM cb_products WHERE name = 'Intro'`); body["desk_default"] != float64(want) {
		t.Errorf("desk_default %v, want the intro %d", body["desk_default"], want)
	}
}

// TestPGRosterAttendees: the register shows each attendee's first name and the
// customer's last initial, and nothing for an anonymised customer.
func TestPGRosterAttendees(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	e.settings = `{"currency":"EUR"}`
	seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, currency, applies_to) VALUES ('Drop-in', 'drop-in', 1200, 'EUR', 'all')`)
	session := bookFixture(t, e, 10)
	party := func(name string, att ...attendee) int64 {
		c := addCustomer(t, e, true)
		seed(t, e, `UPDATE cb_customers SET name = $2 WHERE id = $1`, c, name)
		a := args(session, c)
		a.Attendees = att
		res := mustBook(t, a)
		if res.Reason != "booked" {
			t.Fatalf("%+v", res)
		}
		return res.BookingID
	}
	pat := party("Pat Lee", attendee{"Ana", "2010-01-01"}, attendee{"Bo", "2011-02-02"})
	one := party("Single")
	single := party("Cy Dee", attendee{"Eli", "2012-03-03"})
	hidden := party("Gus Fox", attendee{"Hal", "2013-04-04"})
	seed(t, e, `UPDATE cb_customers SET anonymised_at = now() WHERE id = (SELECT customer_id FROM cb_bookings WHERE id = $1)`, hidden)
	_, rows := rosterOf(t, session)
	for id, want := range map[int64]string{pat: "Ana L., Bo L.", one: "", single: "Eli D.", hidden: ""} {
		if got := rows[id]["attendees"]; got != want {
			t.Errorf("booking %d attendees %q, want %q", id, got, want)
		}
	}
	if rows[pat]["attendee_count"] != 2.0 || rows[pat]["pays_with"] != "Pay at desk 2 x EUR 12" {
		t.Errorf("party row %v", rows[pat])
	}
}

// TestPGRosterRegister: the register marks of a booking and the walk-ins show
// on the roster; a walk-in takes no place.
func TestPGRosterRegister(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	e.settings = `{"currency":"EUR"}`
	seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, currency, applies_to) VALUES ('Drop-in', 'drop-in', 1200, 'EUR', 'all')`)
	session := bookFixture(t, e, 10)
	c := addCustomer(t, e, true)
	seed(t, e, `UPDATE cb_customers SET name = 'Pat Lee' WHERE id = $1`, c)
	a := args(session, c)
	a.Attendees = []attendee{{"Ana", "2010-01-01"}}
	res := mustBook(t, a)
	if res.Reason != "booked" {
		t.Fatalf("%+v", res)
	}
	seed(t, e, `INSERT INTO cb_register (session_id, booking_id, attendee_id, mark)
		SELECT $1, $2, id, 'late' FROM cb_attendees WHERE booking_id = $2`, session, res.BookingID)
	seed(t, e, `INSERT INTO cb_register (session_id, walkin_name, mark) VALUES ($1, 'Sam K.', 'present')`, session)

	body, rows := rosterOf(t, session)
	reg, _ := rows[res.BookingID]["register"].([]any)
	if len(reg) != 1 || reg[0].(map[string]any)["name"] != "Ana" || reg[0].(map[string]any)["mark"] != "late" {
		t.Errorf("register %v", rows[res.BookingID]["register"])
	}
	walkins, _ := body["walkins"].([]any)
	if len(walkins) != 1 || walkins[0].(map[string]any)["name"] != "Sam K." || walkins[0].(map[string]any)["mark"] != "present" {
		t.Errorf("walkins %v", body["walkins"])
	}
	if got := body["session"].(map[string]any)["booked"]; got != 1.0 {
		t.Errorf("booked %v, want 1 (a walk-in takes no place)", got)
	}
}
