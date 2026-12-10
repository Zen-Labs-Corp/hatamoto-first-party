package main

import (
	"testing"
	"time"
)

func TestPGPruneWebhookEvents(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO cb_webhook_events (id, type, received_at) VALUES ('evt_old', 'invoice.paid', now() - interval '91 days'), ('evt_new', 'invoice.paid', now() - interval '89 days')`)
	pruneWebhookEvents()
	if n := count(t, e, `SELECT count(*) FROM cb_webhook_events WHERE id = 'evt_old'`); n != 0 {
		t.Error("the 91-day row stayed")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_webhook_events WHERE id = 'evt_new'`); n != 1 {
		t.Error("the 89-day row was deleted")
	}
}

func lotBalance(t *testing.T, e *pgEnvT, purchase int64) int64 {
	return count(t, e, `SELECT COALESCE(sum(delta), 0) FROM cb_credits WHERE purchase_id = $1`, purchase)
}

func TestPGExpireCredits(t *testing.T) {
	e := openPG(t)
	c := addCustomer(t, e, true)
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	future := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	old := seedCredits(t, e, c, 5, past, "all")
	seed(t, e, `INSERT INTO cb_credits (customer_id, delta, reason, purchase_id, expires_at) VALUES ($1, -2, 'booking', $2, $3::timestamptz)`, c, old, past)
	live := seedCredits(t, e, c, 4, future, "all")
	forever := seedCredits(t, e, c, 2, "", "all")
	expireCredits()
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE purchase_id = $1 AND reason = 'expiry' AND delta = -3`, old); n != 1 {
		t.Error("no -3 expiry row for the expired lot")
	}
	if lotBalance(t, e, old) != 0 || lotBalance(t, e, live) != 4 || lotBalance(t, e, forever) != 2 {
		t.Error("balances changed beyond the expired lot")
	}
	rows := count(t, e, `SELECT count(*) FROM cb_credits`)
	expireCredits()
	if n := count(t, e, `SELECT count(*) FROM cb_credits`); n != rows {
		t.Error("a second run wrote rows")
	}
	// the usable lots are unchanged
	if got := balance(t, e, c); got != 6 {
		t.Errorf("balance %d, want 6", got)
	}
}

func TestPGExpireAfterCreditBack(t *testing.T) {
	e := openPG(t)
	c := addCustomer(t, e, true)
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	lot := seedCredits(t, e, c, 1, past, "all")
	expireCredits()
	// a class comes back to the expired lot (a cancel), with the lot's expiry
	seed(t, e, `INSERT INTO cb_credits (customer_id, delta, reason, purchase_id, expires_at) VALUES ($1, 1, 'cancel', $2, $3::timestamptz)`, c, lot, past)
	if lotBalance(t, e, lot) != 1 {
		t.Fatal("fixture")
	}
	expireCredits()
	if lotBalance(t, e, lot) != 0 {
		t.Errorf("lot balance %d after the second run, want 0", lotBalance(t, e, lot))
	}
	if n := count(t, e, `SELECT count(*) FROM cb_credits WHERE reason = 'expiry'`); n != 2 {
		t.Errorf("%d expiry rows, want 2", n)
	}
}

func TestPGStaleProducts(t *testing.T) {
	e := openPG(t)
	synced := seedSyncedProduct(t, e, "pack", 10000)
	stale := seedSyncedProduct(t, e, "pack", 5000)
	seed(t, e, `UPDATE cb_products SET stripe_price_key = '1:EUR:once' WHERE id = $1`, stale)
	missing := seedSyncedProduct(t, e, "pack", 3000)
	seed(t, e, `UPDATE cb_products SET stripe_price_id = NULL WHERE id = $1`, missing)
	inactive := seedSyncedProduct(t, e, "pack", 2000)
	seed(t, e, `UPDATE cb_products SET stripe_price_id = NULL, active = false WHERE id = $1`, inactive)
	var got []product
	if err := dbJSON(staleProductsSQL, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != stale || got[1].ID != missing {
		t.Errorf("stale %+v (synced %d)", got, synced)
	}
}
