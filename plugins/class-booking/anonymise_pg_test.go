package main

import (
	"testing"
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
