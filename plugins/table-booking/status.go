package main

import (
	"encoding/json"
	"net/http"

	"hatamoto.dev/sdk"
)

func init() { adminRoute("GET /admin/status", serveStatus) }

// serveStatus is GET /admin/status: who is asking, how many setup rows exist,
// the walk-in share the setup page offers as a default, the currency the rule
// amounts are written in and whether online payments are set up. A database
// error is 503: the page then asks for the Database permission.
func serveStatus(r sdk.HTTPRequest) sdk.HTTPResponse {
	var counts map[string]int
	err := dbJSON(`SELECT jsonb_build_object(
 'services', (SELECT count(*) FROM tb_services),
 'areas', (SELECT count(*) FROM tb_areas),
 'tables', (SELECT count(*) FROM tb_tables),
 'combos', (SELECT count(*) FROM tb_combos),
 'closures', (SELECT count(*) FROM tb_closures))`, &counts)
	if err != nil {
		logStep("status", err)
		return unavailable()
	}
	currency := statusCurrency()
	keys := loadStripeKeys()
	return jsonReply(http.StatusOK, map[string]any{
		"ok":                 true,
		"role":               r.User.Role,
		"counts":             counts,
		"walkin_default_pct": walkinDefault(),
		"currency":           currency,
		"currency_exp":       currencyExp(currency),
		"payments":           paymentsBlock(keys),
	})
}

// paymentsBlock says whether payments are set up (online rules or
// experiences) and whether the Stripe keys are usable. Never the keys. A
// database error here fails open to nothing set up: the page stays usable.
func paymentsBlock(keys stripeKeys) map[string]any {
	var n struct {
		Rules       int `json:"rules"`
		Experiences int `json:"experiences"`
	}
	if err := dbJSON(`SELECT jsonb_build_object(
 'rules', (SELECT count(*) FROM tb_payment_rules WHERE online),
 'experiences', (SELECT count(*) FROM tb_experiences WHERE online))`, &n); err != nil {
		logStep("status payments", err)
	}
	return map[string]any{"rules": n.Rules, "experiences": n.Experiences, "keys_ready": keys.ready(), "test_mode": keys.testMode()}
}

// statusCurrency reads the currency setting, EUR when missing or malformed.
func statusCurrency() string {
	var raw struct {
		Currency string `json:"currency"`
	}
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &raw); err != nil || !currencyRe.MatchString(raw.Currency) {
		return "EUR"
	}
	return raw.Currency
}

// walkinDefault reads walkin_default_pct, failing open to 0.
func walkinDefault() int {
	var raw struct {
		Pct json.Number `json:"walkin_default_pct"`
	}
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &raw); err != nil {
		return 0
	}
	n, err := raw.Pct.Int64()
	if err != nil || n < 0 || n > 100 {
		return 0
	}
	return int(n)
}
