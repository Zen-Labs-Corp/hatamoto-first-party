package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// Opt-in test against Stripe's test mode. It runs only when TB_STRIPE_TEST_KEY
// (a key that starts with sk_test_) and TABLE_BOOKING_TEST_DATABASE_URL are set,
// so CI and a plain "go test" skip it. Keep the key in the shell only. The test
// never prints it: failures name the status, not the answer.
const liveKeyEnv = "TB_STRIPE_TEST_KEY"

// withLiveStripe sends the plugin's http.fetch calls to the real Stripe API,
// and only to it.
func withLiveStripe(t *testing.T) {
	t.Helper()
	base := callHost
	t.Cleanup(func() { callHost = base })
	client := &http.Client{Timeout: 20 * time.Second}
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnHTTPFetch {
			return base(fn, args, out)
		}
		a, _ := args.(map[string]any)
		raw, _ := a["url"].(string)
		method, _ := a["method"].(string)
		body, _ := a["body"].(string)
		if !strings.HasPrefix(raw, stripeAPI+"/") {
			t.Errorf("live fetch to %q", raw)
			return &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "host not allowed"}
		}
		req, err := http.NewRequestWithContext(context.Background(), method, raw, strings.NewReader(body))
		if err != nil {
			return err
		}
		h, _ := a["headers"].(map[string]string)
		for k, v := range h {
			req.Header.Set(k, v)
		}
		res, err := client.Do(req)
		if err != nil {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "fetch failed"}
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(res.Body, maxFetchAnswer))
		resp, _ := json.Marshal(map[string]any{"status": res.StatusCode, "body": string(b)})
		return jsonInto(string(resp), out)
	}
}

// liveCustomerWithCard makes a test customer and attaches the Stripe test card
// token pmToken to it. It returns the customer and the card ids.
func liveCustomerWithCard(t *testing.T, keys stripeKeys, booking int64, pmToken string) (cus, pm string) {
	t.Helper()
	dl := newDeadline(30 * time.Second)
	cus, err := stripeCreateCustomer(keys, booking, "", dl)
	if err != nil {
		t.Fatalf("customer: %v", err)
	}
	var res struct {
		ID string `json:"id"`
	}
	if err := stripeCall(keys, "POST", "/v1/payment_methods/"+pmToken+"/attach", url.Values{"customer": {cus}}, "", dl, &res); err != nil {
		t.Fatalf("attach %s: %v", pmToken, err)
	}
	return cus, res.ID
}

// TestLiveStripe saves nothing through Checkout (it needs a browser): it
// attaches Stripe's test cards to a customer, as a finished setup session would
// leave them, and charges the no-show fee off session. The card
// 4000002760003184 always asks the bank to authenticate, so the charge must end
// in the payment link path; 4242 4242 4242 4242 (pm_card_visa) must be charged.
func TestLiveStripe(t *testing.T) {
	key := os.Getenv(liveKeyEnv)
	if !strings.HasPrefix(key, "sk_test_") {
		t.Skip(liveKeyEnv + " not set to a test key: skipping the Stripe test-mode run")
	}
	e := openPG(t) // skips when TABLE_BOOKING_TEST_DATABASE_URL is unset
	b, _ := savedGuarantee(t, e)
	e.settings = `{"stripe_secret_key":"` + key + `","stripe_webhook_secret":"whsec_livetest00000"}`
	e.fetch = nil
	withLiveStripe(t)
	keys := loadStripeKeys()
	if !keys.ready() || !keys.testMode() {
		t.Fatal("the test key is not accepted")
	}
	seed(t, e, `UPDATE tb_bookings SET status = 'no_show', no_show_at = now() WHERE id = $1`, b.ID)

	// A card that needs no authentication is charged.
	cus, pm := liveCustomerWithCard(t, keys, b.ID, "pm_card_visa")
	seed(t, e, `UPDATE tb_bookings SET stripe_customer_id = $2, stripe_payment_method_id = $3 WHERE id = $1`, b.ID, cus, pm)
	res, err := chargeNoShow(b.ID, "owner")
	if err != nil || res.Outcome != feeCharged || res.Amount != 4000 {
		t.Fatalf("visa: %+v %v", res, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE booking_id = $1 AND kind = 'fee' AND status = 'paid' AND stripe_intent_id LIKE 'pi_%'`, b.ID); n != 1 {
		t.Error("the fee row is not paid")
	}

	// A card that asks for authentication gets a payment link.
	cus, pm = liveCustomerWithCard(t, keys, b.ID, "pm_card_threeDSecureRequired")
	seed(t, e, `UPDATE tb_payments SET status = 'refunded' WHERE booking_id = $1 AND kind = 'fee'`, b.ID)
	seed(t, e, `UPDATE tb_bookings SET stripe_customer_id = $2, stripe_payment_method_id = $3 WHERE id = $1`, b.ID, cus, pm)
	res, err = chargeNoShow(b.ID, "owner")
	if err != nil || res.Outcome != feeLinkSent {
		t.Fatalf("authentication: %+v %v", res, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE booking_id = $1 AND kind = 'fee' AND status = 'requires_action' AND checkout_url LIKE 'https://checkout.stripe.com/%'`, b.ID); n != 1 {
		t.Error("the fee row has no Checkout link")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'pay_link' AND booking_id = $1`, b.ID); n != 1 {
		t.Error("no pay_link mail queued")
	}
}
