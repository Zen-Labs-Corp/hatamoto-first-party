package main

import (
	"testing"

	"hatamoto.dev/sdk"
)

// These tests need a real Postgres (CART_TEST_DATABASE_URL, see pghost_test.go)
// and skip without one.

func TestStripeCustomerMappingPostgres(t *testing.T) {
	e := openPG(t)
	inner := callHost
	fetches := 0
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnHTTPFetch {
			fetches++
			return jsonInto(`{"status":200,"body":"{\"id\":\"cus_Mapped1\"}"}`, out)
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })

	f := testFlow()
	f.StripeCustomer = true
	if got := stripeCustomerFor(f, memberOrder(), deadline{}); got != "cus_Mapped1" || fetches != 1 {
		t.Fatalf("first call = %q after %d fetches", got, fetches)
	}
	if n := count(t, e, `SELECT count(*) FROM stripe_customers WHERE subject = 'sub-1' AND live = false AND customer_id = 'cus_Mapped1'`); n != 1 {
		t.Errorf("rows = %d, want the test-mode mapping", n)
	}
	if got := stripeCustomerFor(f, memberOrder(), deadline{}); got != "cus_Mapped1" || fetches != 1 {
		t.Errorf("second call = %q after %d fetches, want the stored one", got, fetches)
	}

	// Live mode is a separate mapping.
	live := f
	live.StripeKey = "sk_live_fakekey0001"
	if got := stripeCustomerFor(live, memberOrder(), deadline{}); got != "cus_Mapped1" || fetches != 2 {
		t.Errorf("live call = %q after %d fetches, want a new customer", got, fetches)
	}
	if n := count(t, e, `SELECT count(*) FROM stripe_customers WHERE subject = 'sub-1'`); n != 2 {
		t.Errorf("rows = %d, want one per mode", n)
	}

	// A session refused with the customer forgets that mapping only.
	if err := dbExec(sqlDropStripeCustomer, "sub-1", false, "cus_Mapped1"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM stripe_customers WHERE subject = 'sub-1' AND live`); n != 1 {
		t.Errorf("the live mapping went with it: %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stripe_customers WHERE subject = 'sub-1' AND NOT live`); n != 0 {
		t.Errorf("the test mapping stayed: %d", n)
	}
}
