package main

import (
	"fmt"
	"net/http"
	"sync"
	"testing"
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
