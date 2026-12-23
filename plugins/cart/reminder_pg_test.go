package main

import "testing"

// These tests need a real Postgres (CART_TEST_DATABASE_URL, see pghost_test.go)
// and skip without one.

// seedReminder gives the order's cart a reminder row.
func seedReminder(t *testing.T, e *pgEnvT, cart string, unsubscribed bool) {
	t.Helper()
	seed(t, e, `INSERT INTO carts (id, created_at, updated_at) VALUES ($1, now(), now())`, cart)
	seed(t, e, `INSERT INTO reminders (cart_id, email, consent_at, sent_at, unsubscribed_at) VALUES ($1, 'a@example.test', now(), now(), CASE WHEN $2::boolean THEN now() END)`, cart, unsubscribed)
}

func TestPGPaymentDeletesTheCartReminder(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO variants (product_id, key, option1) VALUES ('pp', 'v', 'v')`)
	seedStock(t, e, "pp", "v", 10)
	id, o := digitalOrder(t, line("pp", "v", 1))
	seedReminder(t, e, o.CartID, false)
	if got, err := sellOrder(paidFor(id)); err != nil || got != outcomeSold {
		t.Fatalf("sell = %q %v", got, err)
	}
	if n := count(t, e, `SELECT count(*) FROM reminders`); n != 0 {
		t.Errorf("reminders after the sale = %d, want 0", n)
	}
}

func TestPGPaidShortDeletesTheCartReminder(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO variants (product_id, key, option1) VALUES ('pp', 'v', 'v')`)
	seedStock(t, e, "pp", "v", 10)
	id, o := digitalOrder(t, line("pp", "v", 1))
	seedReminder(t, e, o.CartID, false)
	seed(t, e, `UPDATE orders SET status = 'expired', hold_state = 'released' WHERE id = $1`, id)
	if changed, err := markPaidShort(paidFor(id)); err != nil || !changed {
		t.Fatalf("paid short = %v %v", changed, err)
	}
	if n := count(t, e, `SELECT count(*) FROM reminders`); n != 0 {
		t.Errorf("reminders after paid_short = %d, want 0", n)
	}
}

// An unsubscribe outlives the payment, so the address is still skipped.
func TestPGPaymentKeepsAnUnsubscribe(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO variants (product_id, key, option1) VALUES ('pp', 'v', 'v')`)
	seedStock(t, e, "pp", "v", 10)
	id, o := digitalOrder(t, line("pp", "v", 1))
	seedReminder(t, e, o.CartID, true)
	if _, err := sellOrder(paidFor(id)); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM reminders WHERE unsubscribed_at IS NOT NULL`); n != 1 {
		t.Errorf("unsubscribed rows = %d, want 1", n)
	}
}

// A ticked checkout stores the consent time and an unticked one stores none.
func TestPGReserveStoresTheRemindConsent(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO variants (product_id, key, option1) VALUES ('pp', 'v', 'v')`)
	seedStock(t, e, "pp", "v", 10)
	for _, ticked := range []bool{false, true} {
		o := orderFor(t, line("pp", "v", 1))
		o.RemindConsent = ticked
		id, err := reserveOrder(o)
		if err != nil {
			t.Fatal(err)
		}
		if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND (remind_consent_at IS NOT NULL) = $2`, id, ticked); n != 1 {
			t.Errorf("ticked %v: consent stored the wrong way", ticked)
		}
	}
}
