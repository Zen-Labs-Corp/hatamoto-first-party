package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const (
	buyerEmail  = "buyer@example.com"
	emittedAt   = "2026-12-24T10:00:00Z"
	purchaseRaw = `{"event_key":"k1","order_ref":"HL-1042","currency":"GBP","total":3295,"email":"` + buyerEmail + `","newsletter_consent":true}`
)

func delivery(payload string) sdk.EventDelivery {
	return sdk.EventDelivery{Name: evPurchase, EmittedAt: emittedAt, Payload: json.RawMessage(payload)}
}

func purchaseHost(t *testing.T) *host {
	h := newHost(t)
	h.configured(`"send_purchases":true`, `"site_url":"https://example.com"`)
	return h
}

func TestPurchaseSwitchOff(t *testing.T) {
	h := newHost(t)
	h.configured()
	if err := onPurchase(delivery(purchaseRaw)); err != nil {
		t.Fatal(err)
	}
	if len(h.calls) != 1 || h.count("settings.get") != 1 {
		t.Fatalf("calls = %v, want only settings.get", h.calls)
	}
}

func TestPurchaseSendsOneEvent(t *testing.T) {
	h := newHost(t)
	h.configured(`"send_purchases":true`, `"site_url":"https://example.com"`, `"test_event_code":"TEST1"`)
	if err := onPurchase(delivery(purchaseRaw)); err != nil {
		t.Fatal(err)
	}
	_, body := h.sent(t)
	ev := body["data"].([]any)[0].(map[string]any)
	if ev["event_name"] != "Purchase" || ev["event_id"] != "HL-1042" || ev["action_source"] != "website" {
		t.Fatalf("event = %v", ev)
	}
	if ev["event_time"] != float64(time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC).Unix()) {
		t.Fatalf("event_time = %v", ev["event_time"])
	}
	if ev["event_source_url"] != "https://example.com/order" || body["test_event_code"] != "TEST1" {
		t.Fatalf("url/test code = %v / %v", ev["event_source_url"], body["test_event_code"])
	}
	cd := ev["custom_data"].(map[string]any)
	if cd["value"] != 32.95 || cd["currency"] != "GBP" {
		t.Fatalf("custom_data = %v", cd)
	}
	sum := sha256.Sum256([]byte(buyerEmail))
	em := ev["user_data"].(map[string]any)["em"].([]any)
	if len(em) != 1 || em[0] != hex.EncodeToString(sum[:]) {
		t.Fatalf("em = %v", em)
	}
	if r := h.rows["order:HL-1042"]; r == nil || r.status != "sent" || r.form != "cart" {
		t.Fatalf("row = %+v", r)
	}
}

func TestPurchaseWithoutConsentSendsNothing(t *testing.T) {
	for name, raw := range map[string]string{
		"false":  strings.Replace(purchaseRaw, `"newsletter_consent":true`, `"newsletter_consent":false`, 1),
		"absent": strings.Replace(purchaseRaw, `,"newsletter_consent":true`, "", 1),
	} {
		t.Run(name, func(t *testing.T) {
			h := purchaseHost(t)
			if err := onPurchase(delivery(raw)); err != nil {
				t.Fatal(err)
			}
			if h.count("http.fetch") != 0 || len(h.rows) != 0 || len(h.calls) != 1 || h.count("settings.get") != 1 {
				t.Fatalf("fetches %d, rows %d, calls %d", h.count("http.fetch"), len(h.rows), len(h.calls))
			}
		})
	}
}

func TestPurchaseWithConsentSendsOne(t *testing.T) {
	h := purchaseHost(t)
	if err := onPurchase(delivery(purchaseRaw)); err != nil {
		t.Fatal(err)
	}
	if n := h.count("http.fetch"); n != 1 {
		t.Fatalf("fetches = %d, want 1", n)
	}
	if r := h.rows["order:HL-1042"]; r == nil || r.status != "sent" {
		t.Fatalf("row = %+v", r)
	}
}

func TestPurchaseMajorUnits(t *testing.T) {
	for cur, want := range map[string]string{"GBP": "32.95", "JPY": "3295", "KWD": "3.295"} {
		if got := majorUnits(3295, cur); got != want {
			t.Errorf("%s: %s, want %s", cur, got, want)
		}
	}
	if got := majorUnits(5, "GBP"); got != "0.05" {
		t.Errorf("5 GBP = %s", got)
	}
	h := purchaseHost(t)
	if err := onPurchase(delivery(`{"order_ref":"A1","currency":"JPY","total":3295,"email":"` + buyerEmail + `","newsletter_consent":true}`)); err != nil {
		t.Fatal(err)
	}
	_, body := h.sent(t)
	cd := body["data"].([]any)[0].(map[string]any)["custom_data"].(map[string]any)
	if cd["value"] != float64(3295) {
		t.Fatalf("value = %v", cd["value"])
	}
}

func TestPurchaseDeliveredTwiceSendsOnce(t *testing.T) {
	h := purchaseHost(t)
	for i := 0; i < 2; i++ {
		if err := onPurchase(delivery(purchaseRaw)); err != nil {
			t.Fatal(err)
		}
	}
	if n := h.count("http.fetch"); n != 1 {
		t.Fatalf("fetches = %d, want 1", n)
	}
}

func TestPurchaseSkips(t *testing.T) {
	h := purchaseHost(t)
	if err := onPurchase(delivery(`{"order_ref":"A1","currency":"GBP","total":100,"newsletter_consent":true}`)); err != nil {
		t.Fatal(err)
	}
	if r := h.rows["order:A1"]; r == nil || r.status != "skipped" || r.reason != "no_contact" || h.count("http.fetch") != 0 {
		t.Fatalf("no email: row %+v, fetches %d", r, h.count("http.fetch"))
	}
	h = newHost(t)
	h.settings = `{"send_purchases":true}`
	if err := onPurchase(delivery(purchaseRaw)); err != nil {
		t.Fatal(err)
	}
	if r := h.rows["order:HL-1042"]; r == nil || r.status != "skipped" || r.reason != "not_configured" || h.count("http.fetch") != 0 {
		t.Fatalf("not configured: row %+v", r)
	}
}

func TestPurchaseBadPayloadsAreAcknowledged(t *testing.T) {
	for _, raw := range []string{
		`not json`, `{}`,
		`{"order_ref":"","currency":"GBP","total":1}`,
		`{"order_ref":"` + strings.Repeat("x", 65) + `","currency":"GBP","total":1}`,
		`{"order_ref":"a\u0001b","currency":"GBP","total":1}`,
		`{"order_ref":"A1","currency":"gbp","total":1}`,
		`{"order_ref":"A1","currency":"GBP","total":-1}`,
		`{"order_ref":"A1","currency":"GBP"}`,
	} {
		h := purchaseHost(t)
		if err := onPurchase(delivery(raw)); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
		if h.count("db.exec") != 0 || h.count("http.fetch") != 0 {
			t.Errorf("%s: touched db or http", raw)
		}
	}
}

func TestPurchaseErrorsAreReturned(t *testing.T) {
	h := purchaseHost(t)
	h.settingsErr = errHostDown
	if err := onPurchase(delivery(purchaseRaw)); err == nil {
		t.Error("settings error swallowed")
	}
	h = purchaseHost(t)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == "db.exec" {
			return errHostDown
		}
		return inner(fn, args, out)
	}
	if err := onPurchase(delivery(purchaseRaw)); err == nil {
		t.Error("db error swallowed")
	}
	if h.count("http.fetch") != 0 {
		t.Error("sent despite a db error")
	}
}

func TestPurchaseMetaFailureIsNotReturned(t *testing.T) {
	h := purchaseHost(t)
	h.fetchStatus = 500
	h.fetchBody = `{"error":{"code":1,"message":"boom"}}`
	if err := onPurchase(delivery(purchaseRaw)); err != nil {
		t.Fatal(err)
	}
	if r := h.rows["order:HL-1042"]; r == nil || r.status != "failed" || r.reason != "http_error" {
		t.Fatalf("row = %+v", r)
	}
}

func TestPurchasePanicIsRecovered(t *testing.T) {
	h := purchaseHost(t)
	h.panicOn = "http.fetch"
	if err := onPurchase(delivery(purchaseRaw)); err != nil {
		t.Fatal(err)
	}
}

func TestPurchaseLeaksNothing(t *testing.T) {
	h := purchaseHost(t)
	h.fetchStatus = 500
	if err := onPurchase(delivery(purchaseRaw)); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(buyerEmail))
	for _, bad := range []string{buyerEmail, hex.EncodeToString(sum[:]), "32.95", "3295", sampleToken} {
		for _, c := range h.callsOf("log") {
			if strings.Contains(c.args, bad) {
				t.Errorf("log line contains %q: %s", bad, c.args)
			}
		}
		for _, c := range h.callsOf("db.exec") {
			if strings.Contains(c.args, bad) {
				t.Errorf("db call contains %q: %s", bad, c.args)
			}
		}
	}
}
