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
