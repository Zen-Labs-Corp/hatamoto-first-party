package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func syncFake(t *testing.T) (*productHost, *stripeFake) {
	h := newProductHost(t, samplePack())
	h.withStripeSettings()
	f := useStripe(t)
	f.answers["POST https://api.stripe.com/v1/products"] = [2]string{"200", `{"id":"prod_1"}`}
	f.answers["POST https://api.stripe.com/v1/prices"] = [2]string{"200", `{"id":"price_new"}`}
	return h, f
}

func TestSyncPriceChangeArchivesOld(t *testing.T) {
	h, f := syncFake(t)
	f.answers["POST https://api.stripe.com/v1/prices/price_old"] = [2]string{"200", `{}`}
	p := samplePack()
	p.StripeProductID, p.StripePriceID, p.StripePriceKey = sp("prod_1"), sp("price_old"), "9000:EUR:once"
	state, err := syncProduct(testStripeConfig(), p, newDeadline(8*time.Second))
	if err != nil || state != "synced" {
		t.Fatalf("%q %v", state, err)
	}
	if len(f.calls) != 2 || f.calls[1].url != "https://api.stripe.com/v1/prices/price_old" || f.calls[1].form().Get("active") != "false" {
		t.Fatalf("calls %+v", f.calls)
	}
	if h.row.StripePriceKey != "10000:EUR:once" || *h.row.StripePriceID != "price_new" {
		t.Errorf("stored %v %q", h.row.StripePriceID, h.row.StripePriceKey)
	}
}

func TestSyncNothingToDo(t *testing.T) {
	_, f := syncFake(t)
	p := samplePack()
	p.StripeProductID, p.StripePriceID, p.StripePriceKey = sp("prod_1"), sp("price_1"), "10000:EUR:once"
	if state, err := syncProduct(testStripeConfig(), p, newDeadline(8*time.Second)); err != nil || state != "synced" || len(f.calls) != 0 {
		t.Fatalf("%q %v, %d calls", state, err, len(f.calls))
	}
}

func TestSyncResumesAfterProduct(t *testing.T) {
	h, f := syncFake(t)
	// Time for the Product only: the clock jumps after it.
	orig := now
	t.Cleanup(func() { now = orig })
	at := orig()
	now = func() time.Time { return at }
	f.answer = func(c fetched) ([2]string, bool) {
		if strings.HasSuffix(c.url, "/v1/products") {
			at = at.Add(7 * time.Second) // 8 s deadline: 1 s left
			return [2]string{"200", `{"id":"prod_1"}`}, true
		}
		return [2]string{}, false
	}
	p := samplePack()
	state, err := syncProduct(testStripeConfig(), p, newDeadline(8*time.Second))
	if err != nil || state != "pending" || len(f.calls) != 1 {
		t.Fatalf("%q %v, %d calls", state, err, len(f.calls))
	}
	if h.row.StripeProductID == nil || *h.row.StripeProductID != "prod_1" {
		t.Fatal("the Product id was not stored the moment Stripe answered")
	}
	f.answer = nil
	state, err = syncProduct(testStripeConfig(), *h.row, newDeadline(8*time.Second))
	if err != nil || state != "synced" || len(f.calls) != 2 || !strings.HasSuffix(f.calls[1].url, "/v1/prices") {
		t.Fatalf("%q %v, calls %+v", state, err, f.calls)
	}
}

func TestSyncRowChangedUnderIt(t *testing.T) {
	h, _ := syncFake(t)
	base := h.answer
	_ = base
	// db.exec reports one row changed in the fake: make it report none.
	p := samplePack()
	p.StripeProductID = sp("prod_1")
	orig := callHost
	callHost = func(fn string, args, out any) error {
		m, _ := args.(map[string]any)
		if q, _ := m["sql"].(string); strings.HasPrefix(q, "UPDATE cb_products pr SET") {
			return jsonInto(`{"rows_affected":0}`, out)
		}
		return orig(fn, args, out)
	}
	t.Cleanup(func() { callHost = orig })
	if state, err := syncProduct(testStripeConfig(), p, newDeadline(8*time.Second)); err != nil || state != "pending" {
		t.Fatalf("%q %v", state, err)
	}
}

func TestSyncIdemKeyPerAttempt(t *testing.T) {
	_, f := syncFake(t)
	p := samplePack()
	p.StripeProductID = sp("prod_1")
	if _, err := syncProduct(testStripeConfig(), p, newDeadline(8*time.Second)); err != nil {
		t.Fatal(err)
	}
	p.PriceCents = 11000
	if _, err := syncProduct(testStripeConfig(), p, newDeadline(8*time.Second)); err != nil {
		t.Fatal(err)
	}
	a, b := f.calls[0].headers["Idempotency-Key"], f.calls[1].headers["Idempotency-Key"]
	if a == "" || a == b || len(a) > maxIdemKey {
		t.Errorf("keys %q %q", a, b)
	}
}

func TestSyncErrorsAreFixed(t *testing.T) {
	_, f := syncFake(t)
	f.answers["POST https://api.stripe.com/v1/products"] = [2]string{"401", `{"error":"` + testStripeKey + `"}`}
	_, err := syncProduct(testStripeConfig(), samplePack(), newDeadline(8*time.Second))
	if !errors.Is(err, errProviderRefused) || strings.Contains(err.Error(), "sk_") {
		t.Fatalf("%v", err)
	}
}
