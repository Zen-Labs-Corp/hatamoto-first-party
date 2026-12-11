package main

import (
	"encoding/json"
	"regexp"
	"strings"

	"hatamoto.dev/sdk"
)

// The two Stripe settings are write-only. They are read here and nowhere else:
// not in settings, not in any log line, error or response.
var (
	stripeKeyRe  = regexp.MustCompile(`^(sk|rk)_(test|live)_[A-Za-z0-9]{10,200}$`)
	stripeHookRe = regexp.MustCompile(`^whsec_[A-Za-z0-9]{10,200}$`)
)

// stripeKeys is the secret API key and the webhook signing secret. A value
// that is missing or malformed is "".
type stripeKeys struct{ Secret, Hook string }

// loadStripeKeys reads the keys with one settings.get call. A host error gives
// the zero value, so online payment fails closed (not ready).
func loadStripeKeys() stripeKeys {
	var raw struct {
		Secret string `json:"stripe_secret_key"`
		Hook   string `json:"stripe_webhook_secret"`
	}
	var doc json.RawMessage
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &doc); err != nil || json.Unmarshal(doc, &raw) != nil {
		return stripeKeys{}
	}
	var k stripeKeys
	if stripeKeyRe.MatchString(raw.Secret) {
		k.Secret = raw.Secret
	}
	if stripeHookRe.MatchString(raw.Hook) {
		k.Hook = raw.Hook
	}
	return k
}

// ready reports whether both keys are set.
func (k stripeKeys) ready() bool { return k.Secret != "" && k.Hook != "" }

// testMode reports whether the secret key is a test-mode key.
func (k stripeKeys) testMode() bool {
	return strings.HasPrefix(k.Secret, "sk_test_") || strings.HasPrefix(k.Secret, "rk_test_")
}
