package main

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// stripeConfig holds the two writeOnly secrets. Only the payment code reads
// it; it is never marshalled, logged or returned.
type stripeConfig struct {
	SecretKey     string `json:"stripe_secret_key"`
	WebhookSecret string `json:"stripe_webhook_secret"`
}

var (
	stripeKeyRe     = regexp.MustCompile(`^(sk|rk)_(test|live)_[A-Za-z0-9]{10,200}$`)
	webhookSecretRe = regexp.MustCompile(`^whsec_[A-Za-z0-9]{10,200}$`)
)

// loadStripeConfig reads the secrets with one settings.get. A value that
// fails its pattern is treated as empty, so it is never used.
func loadStripeConfig() (stripeConfig, error) {
	var c stripeConfig
	var raw json.RawMessage
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &raw); err != nil {
		return c, err
	}
	if json.Unmarshal(raw, &c) != nil {
		return stripeConfig{}, nil
	}
	if !stripeKeyRe.MatchString(c.SecretKey) {
		c.SecretKey = ""
	}
	if !webhookSecretRe.MatchString(c.WebhookSecret) {
		c.WebhookSecret = ""
	}
	return c, nil
}

// ready: both secrets are set. A key without the webhook secret would take
// money the plugin cannot grant.
func (c stripeConfig) ready() bool { return c.SecretKey != "" && c.WebhookSecret != "" }

// mode is "test" or "live" from the key prefix, "" without a key.
func (c stripeConfig) mode() string {
	switch {
	case strings.HasPrefix(c.SecretKey, "sk_test_"), strings.HasPrefix(c.SecretKey, "rk_test_"):
		return "test"
	case strings.HasPrefix(c.SecretKey, "sk_live_"), strings.HasPrefix(c.SecretKey, "rk_live_"):
		return "live"
	}
	return ""
}

// String keeps %v and %+v from printing a secret.
func (c stripeConfig) String() string { return "stripeConfig{...}" }

// GoString keeps %#v from printing a secret.
func (c stripeConfig) GoString() string { return c.String() }

// MarshalJSON never writes the secrets.
func (c stripeConfig) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }

// holdUntil is when a held space is given back: the hold plus five minutes
// of grace for the payment page.
func holdUntil(s settings, t time.Time) time.Time {
	return t.Add(time.Duration(s.HoldMinutes+5) * time.Minute)
}

// stripeModeSQL records the Stripe mode ($1, test or live) the stored ids
// belong to. When it differs from the recorded one (or none was recorded) the
// Product and Price ids of every product and the Customer ids are forgotten, so
// nothing made in the other mode is sold or reused, and the products are
// synced again in this mode.
const stripeModeSQL = `WITH up AS (INSERT INTO cb_stripe_state (id, mode) VALUES (1, $1::text)
   ON CONFLICT (id) DO UPDATE SET mode = EXCLUDED.mode WHERE cb_stripe_state.mode <> EXCLUDED.mode RETURNING 1),
 pr AS (UPDATE cb_products SET stripe_product_id = NULL, stripe_price_id = NULL, stripe_price_key = '', updated_at = now()
   WHERE EXISTS (SELECT 1 FROM up) AND (stripe_product_id IS NOT NULL OR stripe_price_id IS NOT NULL) RETURNING id),
 cu AS (UPDATE cb_customers SET stripe_customer_id = NULL WHERE EXISTS (SELECT 1 FROM up) AND stripe_customer_id IS NOT NULL RETURNING id)
SELECT jsonb_build_object('changed', EXISTS (SELECT 1 FROM up), 'products', (SELECT count(*) FROM pr), 'customers', (SELECT count(*) FROM cu))`

// ensureStripeMode runs stripeModeSQL for a ready config. It fails open
// (logged): a database error leaves the state as it was.
func ensureStripeMode(c stripeConfig) {
	if !c.ready() || c.mode() == "" {
		return
	}
	if err := dbJSON(stripeModeSQL, &struct{}{}, c.mode()); err != nil {
		logStep("stripe mode", err)
	}
}
