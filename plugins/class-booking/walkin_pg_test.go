package main

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

func walkin(t *testing.T, session, cust int64, anyway bool, owner bool) (int, map[string]any) {
	t.Helper()
	u := asEditor
	if owner {
		u = asOwner
	}
	return adminPost(t, "/admin/sessions/{id}/walkin", map[string]string{"id": fmt.Sprint(session)}, u,
		fmt.Sprintf(`{"customer_id":%d,"add_anyway":%v}`, cust, anyway))
}

// customerNoTerms is a customer who never accepted the terms.
func customerNoTerms(t *testing.T, e *pgEnvT) int64 { return addCustomer(t, e, false) }

func TestPGWalkinNoTerms(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	session := bookFixture(t, e, 5)
	cust := customerNoTerms(t, e)
	code, body := walkin(t, session, cust, false, false)
	if code != http.StatusOK || body["source"] != "desk" || body["first_class"] != true {
		t.Fatalf("%d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE action = 'walkin' AND actor_role = 'editor' AND actor_id = 'u-editor' AND ref_kind = 'booking' AND detail = ''`); n != 1 {
		t.Error("no walkin audit row")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'booked'`); n != 1 {
		t.Errorf("%d booked mails queued, want 1", n)
	}
}

// TestPGWalkinFarAhead: the desk ignores the booking horizon.
func TestPGWalkinFarAhead(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20)`)
	session := seedSession(t, e, "c1", 5, time.Now().Add(90*24*time.Hour))
	if code, body := walkin(t, session, addCustomer(t, e, true), false, false); code != http.StatusOK {
		t.Errorf("%d %v", code, body)
	}
}

func TestPGWalkinStartedClass(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	started := bookFixture(t, e, 5)
	seed(t, e, `UPDATE cb_sessions SET starts_at = now() - interval '30 minutes', ends_at = now() + interval '30 minutes' WHERE id = $1`, started)
	if code, body := walkin(t, started, addCustomer(t, e, true), false, false); code != http.StatusOK {
		t.Errorf("started class: %d %v", code, body)
	}
	ended := bookFixture(t, e, 5)
	seed(t, e, `UPDATE cb_sessions SET starts_at = now() - interval '90 minutes', ends_at = now() - interval '30 minutes' WHERE id = $1`, ended)
	if code, body := walkin(t, ended, addCustomer(t, e, true), false, false); code != http.StatusConflict {
		t.Errorf("ended class: %d %v, want 409", code, body)
	}
	cancelled := bookFixture(t, e, 5)
	seed(t, e, `UPDATE cb_sessions SET status = 'cancelled' WHERE id = $1`, cancelled)
	if code, _ := walkin(t, cancelled, addCustomer(t, e, true), false, false); code != http.StatusConflict {
		t.Errorf("cancelled class: %d, want 409", code)
	}
	if code, _ := walkin(t, 99999, addCustomer(t, e, true), false, false); code != http.StatusNotFound {
		t.Errorf("unknown class: %d, want 404", code)
	}
}

// TestPGWalkinAddAnyway (ISC-5).
func TestPGWalkinAddAnyway(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	session := bookFixture(t, e, 2)
	seedBooking(t, e, session, "booked", "")
	seedBooking(t, e, session, "booked", "")
	guest := addCustomer(t, e, true)
	if code, body := walkin(t, session, guest, false, true); code != http.StatusConflict || body["full"] != true {
		t.Fatalf("full class: %d %v", code, body)
	}
	if code, _ := walkin(t, session, guest, true, false); code != http.StatusForbidden {
		t.Errorf("editor add anyway: %d, want 403", code)
	}
	seq := count(t, e, `SELECT claim_seq FROM cb_sessions WHERE id = $1`, session)
	code, body := walkin(t, session, guest, true, true)
	if code != http.StatusOK || body["booking_id"] == nil {
		t.Fatalf("owner add anyway: %d %v", code, body)
	}
	if got := count(t, e, `SELECT `+takenExpr+` FROM cb_sessions s WHERE s.id = $1`, session); got != 3 {
		t.Errorf("taken %d, want capacity + 1", got)
	}
	if got := count(t, e, `SELECT claim_seq FROM cb_sessions WHERE id = $1`, session); got != seq+1 {
		t.Errorf("claim_seq %d, want %d", got, seq+1)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE action = 'walkin' AND actor_role = 'owner' AND detail = 'over_capacity'`); n != 1 {
		t.Error("no over_capacity audit row")
	}
	// The class is over capacity: a second add anyway still works, a plain walk-in does not.
	if code, _ := walkin(t, session, addCustomer(t, e, true), false, true); code != http.StatusConflict {
		t.Errorf("plain walk-in over capacity: %d, want 409", code)
	}
}

// TestPGWalkinTwice (ISC-2): the second click is 200 already and writes nothing.
func TestPGWalkinTwice(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	session := bookFixture(t, e, 5)
	cust := addCustomer(t, e, true)
	if code, _ := walkin(t, session, cust, false, false); code != http.StatusOK {
		t.Fatal(code)
	}
	code, body := walkin(t, session, cust, false, false)
	if code != http.StatusOK || body["already"] != true {
		t.Errorf("second click: %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE action = 'walkin'`); n != 1 {
		t.Errorf("%d audit rows, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE session_id = $1`, session); n != 1 {
		t.Errorf("%d bookings, want 1", n)
	}
}

// TestPGWalkinAfterNoShowOrCheckin: a customer marked no-show or attended on a
// class is already on it; a walk-in must not book a second place or spend a
// second credit.
func TestPGWalkinAfterNoShowOrCheckin(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	for _, status := range []string{"no_show", "attended"} {
		session := bookFixture(t, e, 5)
		cust := addCustomer(t, e, true)
		seedCredits(t, e, cust, 10, "", "all")
		booking := deskBooked(t, e, session, cust)
		seed(t, e, `UPDATE cb_bookings SET status = $2 WHERE id = $1`, booking, status)
		rows, seq := count(t, e, `SELECT count(*) FROM cb_credits`), count(t, e, `SELECT claim_seq FROM cb_sessions WHERE id = $1`, session)
		code, body := walkin(t, session, cust, false, false)
		if code != http.StatusOK || body["already"] != true {
			t.Errorf("%s then walk-in: %d %v, want 200 already", status, code, body)
		}
		if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE session_id = $1`, session); n != 1 {
			t.Errorf("%s: %d bookings, want 1", status, n)
		}
		if n := count(t, e, `SELECT count(*) FROM cb_credits`); n != rows {
			t.Errorf("%s: ledger grew from %d to %d", status, rows, n)
		}
		if n := count(t, e, `SELECT claim_seq FROM cb_sessions WHERE id = $1`, session); n != seq {
			t.Errorf("%s: claim_seq moved", status)
		}
	}
}

// TestPGWalkinPaysWith: a membership is used before a credit, a credit before the desk.
func TestPGWalkinPaysWith(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	session := bookFixture(t, e, 5)
	member, packer, plain := addCustomer(t, e, true), addCustomer(t, e, true), addCustomer(t, e, true)
	seedMembership(t, e, member, 0, "", "all")
	seedCredits(t, e, member, 2, "", "all")
	seedCredits(t, e, packer, 2, "", "all")
	for cust, want := range map[int64]string{member: "membership", packer: "credit", plain: "desk"} {
		if code, body := walkin(t, session, cust, false, false); code != http.StatusOK || body["source"] != want {
			t.Errorf("customer %d: %d %v, want %s", cust, code, body, want)
		}
	}
	if n := balance(t, e, packer); n != 1 {
		t.Errorf("pack balance %d, want 1", n)
	}
	if n := balance(t, e, member); n != 2 {
		t.Errorf("member credits %d, want 2 untouched", n)
	}
}

// walkinNaming posts a walk-in that names a product (0: names none).
func walkinNaming(t *testing.T, session, cust, product int64) (int, map[string]any) {
	t.Helper()
	body := fmt.Sprintf(`{"customer_id":%d}`, cust)
	if product > 0 {
		body = fmt.Sprintf(`{"customer_id":%d,"product_id":%d}`, cust, product)
	}
	return adminPost(t, "/admin/sessions/{id}/walkin", map[string]string{"id": fmt.Sprint(session)}, asEditor, body)
}

func TestPGWalkinStoresTheNamedProduct(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, credits, currency, applies_to) VALUES ('Drop-in', 'drop-in', 2200, 1, 'EUR', 'all'), ('Pack', 'pack', 18000, 10, 'EUR', 'all')`)
	pack := count(t, e, `SELECT id FROM cb_products WHERE name = 'Pack'`)
	session := bookFixture(t, e, 5)
	cust := addCustomer(t, e, true)
	if code, body := walkinNaming(t, session, cust, pack); code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	if got := count(t, e, `SELECT desk_product_id FROM cb_bookings WHERE customer_id = $1`, cust); got != pack {
		t.Errorf("desk_product_id %d, want the pack %d", got, pack)
	}
}

// TestPGWalkinDefaultsToTheIntro: a studio with an intro, a pack and a
// membership but no drop-in still gets a priced walk-in.
func TestPGWalkinDefaultsToTheIntro(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, credits, currency, applies_to) VALUES
		('Intro', 'intro', 3900, 3, 'EUR', 'all'), ('Pack', 'pack', 18000, 10, 'EUR', 'all'), ('Monthly', 'membership', 9000, NULL, 'EUR', 'all')`)
	intro := count(t, e, `SELECT id FROM cb_products WHERE name = 'Intro'`)
	session := bookFixture(t, e, 5)
	cust := addCustomer(t, e, true)
	if code, body := walkinNaming(t, session, cust, 0); code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	if got := count(t, e, `SELECT desk_product_id FROM cb_bookings WHERE customer_id = $1`, cust); got != intro {
		t.Fatalf("desk_product_id %d, want the intro %d", got, intro)
	}
	booking := count(t, e, `SELECT id FROM cb_bookings WHERE customer_id = $1`, cust)
	if code, body := paid(t, booking, "cash"); code != http.StatusOK {
		t.Fatalf("paid: %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE customer_id = $1 AND product_id = $2 AND amount_cents = 3900`, cust, intro); n != 1 {
		t.Error("the purchase is not the intro at 39.00")
	}
}

func TestPGWalkinRefusesMembership(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, currency, applies_to) VALUES ('Monthly', 'membership', 9000, 'EUR', 'all')`)
	member := count(t, e, `SELECT id FROM cb_products WHERE name = 'Monthly'`)
	session := bookFixture(t, e, 5)
	if code, body := walkinNaming(t, session, addCustomer(t, e, true), member); code != http.StatusConflict {
		t.Fatalf("%d %v, want 409", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE session_id = $1`, session); n != 0 {
		t.Errorf("%d bookings, want 0", n)
	}
}

// seedUsedIntro gives the customer a paid intro purchase, which bars a second one.
func seedUsedIntro(t *testing.T, e *pgEnvT, cust, intro int64) {
	t.Helper()
	seed(t, e, `INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, paid_at) VALUES ($1, $2, 3900, 'EUR', 'cash', 'paid', now())`, cust, intro)
}

// TestPGWalkinUsedIntroNamed: the picker may name the intro for a member or a
// credit holder who has used it; they book from what they hold, not a 409.
func TestPGWalkinUsedIntroNamed(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, credits, currency, applies_to) VALUES
		('Intro', 'intro', 3900, 3, 'EUR', 'all'), ('Pack', 'pack', 18000, 10, 'EUR', 'all')`)
	intro := count(t, e, `SELECT id FROM cb_products WHERE name = 'Intro'`)
	session := bookFixture(t, e, 5)
	member, packer := addCustomer(t, e, true), addCustomer(t, e, true)
	seedMembership(t, e, member, 0, "", "all")
	seedCredits(t, e, packer, 2, "", "all")
	for cust, want := range map[int64]string{member: "membership", packer: "credit"} {
		seedUsedIntro(t, e, cust, intro)
		if code, body := walkinNaming(t, session, cust, intro); code != http.StatusOK || body["source"] != want {
			t.Errorf("customer %d: %d %v, want 200 %s", cust, code, body, want)
		}
	}
}

// TestPGWalkinReturningCustomerStoresThePack: nothing named, the intro used and
// no drop-in: the walk-in owes the cheapest pack.
func TestPGWalkinReturningCustomerStoresThePack(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, credits, currency, applies_to) VALUES
		('Intro', 'intro', 3900, 3, 'EUR', 'all'), ('Pack', 'pack', 18000, 10, 'EUR', 'all'), ('Monthly', 'membership', 9000, NULL, 'EUR', 'all')`)
	intro, pack := count(t, e, `SELECT id FROM cb_products WHERE name = 'Intro'`), count(t, e, `SELECT id FROM cb_products WHERE name = 'Pack'`)
	session := bookFixture(t, e, 5)
	cust := addCustomer(t, e, true)
	seedUsedIntro(t, e, cust, intro)
	for _, named := range []int64{0, intro} {
		if named == intro {
			session = bookFixture(t, e, 5)
		}
		if code, body := walkinNaming(t, session, cust, named); code != http.StatusOK {
			t.Fatalf("named %d: %d %v", named, code, body)
		}
		if got := count(t, e, `SELECT desk_product_id FROM cb_bookings WHERE customer_id = $1 AND session_id = $2`, cust, session); got != pack {
			t.Errorf("named %d: desk_product_id %d, want the pack %d", named, got, pack)
		}
	}
}
