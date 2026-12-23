package main

import (
	"strconv"
	"testing"
)

// These tests need a real Postgres (CART_TEST_DATABASE_URL, see pghost_test.go)
// and skip without one.

// confirmedAlert stores a confirmed, unsent alert for the stock row (pp, key).
func confirmedAlert(t *testing.T, e *pgEnvT, key, email string) {
	t.Helper()
	seed(t, e, `INSERT INTO stock_alerts (product_id, variant_key, email, email_hash, consent_at, confirm_sent_at, created_at) VALUES ('pp', $1, $2, $3, now(), now(), now())`,
		key, email, emailHash(email))
}

var claimN int

func claimBack(t *testing.T) *claimedAlert {
	t.Helper()
	var a *claimedAlert
	claimN++
	if err := dbJSON(sqlClaimBack, &a, stamp(now()), tokenHash("tok"+strconv.Itoa(claimN))); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestPGBackClaimsOnlyWhatIsInStock(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO stock (product_id, variant_key, on_hand, reserved, updated_at) VALUES ('pp', 'a', 0, 0, now()), ('pp', 'b', 3, 3, now()), ('pp', 'c', 0, 0, now())`)
	seed(t, e, `UPDATE stock SET tracked = false WHERE variant_key = 'c'`)
	confirmedAlert(t, e, "a", "a@example.test")
	confirmedAlert(t, e, "b", "b@example.test")
	if a := claimBack(t); a != nil {
		t.Fatalf("claimed %+v with nothing in stock (zero and fully reserved)", a)
	}
	// A hold runs out: reserved drops, nothing writes stock_moves, the scan sees it.
	seed(t, e, `UPDATE stock SET reserved = 2 WHERE variant_key = 'b'`)
	a := claimBack(t)
	if a == nil || a.Email != "b@example.test" || a.VariantKey != "b" {
		t.Fatalf("claim = %+v, want b", a)
	}
	if n := count(t, e, `SELECT count(*) FROM stock_alerts WHERE email = 'b@example.test' AND sent_at IS NOT NULL AND token_hash = $1`, tokenHash("tok"+strconv.Itoa(claimN))); n != 1 {
		t.Error("the claim did not mark the row")
	}
	if a := claimBack(t); a != nil {
		t.Errorf("claimed %+v twice", a)
	}
	// A restock (stock count) of a, and an untracked variant.
	seed(t, e, `UPDATE stock SET on_hand = 5 WHERE variant_key = 'a'`)
	if a := claimBack(t); a == nil || a.Email != "a@example.test" {
		t.Errorf("restock claim = %+v", a)
	}
	confirmedAlert(t, e, "c", "c@example.test")
	if a := claimBack(t); a == nil || a.Email != "c@example.test" {
		t.Errorf("untracked claim = %+v", a)
	}
}

func TestPGBackSkipsUnconfirmedUnsubscribedAndSent(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO stock (product_id, variant_key, on_hand, reserved, updated_at) VALUES ('pp', 'a', 9, 0, now())`)
	confirmedAlert(t, e, "a", "unconfirmed@example.test")
	seed(t, e, `UPDATE stock_alerts SET consent_at = NULL`)
	confirmedAlert(t, e, "a", "unsub@example.test")
	seed(t, e, `UPDATE stock_alerts SET unsubscribed_at = now() WHERE email = 'unsub@example.test'`)
	confirmedAlert(t, e, "a", "sent@example.test")
	seed(t, e, `UPDATE stock_alerts SET sent_at = now() WHERE email = 'sent@example.test'`)
	if a := claimBack(t); a != nil {
		t.Errorf("claimed %+v", a)
	}
	// A product without a stock row has nothing to scan.
	confirmedAlert(t, e, "zz", "nostock@example.test")
	if a := claimBack(t); a != nil {
		t.Errorf("claimed %+v without a stock row", a)
	}
}

func TestPGUnsubscribeStopsEveryAlertOfTheAddress(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO stock (product_id, variant_key, on_hand, reserved, updated_at) VALUES ('pp', 'a', 5, 0, now()), ('pp', 'b', 5, 0, now())`)
	confirmedAlert(t, e, "a", "sam@example.test")
	confirmedAlert(t, e, "b", "sam@example.test")
	confirmedAlert(t, e, "a", "kim@example.test")
	seed(t, e, `UPDATE stock_alerts SET token_hash = $1 WHERE email = 'sam@example.test' AND variant_key = 'a'`, tokenHash("tok"))
	if err := dbExec(sqlUnsubscribe, tokenHash("tok"), stamp(now())); err != nil {
		t.Fatal(err)
	}
	a := claimBack(t)
	if a == nil || a.Email != "kim@example.test" {
		t.Fatalf("claim = %+v, want only kim", a)
	}
	if a := claimBack(t); a != nil {
		t.Errorf("claimed %+v for an address that unsubscribed", a)
	}
}

func TestPGAlertSignupOnePendingPerAddress(t *testing.T) {
	e := reminderSetup(t)
	seed(t, e, `INSERT INTO variants (product_id, key, option1) VALUES ('pp', 'w', 'w')`)
	for _, v := range []string{"v", "w"} {
		if err := dbExec(sqlAlertSignup, "pp", v, "sam@example.test", emailHash("sam@example.test"), stamp(now()), 500); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM stock_alerts`); n != 1 {
		t.Errorf("rows for one unconfirmed address = %d, want 1", n)
	}
	seed(t, e, `UPDATE stock_alerts SET consent_at = now()`)
	if err := dbExec(sqlAlertSignup, "pp", "w", "sam@example.test", emailHash("sam@example.test"), stamp(now()), 500); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM stock_alerts`); n != 2 {
		t.Errorf("rows after the first was confirmed = %d, want 2", n)
	}
}
