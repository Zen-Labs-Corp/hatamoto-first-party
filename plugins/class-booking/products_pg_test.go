package main

import (
	"fmt"
	"testing"
	"time"
)

// seedSyncedProduct inserts an active product with a Stripe Price made for its
// current price, and returns its id.
func seedSyncedProduct(t *testing.T, e *pgEnvT, kind string, cents int) int64 {
	t.Helper()
	mode := "once"
	if kind == "membership" {
		mode = "month"
	}
	credits, validity := "NULL", "NULL"
	switch kind {
	case "drop-in":
		credits = "1"
	case "pack", "intro":
		credits, validity = "3", "30"
	}
	seed(t, e, fmt.Sprintf(`INSERT INTO cb_products (name, kind, credits, validity_days, price_cents, currency, stripe_product_id, stripe_price_id, stripe_price_key)
		VALUES ('Sample '||$1::text, $1, %s, %s, $2, 'EUR', 'prod_x', 'price_x', $3)`, credits, validity), kind, cents, fmt.Sprintf("%d:EUR:%s", cents, mode))
	return count(t, e, `SELECT max(id) FROM cb_products`)
}

// verify marks the customer's email as verified.
func verify(t *testing.T, e *pgEnvT, cust int64) {
	t.Helper()
	seed(t, e, `UPDATE cb_customers SET signed_in_at = now() WHERE id = $1`, cust)
}

func pgSettings() settings {
	s := defaultSettings()
	s.TermsVersion = 1
	return s
}

func mustStart(t *testing.T, product, cust, session int64) checkoutStart {
	t.Helper()
	res, err := startCheckout(product, cust, session, "", pgSettings())
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestPGIntroRefusedSecondPurchase(t *testing.T) {
	e := openPG(t)
	intro := seedSyncedProduct(t, e, "intro", 3900)
	c := addCustomer(t, e, true)
	verify(t, e, c)
	seed(t, e, `INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, paid_at) VALUES ($1, $2, 3900, 'EUR', 'stripe', 'paid', now())`, c, intro)
	if res := mustStart(t, intro, c, 0); res.Reason != "intro" {
		t.Errorf("paid intro, second purchase: %+v", res)
	}
	seed(t, e, `UPDATE cb_purchases SET status = 'refunded'`)
	if res := mustStart(t, intro, c, 0); res.Reason != "intro" {
		t.Errorf("refunded intro: %+v", res)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE status = 'pending'`); n != 0 {
		t.Errorf("%d pending rows for a refused intro", n)
	}
}

func TestPGIntroRefusedPendingOpen(t *testing.T) {
	e := openPG(t)
	intro := seedSyncedProduct(t, e, "intro", 3900)
	c := addCustomer(t, e, true)
	verify(t, e, c)
	if res := mustStart(t, intro, c, 0); res.Reason != "ok" || res.PurchaseID == 0 {
		t.Fatalf("first start: %+v", res)
	}
	if res := mustStart(t, intro, c, 0); res.Reason != "intro" {
		t.Errorf("a second start while the first is pending: %+v", res)
	}
	// An abandoned start older than 35 minutes no longer counts.
	seed(t, e, `UPDATE cb_purchases SET created_at = now() - interval '40 minutes'`)
	if res := mustStart(t, intro, c, 0); res.Reason != "ok" {
		t.Errorf("an old pending start: %+v", res)
	}
}

func TestPGIntroRefusedPastBooking(t *testing.T) {
	e := openPG(t)
	intro := seedSyncedProduct(t, e, "intro", 3900)
	s := bookFixture(t, e, 5)
	for _, status := range []string{"attended", "no_show", "late_cancelled"} {
		c := addCustomer(t, e, true)
		verify(t, e, c)
		seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source)
			SELECT id, $2, starts_at, ends_at, $3, 'desk' FROM cb_sessions WHERE id = $1`, s, c, status)
		if res := mustStart(t, intro, c, 0); res.Reason != "intro" {
			t.Errorf("%s booking: %+v", status, res)
		}
	}
	c := addCustomer(t, e, true)
	verify(t, e, c)
	seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source)
		SELECT id, $2, now() - interval '3 hours', now() - interval '2 hours', 'booked', 'desk' FROM cb_sessions WHERE id = $1`, s, c)
	if res := mustStart(t, intro, c, 0); res.Reason != "intro" {
		t.Errorf("a booked class in the past: %+v", res)
	}
}

func TestPGIntroRefusedNotVerified(t *testing.T) {
	e := openPG(t)
	intro := seedSyncedProduct(t, e, "intro", 3900)
	c := addCustomer(t, e, true) // never signed in: signed_in_at is NULL
	if res := mustStart(t, intro, c, 0); res.Reason != "intro" {
		t.Errorf("unverified email: %+v", res)
	}
}

func TestPGIntroAllowedFirstVisit(t *testing.T) {
	e := openPG(t)
	intro := seedSyncedProduct(t, e, "intro", 3900)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	verify(t, e, c)
	seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source)
		SELECT id, $2, starts_at, ends_at, 'booked', 'desk' FROM cb_sessions WHERE id = $1`, s, c)
	s2 := seedSession(t, e, "c2", 5, time.Now().Add(72*time.Hour).Truncate(time.Minute))
	if res := mustStart(t, intro, c, s2); res.Reason != "ok" {
		t.Errorf("a customer with a future class only: %+v", res)
	}
	if used, err := introUsed(c); err != nil || !used {
		t.Errorf("introUsed after starting the intro: %v %v", used, err) // the pending purchase counts
	}
}

func TestPGIntroDeskSaleCounts(t *testing.T) {
	e := openPG(t)
	intro := seedSyncedProduct(t, e, "intro", 3900)
	c := addCustomer(t, e, true)
	verify(t, e, c)
	seed(t, e, `INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, paid_at) VALUES ($1, $2, 3900, 'EUR', 'cash', 'paid', now())`, c, intro)
	if res := mustStart(t, intro, c, 0); res.Reason != "intro" {
		t.Errorf("a desk sale of the intro: %+v", res)
	}
	if used, err := introUsed(c); err != nil || !used {
		t.Errorf("introUsed: %v %v", used, err)
	}
	other := addCustomer(t, e, true)
	if used, err := introUsed(other); err != nil || used {
		t.Errorf("introUsed of another customer: %v %v", used, err)
	}
}

func TestPGCheckoutRefusesProduct(t *testing.T) {
	e := openPG(t)
	c := addCustomer(t, e, true)
	verify(t, e, c)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	stale := seedSyncedProduct(t, e, "pack", 10000)
	seed(t, e, `UPDATE cb_products SET price_cents = 11000 WHERE id = $1`, stale)
	noPrice := seedSyncedProduct(t, e, "pack", 10000)
	seed(t, e, `UPDATE cb_products SET stripe_price_id = NULL WHERE id = $1`, noPrice)
	archived := seedSyncedProduct(t, e, "pack", 10000)
	seed(t, e, `UPDATE cb_products SET active = false WHERE id = $1`, archived)
	room := seedSyncedProduct(t, e, "pack", 10000)
	seed(t, e, `UPDATE cb_products SET applies_to = 'room:1' WHERE id = $1`, room)
	for name, id := range map[string]int64{"stale": stale, "no price": noPrice, "archived": archived, "room": room, "unknown": 999999} {
		if res := mustStart(t, id, c, 0); res.Reason != "product" {
			t.Errorf("%s: %+v", name, res)
		}
	}
	if res := mustStart(t, pack, c, 0); res.Reason != "ok" || res.PriceID != "price_x" || res.Kind != "pack" {
		t.Errorf("good product: %+v", res)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases`); n != 1 {
		t.Errorf("%d purchases, want 1", n)
	}
}

func TestPriceKeySQLMatchesGo(t *testing.T) {
	e := openPG(t)
	for _, p := range []product{
		{PriceCents: 1900, Currency: "EUR", Kind: "drop-in"}, {PriceCents: 11900, Currency: "EUR", Kind: "membership"},
		{PriceCents: 3900, Currency: "USD", Kind: "intro"}, {PriceCents: 100, Currency: "JPY", Kind: "pack"},
	} {
		seed(t, e, `INSERT INTO cb_products (name, kind, price_cents, currency) VALUES ('k', $1, $2, $3)`, p.Kind, p.PriceCents, p.Currency)
		var got string
		if err := dbJSON(`SELECT to_jsonb(`+priceKeySQL+`) FROM cb_products pr WHERE pr.id = (SELECT max(id) FROM cb_products)`, &got); err != nil {
			t.Fatal(err)
		}
		if got != priceKey(p) {
			t.Errorf("SQL %q, Go %q", got, priceKey(p))
		}
	}
}

// Switching the Stripe key between test and live forgets the product and price
// ids once, so nothing made in the other mode is sold. A customer id of the
// other mode is kept but not used, and used again after a switch back.
func TestPGStripeModeSwitchResets(t *testing.T) {
	e := openPG(t)
	c := addCustomer(t, e, true)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	test := stripeConfig{SecretKey: "sk_test_" + "abcdefghij1234", WebhookSecret: "whsec_" + "abcdefghij1234"}
	live := stripeConfig{SecretKey: "sk_live_" + "abcdefghij1234", WebhookSecret: "whsec_" + "abcdefghij1234"}
	ensureStripeMode(test) // first run: nothing recorded, ids of unknown origin go
	seed(t, e, `UPDATE cb_products SET stripe_product_id = 'prod_t', stripe_price_id = 'price_t', stripe_price_key = '10000:EUR:once' WHERE id = $1`, pack)
	seed(t, e, `UPDATE cb_customers SET stripe_customer_id = 'cus_test1', stripe_customer_mode = 'test' WHERE id = $1`, c)
	ensureStripeMode(test)
	if n := count(t, e, `SELECT count(*) FROM cb_products WHERE stripe_price_id = 'price_t' AND stripe_product_id = 'prod_t'`); n != 1 {
		t.Fatal("the same mode forgot the ids")
	}
	if res := mustStart(t, pack, c, 0); res.StripeCustomer != "cus_test1" {
		t.Errorf("the customer id of the current mode is not used: %+v", res)
	}
	ensureStripeMode(live)
	if n := count(t, e, `SELECT count(*) FROM cb_products WHERE stripe_price_id IS NULL AND stripe_product_id IS NULL AND stripe_price_key = ''`); n != 1 {
		t.Error("the product ids of the other mode are still stored")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_customers WHERE id = $1 AND stripe_customer_id = 'cus_test1'`, c); n != 1 {
		t.Error("the customer id of the other mode was deleted")
	}
	res := mustStart(t, pack, c, 0)
	if res.Reason != "product" {
		t.Errorf("a product synced in test mode sold under live keys: %+v", res)
	}
	if res.StripeCustomer != "" {
		t.Errorf("a test customer id is used under live keys: %q", res.StripeCustomer)
	}
	var row struct {
		Customer string `json:"stripe_customer"`
	}
	if err := dbJSON(portalCustomerSQL, &row, c); err != nil || row.Customer != "" {
		t.Errorf("the portal opens a customer of the other mode: %q %v", row.Customer, err)
	}
	ensureStripeMode(test)
	if err := dbJSON(portalCustomerSQL, &row, c); err != nil || row.Customer != "cus_test1" {
		t.Errorf("the customer id is gone after switching back: %q %v", row.Customer, err)
	}
}

// A grant in the current mode replaces a customer id made in the other mode, so
// the portal opens for a member who bought after a switch.
func TestPGGrantReplacesOtherModeCustomer(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	test := stripeConfig{SecretKey: "sk_test_" + "abcdefghij1234", WebhookSecret: "whsec_" + "abcdefghij1234"}
	live := stripeConfig{SecretKey: "sk_live_" + "abcdefghij1234", WebhookSecret: "whsec_" + "abcdefghij1234"}
	ensureStripeMode(test)
	seed(t, e, `UPDATE cb_customers SET stripe_customer_id = 'cus_test1', stripe_customer_mode = 'test' WHERE id = $1`, c)
	ensureStripeMode(live)
	pack := seedSyncedProduct(t, e, "pack", 10000)
	res, cs := startPaid(t, e, pack, c, s)
	mustGrant(t, grantIn{PurchaseID: res.PurchaseID, SessionID: cs, PaymentIntent: "pi_1", Customer: "cus_live1"})
	var row struct {
		Customer string `json:"stripe_customer"`
	}
	if err := dbJSON(portalCustomerSQL, &row, c); err != nil || row.Customer != "cus_live1" {
		t.Errorf("the live customer id was not stored: %q %v", row.Customer, err)
	}
}
