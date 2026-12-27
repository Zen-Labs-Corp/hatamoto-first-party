package main

import (
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"
)

func sell(t *testing.T, cust, product int64, method, key string) (int, map[string]any) {
	t.Helper()
	return adminPost(t, "/admin/customers/{id}/purchases", map[string]string{"id": fmt.Sprint(cust)}, asEditor,
		fmt.Sprintf(`{"product_id":%d,"method":%q,"desk_key":%q}`, product, method, key))
}

const saleKey = "sale-0123456789ab"

func TestPGDeskSalePack(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	pack := seedSyncedProduct(t, e, "pack", 18000)
	cust := addCustomer(t, e, true)
	seq := count(t, e, `SELECT spend_seq FROM cb_customers WHERE id = $1`, cust)
	code, body := sell(t, cust, pack, "cash", saleKey)
	if code != http.StatusOK || body["already"] == true || body["purchase_id"] == nil {
		t.Fatalf("%d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE customer_id = $1 AND product_id = $2 AND status = 'paid' AND method = 'cash'
		AND amount_cents = 18000 AND currency = 'EUR' AND credits = 3 AND validity_days = 30 AND desk_key = $3 AND paid_at IS NOT NULL`, cust, pack, saleKey); n != 1 {
		t.Error("the purchase is not as expected")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits k JOIN cb_purchases p ON p.id = k.purchase_id
		WHERE k.customer_id = $1 AND k.delta = 3 AND k.reason = 'purchase' AND k.booking_id IS NULL AND k.expires_at = p.paid_at + interval '30 days'`, cust); n != 1 {
		t.Error("the ledger row is not +3 purchase expiring paid_at + 30 days")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE action = 'desk_sale' AND actor_role = 'editor' AND actor_id = 'u-editor' AND ref_kind = 'purchase' AND detail = 'cash 18000 EUR'`); n != 1 {
		t.Error("the audit row is not as expected")
	}
	if n := count(t, e, `SELECT spend_seq FROM cb_customers WHERE id = $1`, cust); n != seq {
		t.Errorf("spend_seq %d, want %d: a sale spends nothing", n, seq)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue`); n != 0 {
		t.Error("a desk sale queued a mail")
	}
	// The price comes from the product, not the request: a card sale of an intro.
	intro := seedSyncedProduct(t, e, "intro", 3900)
	if code, body := sell(t, cust, intro, "card", "sale-intro-1234567"); code != http.StatusOK {
		t.Fatalf("intro: %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE product_id = $1 AND method = 'card' AND amount_cents = 3900`, intro); n != 1 {
		t.Error("the intro purchase is not as expected")
	}
}

// TestPGDeskSaleTwiceSameKey (ISC-2): ten clicks with one key make one sale.
func TestPGDeskSaleTwiceSameKey(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	pack := seedSyncedProduct(t, e, "pack", 18000)
	cust := addCustomer(t, e, true)
	var mu sync.Mutex
	fresh, already := 0, 0
	ids := map[float64]bool{}
	startTogether(10, func(int) {
		code, body := sell(t, cust, pack, "cash", saleKey)
		mu.Lock()
		defer mu.Unlock()
		if code != http.StatusOK || body["purchase_id"] == nil {
			t.Errorf("%d %v", code, body)
			return
		}
		ids[body["purchase_id"].(float64)] = true
		if body["already"] == true {
			already++
		} else {
			fresh++
		}
	})
	if fresh != 1 || already != 9 || len(ids) != 1 {
		t.Errorf("%d fresh, %d already, purchases %v", fresh, already, ids)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases`); n != 1 {
		t.Errorf("%d purchases, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE reason = 'purchase'`); n != 1 {
		t.Errorf("%d ledger rows, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE action = 'desk_sale'`); n != 1 {
		t.Errorf("%d audit rows, want 1", n)
	}
}

func TestPGDeskSaleRefusesMembership(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	cust := addCustomer(t, e, true)
	for _, kind := range []string{"membership", "drop-in"} {
		p := seedSyncedProduct(t, e, kind, 5000)
		if code, _ := sell(t, cust, p, "cash", "sale-"+kind+"-0123456"); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", kind, code)
		}
	}
	roomPack := seedSyncedProduct(t, e, "pack", 5000)
	seed(t, e, `UPDATE cb_products SET applies_to = 'room:1' WHERE id = $1`, roomPack)
	inactive := seedSyncedProduct(t, e, "pack", 5000)
	seed(t, e, `UPDATE cb_products SET active = false WHERE id = $1`, inactive)
	for name, p := range map[string]int64{"room pack": roomPack, "inactive pack": inactive, "unknown": 99999} {
		if code, _ := sell(t, cust, p, "cash", "sale-"+fmt.Sprint(p)+"-0123456"); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	if code, _ := sell(t, 99999, seedSyncedProduct(t, e, "pack", 100), "cash", "sale-unknown-cust-1"); code != http.StatusNotFound {
		t.Errorf("unknown customer: %d, want 404", code)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases`) + count(t, e, `SELECT count(*) FROM cb_credits`); n != 0 {
		t.Errorf("%d rows written by refused sales", n)
	}
}

func TestPGDeskSaleIntroUsed(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	intro := seedSyncedProduct(t, e, "intro", 3900)
	used, visited := addCustomer(t, e, true), addCustomer(t, e, true)
	if code, _ := sell(t, used, intro, "cash", "sale-first-0123456"); code != http.StatusOK {
		t.Fatal(code)
	}
	if code, body := sell(t, used, intro, "cash", "sale-second-012345"); code != http.StatusConflict {
		t.Errorf("second intro: %d %v, want 409", code, body)
	}
	// A customer who has been to a class is not a first visit.
	session := bookFixture(t, e, 5)
	seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source)
		SELECT id, $2, starts_at, ends_at, 'attended', 'desk' FROM cb_sessions WHERE id = $1`, session, visited)
	if code, _ := sell(t, visited, intro, "cash", "sale-visited-01234"); code != http.StatusConflict {
		t.Errorf("past booking: %d, want 409", code)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases`); n != 1 {
		t.Errorf("%d purchases, want 1", n)
	}
}

// TestPGDeskSaleIntroCountsOnline: a desk intro sale uses up the offer for
// pay's checkout too.
func TestPGDeskSaleIntroCountsOnline(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	intro := seedSyncedProduct(t, e, "intro", 3900)
	cust := addCustomer(t, e, true)
	verify(t, e, cust)
	if code, body := sell(t, cust, intro, "card", saleKey); code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	if res := mustStart(t, intro, cust, 0); res.Reason != "intro" {
		t.Errorf("online intro after a desk intro: %+v", res)
	}
}

// openDeskBooking books cust onto a new session starting in hours, at the
// desk, naming product (0: none), and returns the booking.
func openDeskBooking(t *testing.T, e *pgEnvT, cust, product int64, hours int) int64 {
	t.Helper()
	session := seedSession(t, e, "c1", 5, time.Now().Add(time.Duration(hours)*time.Hour).Truncate(time.Minute))
	a := args(session, cust)
	a.DeskProduct = product
	res := mustBook(t, a)
	if res.Reason != "booked" || res.Source != "desk" {
		t.Fatalf("%+v", res)
	}
	return res.BookingID
}

func settledOf(t *testing.T, e *pgEnvT, booking int64) bool {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND purchase_id IS NOT NULL`, booking) == 1
}

// TestPGDeskSaleSettlesTheIntroWalkin: a walk-in names the intro, is checked in
// and the intro is then recorded as a sale: the sale pays that booking.
func TestPGDeskSaleSettlesTheIntroWalkin(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20) ON CONFLICT ON CONSTRAINT cb_rooms_name_key DO NOTHING`)
	intro := seedSyncedProduct(t, e, "intro", 3900)
	cust := addCustomer(t, e, true)
	booking := openDeskBooking(t, e, cust, intro, 2)
	seed(t, e, `UPDATE cb_bookings SET status = 'attended' WHERE id = $1`, booking)
	seq := count(t, e, `SELECT spend_seq FROM cb_customers WHERE id = $1`, cust)
	code, body := sell(t, cust, intro, "cash", saleKey)
	if code != http.StatusOK || body["settled"] != float64(1) {
		t.Fatalf("%d %v, want 200 settled 1", code, body)
	}
	sale := count(t, e, `SELECT id FROM cb_purchases WHERE desk_key = $1`, saleKey)
	if got := count(t, e, `SELECT COALESCE(purchase_id, 0) FROM cb_bookings WHERE id = $1`, booking); got != sale {
		t.Errorf("booking purchase %d, want %d", got, sale)
	}
	if got := count(t, e, `SELECT sum(delta) FROM cb_credits WHERE purchase_id = $1`, sale); got != 2 {
		t.Errorf("ledger of the sale sums to %d, want 2 (+3, -1)", got)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits k JOIN cb_purchases p ON p.id = k.purchase_id
		WHERE k.booking_id = $1 AND k.delta = -1 AND k.reason = 'booking' AND k.expires_at = p.paid_at + interval '30 days'`, booking); n != 1 {
		t.Error("no -1 booking row with the lot's expiry")
	}
	if got := count(t, e, `SELECT spend_seq FROM cb_customers WHERE id = $1`, cust); got != seq+1 {
		t.Errorf("spend_seq %d, want %d", got, seq+1)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE action = 'desk_paid' AND ref_id = $1 AND detail = 'cash sale'`, booking); n != 1 {
		t.Error("no desk_paid audit row")
	}
	_, rows := rosterOf(t, count(t, e, `SELECT session_id FROM cb_bookings WHERE id = $1`, booking))
	if got := rows[booking]["pays_with"]; got != "Paid at desk (cash)" {
		t.Errorf("roster says %v", got)
	}
}

// TestPGDeskSaleSettlesWithinCredits: two credits pay the two earliest of three.
func TestPGDeskSaleSettlesWithinCredits(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20) ON CONFLICT ON CONSTRAINT cb_rooms_name_key DO NOTHING`)
	pack := seedSyncedProduct(t, e, "pack", 12000)
	seed(t, e, `UPDATE cb_products SET credits = 2 WHERE id = $1`, pack)
	cust := addCustomer(t, e, true)
	late := openDeskBooking(t, e, cust, 0, 96)
	first := openDeskBooking(t, e, cust, 0, 24)
	second := openDeskBooking(t, e, cust, 0, 48)
	code, body := sell(t, cust, pack, "card", saleKey)
	if code != http.StatusOK || body["settled"] != float64(2) {
		t.Fatalf("%d %v, want settled 2", code, body)
	}
	if !settledOf(t, e, first) || !settledOf(t, e, second) || settledOf(t, e, late) {
		t.Error("the two earliest bookings should be settled, the latest not")
	}
	if got := balance(t, e, cust); got != 0 {
		t.Errorf("balance %d, want 0 (+2, -2)", got)
	}
}

func TestPGDeskSaleSettleRules(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20) ON CONFLICT ON CONSTRAINT cb_rooms_name_key DO NOTHING`)
	dropIn := seedSyncedProduct(t, e, "drop-in", 2200)
	cases := []struct {
		name  string
		setup func(pack, cust int64) (booking int64)
	}{
		{"category pack, booking names another product", func(pack, cust int64) int64 {
			seed(t, e, `UPDATE cb_products SET applies_to = 'category:x' WHERE id = $1`, pack)
			return openDeskBooking(t, e, cust, dropIn, 24)
		}},
		{"category pack, booking names none", func(pack, cust int64) int64 {
			seed(t, e, `UPDATE cb_products SET applies_to = 'category:x' WHERE id = $1`, pack)
			return openDeskBooking(t, e, cust, 0, 24)
		}},
		{"after the validity", func(pack, cust int64) int64 {
			seed(t, e, `UPDATE cb_products SET validity_days = 1 WHERE id = $1`, pack)
			return openDeskBooking(t, e, cust, 0, 72)
		}},
		{"no-show", func(pack, cust int64) int64 {
			b := openDeskBooking(t, e, cust, 0, 24)
			seed(t, e, `UPDATE cb_bookings SET status = 'no_show' WHERE id = $1`, b)
			return b
		}},
		{"already paid", func(pack, cust int64) int64 {
			b := openDeskBooking(t, e, cust, 0, 24)
			seed(t, e, `INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, paid_at, credits)
				VALUES ($1, $2, 2200, 'EUR', 'cash', 'paid', now(), 1)`, cust, dropIn)
			seed(t, e, `UPDATE cb_bookings SET purchase_id = (SELECT max(id) FROM cb_purchases) WHERE id = $1`, b)
			return b
		}},
		{"another customer's", func(pack, cust int64) int64 {
			return openDeskBooking(t, e, addCustomer(t, e, true), 0, 24)
		}},
		{"booked and over", func(pack, cust int64) int64 {
			b := openDeskBooking(t, e, cust, 0, 24)
			seed(t, e, `UPDATE cb_sessions SET starts_at = now() - interval '3 hours', ends_at = now() - interval '2 hours' WHERE id = (SELECT session_id FROM cb_bookings WHERE id = $1)`, b)
			seed(t, e, `UPDATE cb_bookings SET starts_at = now() - interval '3 hours', ends_at = now() - interval '2 hours' WHERE id = $1`, b)
			return b
		}},
	}
	for i, c := range cases {
		pack := seedSyncedProduct(t, e, "pack", 18000)
		cust := addCustomer(t, e, true)
		booking := c.setup(pack, cust)
		code, body := sell(t, cust, pack, "cash", fmt.Sprintf("sale-rules-%07d", i))
		if code != http.StatusOK || body["settled"] != float64(0) {
			t.Errorf("%s: %d %v, want 200 settled 0", c.name, code, body)
		}
		if c.name != "already paid" && settledOf(t, e, booking) {
			t.Errorf("%s: the booking was settled", c.name)
		}
		if c.name == "already paid" && count(t, e, `SELECT count(*) FROM cb_credits WHERE booking_id = $1`, booking) != 0 {
			t.Errorf("%s: a ledger row was written for it", c.name)
		}
	}
}

// TestPGDeskSaleRepeatSettlesOnce: the same key twice settles on the first only.
func TestPGDeskSaleRepeatSettlesOnce(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20) ON CONFLICT ON CONSTRAINT cb_rooms_name_key DO NOTHING`)
	pack := seedSyncedProduct(t, e, "pack", 18000)
	seed(t, e, `UPDATE cb_products SET credits = 2 WHERE id = $1`, pack)
	cust := addCustomer(t, e, true)
	a, b, c := openDeskBooking(t, e, cust, 0, 24), openDeskBooking(t, e, cust, 0, 48), openDeskBooking(t, e, cust, 0, 72)
	if code, body := sell(t, cust, pack, "cash", saleKey); code != http.StatusOK || body["settled"] != float64(2) {
		t.Fatalf("first: %d %v", code, body)
	}
	code, body := sell(t, cust, pack, "cash", saleKey)
	if code != http.StatusOK || body["already"] != true || (body["settled"] != nil && body["settled"] != float64(0)) {
		t.Fatalf("repeat: %d %v", code, body)
	}
	if settledOf(t, e, c) {
		t.Error("the repeat settled the third booking")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases`); n != 1 {
		t.Errorf("%d purchases, want 1", n)
	}
	for _, id := range []int64{a, b} {
		if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE booking_id = $1 AND delta = -1`, id); n != 1 {
			t.Errorf("booking %d has %d -1 rows, want 1", id, n)
		}
	}
}

// TestPGDeskSaleSettlesPartyPerAttendee: a desk booking of three people costs
// three credits; a lot too small for the party, or an intro, settles nothing.
func TestPGDeskSaleSettlesPartyPerAttendee(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20) ON CONFLICT ON CONSTRAINT cb_rooms_name_key DO NOTHING`)
	party := func(cust int64, hours int) int64 {
		session := seedSession(t, e, "c1", 5, time.Now().Add(time.Duration(hours)*time.Hour).Truncate(time.Minute))
		a := args(session, cust)
		a.Attendees = []attendee{{"Ana", "2010-01-01"}, {"Bo", "2011-02-02"}, {"Cy", "2012-03-03"}}
		res := mustBook(t, a)
		if res.Reason != "booked" || res.Source != "desk" {
			t.Fatalf("%+v", res)
		}
		return res.BookingID
	}
	small := seedSyncedProduct(t, e, "pack", 12000)
	seed(t, e, `UPDATE cb_products SET credits = 2 WHERE id = $1`, small)
	intro := seedSyncedProduct(t, e, "intro", 3900)
	cust := addCustomer(t, e, true)
	b := party(cust, 24)
	if code, body := sell(t, cust, small, "cash", saleKey); code != http.StatusOK || body["settled"] != float64(0) || settledOf(t, e, b) {
		t.Fatalf("a 2-credit pack settled a party of 3: %d %v", code, body)
	}
	if code, body := sell(t, cust, intro, "cash", "sale-intro-1234567"); code != http.StatusOK || body["settled"] != float64(0) || settledOf(t, e, b) {
		t.Fatalf("an intro settled a party of 3: %d %v", code, body)
	}
	big := seedSyncedProduct(t, e, "pack", 30000)
	seed(t, e, `UPDATE cb_products SET credits = 5 WHERE id = $1`, big)
	if code, body := sell(t, cust, big, "cash", "sale-big-0123456789"); code != http.StatusOK || body["settled"] != float64(1) {
		t.Fatalf("%d %v, want settled 1", code, body)
	}
	if !settledOf(t, e, b) {
		t.Error("the party booking is not settled")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE booking_id = $1 AND delta = -3 AND reason = 'booking'`, b); n != 1 {
		t.Error("the party booking did not spend 3 credits")
	}
	if n := count(t, e, `SELECT coalesce(sum(delta), 0) FROM cb_credits k JOIN cb_purchases p ON p.id = k.purchase_id WHERE p.product_id = $1`, big); n != 2 {
		t.Errorf("the big lot nets %d, want 2", n)
	}
}
