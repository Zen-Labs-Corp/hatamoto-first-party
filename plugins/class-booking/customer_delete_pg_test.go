package main

import (
	"fmt"
	"net/http"
	"testing"
)

func deleteCustomer(t *testing.T, id int64) (int, map[string]any) {
	t.Helper()
	return adminPost(t, "/admin/customers/{id}/delete", map[string]string{"id": fmt.Sprint(id)}, asOwner, `{"confirm":"delete"}`)
}

func TestPGCustomerDelete(t *testing.T) {
	e := openPG(t)
	cust, purchase := anonFixture(t, e)
	code, body := deleteCustomer(t, cust)
	if code != http.StatusOK || body["cancelled"] != 1.0 || body["already"] == true {
		t.Fatalf("%d %v", code, body)
	}
	if anonymisedCount(t, e, cust) != 1 {
		t.Error("the customer is not anonymised")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_purchases WHERE id = $1 AND amount_cents = 1000 AND currency = 'EUR'`, purchase); n != 1 {
		t.Error("the purchase changed")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE customer_id = $1 AND status = 'booked'`, cust); n != 0 {
		t.Error("a future booking stayed")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit WHERE actor_role = 'owner' AND actor_id = 'u-owner' AND action = 'customer_anonymised' AND ref_kind = 'customer' AND ref_id = $1`, cust); n != 1 {
		t.Error("no audit row of the owner")
	}
}

// TestPGCustomerDeleteRemovesRegisterMarks: the owner's delete takes the
// customer's register rows with it.
func TestPGCustomerDeleteRemovesRegisterMarks(t *testing.T) {
	e := openPG(t)
	cust, _ := anonFixture(t, e)
	seed(t, e, `INSERT INTO cb_register (session_id, booking_id, mark)
		SELECT session_id, id, 'present' FROM cb_bookings WHERE customer_id = $1`, cust)
	if code, body := deleteCustomer(t, cust); code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_register r JOIN cb_bookings b ON b.id = r.booking_id WHERE b.customer_id = $1`, cust); n != 0 {
		t.Errorf("%d register rows left", n)
	}
}

func TestPGCustomerDeleteTwice(t *testing.T) {
	e := openPG(t)
	cust, _ := anonFixture(t, e)
	if code, _ := deleteCustomer(t, cust); code != http.StatusOK {
		t.Fatal(code)
	}
	if code, body := deleteCustomer(t, cust); code != http.StatusOK || body["already"] != true {
		t.Errorf("second click: %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_audit`); n != 1 {
		t.Errorf("%d audit rows, want 1", n)
	}
	if code, _ := deleteCustomer(t, 99999); code != http.StatusNotFound {
		t.Errorf("unknown customer: %d, want 404", code)
	}
}

// TestPGCustomerDeleteEndsSubscription: a deleted customer stops billing, as
// when they delete their own account.
func TestPGCustomerDeleteEndsSubscription(t *testing.T) {
	f := newAccountFixture(t)
	f.e.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`
	sub := "sub_test_owner_delete"
	seed(t, f.e, `UPDATE cb_memberships SET stripe_subscription_id = $2 WHERE customer_id = $1`, f.id, sub)
	st := useStripe(t)
	st.answers["DELETE "+stripeAPI+"/v1/subscriptions/"+sub] = [2]string{"200", `{"id":"` + sub + `","status":"canceled"}`}
	if code, body := deleteCustomer(t, f.id); code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	if len(st.calls) != 1 || st.calls[0].method != "DELETE" {
		t.Fatalf("Stripe calls %+v", st.calls)
	}
	if n := count(t, f.e, `SELECT count(*) FROM cb_memberships WHERE customer_id = $1 AND status = 'cancelled'`, f.id); n != 1 {
		t.Error("the membership did not end")
	}
}
