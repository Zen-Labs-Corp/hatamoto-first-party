package main

import (
	"fmt"
	"net/http"
	"sync"
	"testing"
)

// deskBookingFixture is a desk booking (no credit, no membership) of a new
// customer, and a drop-in at 22.00.
func deskBookingFixture(t *testing.T, e *pgEnvT) (session, cust, booking int64) {
	t.Helper()
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, currency, applies_to) VALUES ('Drop-in', 'drop-in', 2200, 'EUR', 'all')`)
	session = bookFixture(t, e, 5)
	cust = addCustomer(t, e, true)
	res := mustBook(t, args(session, cust))
	if res.Reason != "booked" || res.Source != "desk" {
		t.Fatalf("%+v", res)
	}
	return session, cust, res.BookingID
}

func paid(t *testing.T, booking int64, method string) (int, map[string]any) {
	t.Helper()
	return adminPost(t, "/admin/bookings/{id}/paid", map[string]string{"id": fmt.Sprint(booking)}, asEditor, fmt.Sprintf(`{"method":%q}`, method))
}

func TestPGDeskPaid(t *testing.T) {
	e := openPG(t)
	_, cust, booking := deskBookingFixture(t, e)
	seq := count(t, e, `SELECT spend_seq FROM cb_customers WHERE id = $1`, cust)
	if code, body := paid(t, booking, "card"); code != http.StatusOK || body["already"] == true {
		t.Fatalf("%d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases p JOIN cb_bookings b ON b.purchase_id = p.id
		WHERE b.id = $1 AND p.customer_id = $2 AND p.status = 'paid' AND p.method = 'card' AND p.amount_cents = 2200 AND p.currency = 'EUR' AND p.credits = 1 AND p.paid_at IS NOT NULL`, booking, cust); n != 1 {
		t.Error("the purchase is not as expected")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits k JOIN cb_bookings b ON b.purchase_id = k.purchase_id
		WHERE b.id = $1 AND ((k.delta = 1 AND k.reason = 'purchase' AND k.booking_id IS NULL) OR (k.delta = -1 AND k.reason = 'booking' AND k.booking_id = b.id))`, booking); n != 2 {
		t.Errorf("%d ledger rows, want +1 purchase and -1 booking", n)
	}
	if n := balance(t, e, cust); n != 0 {
		t.Errorf("balance %d, want 0", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND source = 'desk' AND status = 'booked'`, booking); n != 1 {
		t.Error("the booking changed source or status")
	}
	if n := count(t, e, `SELECT spend_seq FROM cb_customers WHERE id = $1`, cust); n != seq+1 {
		t.Errorf("spend_seq %d, want %d", n, seq+1)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE actor_role = 'editor' AND actor_id = 'u-editor' AND action = 'desk_paid' AND ref_kind = 'booking' AND ref_id = $1 AND detail = 'card 2200 EUR'`, booking); n != 1 {
		t.Error("the audit row is not as expected")
	}
}

// TestPGDeskPaidTwice (ISC-2): ten clicks at once make one purchase.
func TestPGDeskPaidTwice(t *testing.T) {
	e := openPG(t)
	_, _, booking := deskBookingFixture(t, e)
	var mu sync.Mutex
	fresh, already := 0, 0
	startTogether(10, func(int) {
		code, body := paid(t, booking, "cash")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case code == http.StatusOK && body["already"] == true:
			already++
		case code == http.StatusOK:
			fresh++
		default:
			t.Errorf("%d %v", code, body)
		}
	})
	if fresh != 1 || already != 9 {
		t.Errorf("%d fresh, %d already", fresh, already)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases`); n != 1 {
		t.Errorf("%d purchases, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits`); n != 2 {
		t.Errorf("%d ledger rows, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE action = 'desk_paid'`); n != 1 {
		t.Errorf("%d audit rows, want 1", n)
	}
}

// TestPGDeskPaidAnonymised: the booking of an anonymised customer is 404 and
// no purchase, ledger row, spend_seq bump or audit row is written.
func TestPGDeskPaidAnonymised(t *testing.T) {
	e := openPG(t)
	_, cust, booking := deskBookingFixture(t, e)
	seed(t, e, `UPDATE cb_customers SET anonymised_at = now() WHERE id = $1`, cust)
	seq := count(t, e, `SELECT spend_seq FROM cb_customers WHERE id = $1`, cust)
	if code, _ := paid(t, booking, "cash"); code != http.StatusNotFound {
		t.Errorf("%d, want 404", code)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases`) + count(t, e, `SELECT count(*) FROM cb_credits`) + count(t, e, `SELECT count(*) FROM cb_audit`); n != 0 {
		t.Errorf("%d rows written for an anonymised customer", n)
	}
	if n := count(t, e, `SELECT spend_seq FROM cb_customers WHERE id = $1`, cust); n != seq {
		t.Error("spend_seq moved")
	}
}

func TestPGDeskPaidNoProduct(t *testing.T) {
	e := openPG(t)
	_, _, booking := deskBookingFixture(t, e)
	seed(t, e, `UPDATE cb_products SET active = false`)
	if code, body := paid(t, booking, "cash"); code != http.StatusConflict || body["error"] != "Add a drop-in product first." {
		t.Errorf("%d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases`); n != 0 {
		t.Error("a purchase was made without a product")
	}
}

func TestPGDeskPaidNotDesk(t *testing.T) {
	e := openPG(t)
	session, _, _ := deskBookingFixture(t, e)
	packer := addCustomer(t, e, true)
	seedCredits(t, e, packer, 2, "", "all")
	credit := mustBook(t, args(session, packer))
	if credit.Source != "credit" {
		t.Fatalf("%+v", credit)
	}
	if code, _ := paid(t, credit.BookingID, "cash"); code != http.StatusConflict {
		t.Errorf("credit booking: %d, want 409", code)
	}
	if code, _ := paid(t, 99999, "cash"); code != http.StatusNotFound {
		t.Errorf("unknown booking: %d, want 404", code)
	}
}

// TestPGPaidThenStudioCancel (ISC-12): the studio cancels the class; a desk
// booking marked paid gets its class back, an unpaid one gets nothing.
func TestPGPaidThenStudioCancel(t *testing.T) {
	e := openPG(t)
	session, paidCust, paidBooking := deskBookingFixture(t, e)
	unpaidCust := addCustomer(t, e, true)
	if res := mustBook(t, args(session, unpaidCust)); res.Source != "desk" {
		t.Fatalf("%+v", res)
	}
	if code, body := paid(t, paidBooking, "cash"); code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	code, body := adminPost(t, "/admin/sessions/{id}/cancel", map[string]string{"id": fmt.Sprint(session)}, asOwner, "")
	if code != http.StatusOK || body["bookings"] != 2.0 || body["credits"] != 1.0 {
		t.Fatalf("studio cancel: %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE customer_id = $1 AND reason = 'session_cancelled' AND delta = 1`, paidCust); n != 1 {
		t.Errorf("%d session_cancelled credits for the paid booking, want 1", n)
	}
	if n := balance(t, e, paidCust); n != 1 {
		t.Errorf("balance %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE customer_id = $1`, unpaidCust); n != 0 {
		t.Errorf("%d ledger rows for the unpaid booking, want none", n)
	}
}

// deskNamedFixture is a desk booking that names a product; the catalogue is
// exactly the given products (name, kind, price, credits).
func deskNamedFixture(t *testing.T, e *pgEnvT, named string, products ...[4]any) (cust, booking int64) {
	t.Helper()
	withBookHost(t)
	for _, p := range products {
		seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, credits, currency, applies_to) VALUES ($1, $2, $3, $4, 'EUR', 'all')`, p[0], p[1], p[2], p[3])
	}
	session := bookFixture(t, e, 5)
	cust = addCustomer(t, e, true)
	a := args(session, cust)
	a.DeskProduct = count(t, e, `SELECT id FROM cb_products WHERE name = $1`, named)
	res := mustBook(t, a)
	if res.Reason != "booked" || res.Source != "desk" {
		t.Fatalf("%+v", res)
	}
	return cust, res.BookingID
}

// TestPGDeskPaidNamedIntro: the intro the booking names is the purchase, at its
// price and credits, with no drop-in product in the catalogue.
func TestPGDeskPaidNamedIntro(t *testing.T) {
	e := openPG(t)
	cust, booking := deskNamedFixture(t, e, "Intro", [4]any{"Intro", "intro", 3900, 3})
	if code, body := paid(t, booking, "cash"); code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases p JOIN cb_products pr ON pr.id = p.product_id
		WHERE p.customer_id = $1 AND pr.name = 'Intro' AND p.amount_cents = 3900 AND p.credits = 3 AND p.status = 'paid'`, cust); n != 1 {
		t.Error("the purchase is not the intro at its price and credits")
	}
	if n := balance(t, e, cust); n != 2 {
		t.Errorf("balance %d, want 2 (+3 purchase, -1 booking)", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE customer_id = $1 AND delta = 3 AND reason = 'purchase'`, cust); n != 1 {
		t.Error("no +3 purchase row")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE customer_id = $1 AND delta = -1 AND reason = 'booking' AND booking_id = $2`, cust, booking); n != 1 {
		t.Error("no -1 booking row")
	}
}

// TestPGDeskPaidNamedDropIn: of two drop-ins the named, dearer one is recorded;
// an archived named product still is.
func TestPGDeskPaidNamedDropIn(t *testing.T) {
	e := openPG(t)
	_, booking := deskNamedFixture(t, e, "Dearer", [4]any{"Cheaper", "drop-in", 2200, 1}, [4]any{"Dearer", "drop-in", 2500, 1})
	seed(t, e, `UPDATE cb_products SET active = false WHERE name = 'Dearer'`)
	if code, body := paid(t, booking, "card"); code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases p JOIN cb_products pr ON pr.id = p.product_id WHERE pr.name = 'Dearer' AND p.amount_cents = 2500`); n != 1 {
		t.Error("the purchase is not the named drop-in at 25.00")
	}
}

// TestPGDeskPaidParty: a desk booking for two owes twice the price and gets two
// credits and a -2 booking row.
func TestPGDeskPaidParty(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, currency, applies_to) VALUES ('Drop-in', 'drop-in', 2200, 'EUR', 'all')`)
	session := bookFixture(t, e, 5)
	cust := addCustomer(t, e, true)
	a := args(session, cust)
	a.Attendees = []attendee{{"Ana", "2010-01-01"}, {"Bo", "2011-02-02"}}
	res := mustBook(t, a)
	if res.Reason != "booked" || res.Source != "desk" {
		t.Fatalf("%+v", res)
	}
	if code, body := paid(t, res.BookingID, "cash"); code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases p JOIN cb_bookings b ON b.purchase_id = p.id WHERE b.id = $1 AND p.amount_cents = 4400 AND p.credits = 2`, res.BookingID); n != 1 {
		t.Error("the purchase is not twice the drop-in")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits k JOIN cb_bookings b ON b.purchase_id = k.purchase_id
		WHERE b.id = $1 AND ((k.delta = 2 AND k.reason = 'purchase') OR (k.delta = -2 AND k.reason = 'booking' AND k.booking_id = b.id))`, res.BookingID); n != 2 {
		t.Errorf("%d ledger rows, want +2 and -2", n)
	}
	if n := balance(t, e, cust); n != 0 {
		t.Errorf("balance %d, want 0", n)
	}
}
