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

// Opt-in test against Stripe's test mode. It runs only when SBK_STRIPE_TEST_KEY
// (a key that starts with sk_test_) and SBK_TEST_DATABASE_URL are set, so CI
// and a plain "go test" skip it. Keep the key in the shell only. The test
// never prints it: failures name the status, not the answer.
const liveKeyEnv = "SBK_STRIPE_TEST_KEY"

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
func liveCustomerWithCard(t *testing.T, keys stripeKeys, ref, pmToken string) (cus, pm string) {
	t.Helper()
	dl := newDeadline(30 * time.Second)
	cus, err := stripeCreateCustomer(keys, ref, "", dl)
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

func TestLiveStripe(t *testing.T) {
	key := os.Getenv(liveKeyEnv)
	if !strings.HasPrefix(key, "sk_test_") {
		t.Skip(liveKeyEnv + " not set to a test key: skipping the Stripe test-mode run")
	}
	e := holdSalon(t) // skips when SBK_TEST_DATABASE_URL is unset
	e.settings = `{"stripe_secret_key":"` + key + `","stripe_webhook_secret":"whsec_livetest00000"}`
	withLiveStripe(t)
	keys := loadStripeKeys()
	if !keys.ready() || !keys.testMode() {
		t.Fatal("the test key is not accepted")
	}
	_, id := payBooking(t, e, `payment_mode = 'card', noshow_fee_cents = 3000`)
	ref := refOf(t, id)

	// A card that needs no authentication is charged.
	cus, pm := liveCustomerWithCard(t, keys, ref, "pm_card_visa")
	seed(t, e, `UPDATE sbk_bookings SET status = 'no_show', fee_agreed_at = now(), stripe_customer_id = $2, stripe_payment_method_id = $3 WHERE id = $1`, id, cus, pm)
	res, err := chargeNoShow(id, "owner")
	if err != nil || res.Outcome != feeCharged || res.Amount != 3000 {
		t.Fatalf("visa: %+v %v", res, err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND kind = 'fee' AND status = 'paid' AND stripe_intent_id LIKE 'pi_%'`, id); n != 1 {
		t.Error("the fee row is not paid")
	}

	// A card that asks for authentication gets a payment link.
	cus, pm = liveCustomerWithCard(t, keys, ref, "pm_card_authenticationRequired")
	seed(t, e, `UPDATE sbk_payments SET status = 'refunded' WHERE booking_id = $1 AND kind = 'fee'`, id)
	seed(t, e, `UPDATE sbk_bookings SET stripe_customer_id = $2, stripe_payment_method_id = $3 WHERE id = $1`, id, cus, pm)
	res, err = chargeNoShow(id, "owner")
	if err != nil || res.Outcome != feeLinkSent {
		t.Fatalf("authentication: %+v %v", res, err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND kind = 'fee' AND status = 'requires_action' AND checkout_url LIKE 'https://checkout.stripe.com/%'`, id); n != 1 {
		t.Error("the fee row has no Checkout link")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'payment_link'`); n != 1 {
		t.Error("no payment_link mail queued")
	}
}
