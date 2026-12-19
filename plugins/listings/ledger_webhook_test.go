package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// ledgerEventFor is a checkout.session event of purchase id, as Stripe sends
// it: session cs_test_c<id>, client reference lcr-<id>.
func ledgerEventFor(purchase, id, typ, status string, amount int64, currency, intent string) string {
	return ledgerEventDiscount(purchase, id, typ, status, amount, 0, currency, intent)
}

// ledgerEventDiscount is ledgerEventFor with the discount Stripe reports in
// total_details.
func ledgerEventDiscount(purchase, id, typ, status string, amount, discount int64, currency, intent string) string {
	obj := map[string]any{
		"id": "cs_test_c" + purchase, "client_reference_id": "lcr-" + purchase, "payment_status": status,
		"amount_total": amount, "currency": currency, "total_details": map[string]any{"amount_discount": discount},
	}
	if intent != "" {
		obj["payment_intent"] = intent
	}
	b, _ := json.Marshal(map[string]any{"id": id, "type": typ, "data": map[string]any{"object": obj}})
	return string(b)
}

func ledgerEvent(id, typ, status string, amount int64, currency string) string {
	return ledgerEventFor("31", id, typ, status, amount, currency, "pi_test_abc123")
}

// ledgerWebhookHost answers an open purchase 31 (GBP) whose grant gives 5
// credits; seen makes the event a replay, status is the row's status, granted
// false makes the guarded grant answer null.
func ledgerWebhookHost(t *testing.T, seen bool, status string, granted bool) *fakeHost {
	h := newFakeHost(t)
	h.settings = stripeSettings
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM lst_stripe_events"):
			return mustJSON(seen), nil
		case c.sql == ledgerOfSessionSQL:
			if c.args[0] != int64(31) && c.args[0] != float64(31) || c.args[1] != "cs_test_c31" {
				return "null", nil
			}
			return `{"id":31,"status":"` + status + `","currency":"GBP","amount_minor":9900}`, nil
		case c.sql == ledgerGrantSQL:
			if granted {
				return `{"contributor":7,"n":5}`, nil
			}
			return "null", nil
		}
		return "null", nil
	}
	return h
}

func TestLedgerWebhookRefusesForgedAndStale(t *testing.T) {
	body := ledgerEvent("evt_1", "checkout.session.completed", "paid", 9900, "gbp")
	for name, req := range map[string]sdk.HTTPRequest{
		"unsigned":  webhookReq(body, ""),
		"forged":    webhookReq(body, sign("whsec_otherother1", now(), body)),
		"stale":     webhookReq(body, sign(testStripeSecret, now().Add(-10*60*1e9), body)),
		"tampered":  webhookReq(body+" ", sign(testStripeSecret, now(), body)),
		"old 301 s": webhookReq(body, sign(testStripeSecret, now().Add(-301*1e9), body)),
	} {
		h := ledgerWebhookHost(t, false, "open", true)
		if code, word := replyStatus(t, serveStripeWebhook(req)); code != http.StatusBadRequest || word != "bad signature" {
			t.Errorf("%s: %d %q, want 400 bad signature", name, code, word)
		}
		if len(h.dbCalls()) != 0 {
			t.Errorf("%s: a refused event reached the database", name)
		}
	}
}

func TestLedgerWebhookGrantsWithRowValues(t *testing.T) {
	h := ledgerWebhookHost(t, false, "open", true)
	code, word := replyStatus(t, serveStripeWebhook(signedWebhook(ledgerEventDiscount("31", "evt_2", "checkout.session.completed", "paid", 8000, 1900, "gbp", "pi_test_abc123"))))
	if code != 200 || word != "granted" {
		t.Fatalf("%d %q", code, word)
	}
	g := planSQLCalls(h, "UPDATE lst_credits SET status = 'paid'")
	if len(g) != 1 || g[0].args[1] != "cs_test_c31" || g[0].args[2] != "pi_test_abc123" || g[0].args[3] != float64(8000) && g[0].args[3] != int64(8000) {
		t.Fatalf("grant = %+v", g)
	}
	if ev := planSQLCalls(h, "INSERT INTO lst_stripe_events"); len(ev) != 1 || ev[0].args[0] != "evt_2" || !strings.Contains(ev[0].sql, "NULL") {
		t.Errorf("event not recorded once with no placement: %+v", ev)
	}
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "lst_placements") {
			t.Errorf("a credits event touched placements: %.60s", c.sql)
		}
	}
}

func TestLedgerWebhookSecondEventGrantsNothing(t *testing.T) {
	ledgerWebhookHost(t, false, "paid", false)
	if _, word := replyStatus(t, serveStripeWebhook(signedWebhook(ledgerEvent("evt_3", "checkout.session.async_payment_succeeded", "paid", 9900, "gbp")))); word != "duplicate" {
		t.Errorf("second event: %q, want duplicate", word)
	}
	h2 := ledgerWebhookHost(t, true, "open", true)
	if code, word := replyStatus(t, serveStripeWebhook(signedWebhook(ledgerEvent("evt_1", "checkout.session.completed", "paid", 9900, "gbp")))); code != 200 || word != "duplicate" || len(writes(h2)) != 0 {
		t.Errorf("replayed event id: %d %q, writes %d", code, word, len(writes(h2)))
	}
}

func TestLedgerWebhookLatePayment(t *testing.T) {
	ledgerWebhookHost(t, false, "expired", true)
	if _, word := replyStatus(t, serveStripeWebhook(signedWebhook(ledgerEvent("evt_4", "checkout.session.completed", "paid", 9900, "gbp")))); word != "late" {
		t.Errorf("late: %q", word)
	}
}

func TestLedgerWebhookGuards(t *testing.T) {
	cases := map[string]struct {
		event string
		want  string
		grant bool
	}{
		"currency mismatch": {ledgerEvent("evt_5", "checkout.session.completed", "paid", 9900, "usd"), "mismatch", false},
		"unpaid":            {ledgerEvent("evt_6", "checkout.session.completed", "unpaid", 9900, "gbp"), "pending", false},
		"no intent":         {ledgerEventFor("31", "evt_7", "checkout.session.completed", "paid", 9900, "gbp", ""), "mismatch", false},
		"other session":     {strings.Replace(ledgerEvent("evt_8", "checkout.session.completed", "paid", 9900, "gbp"), "cs_test_c31", "cs_test_zzz", 1), "ignored", false},
		"other row":         {ledgerEventFor("99", "evt_9", "checkout.session.completed", "paid", 9900, "gbp", "pi_test_abc123"), "ignored", false},
		"bad reference":     {strings.Replace(ledgerEvent("evt_10", "checkout.session.completed", "paid", 9900, "gbp"), "lcr-31", "lcr-x", 1), "ignored", false},
		"free order":        {ledgerEventDiscount("31", "evt_11", "checkout.session.completed", "no_payment_required", 0, 9900, "gbp", ""), "granted", true},
		"free no discount":  {ledgerEventFor("31", "evt_15", "checkout.session.completed", "no_payment_required", 0, "gbp", ""), "mismatch", false},
		"lower total":       {ledgerEvent("evt_16", "checkout.session.completed", "paid", 100, "gbp"), "mismatch", false},
		"lower with code":   {ledgerEventDiscount("31", "evt_17", "checkout.session.completed", "paid", 4950, 4950, "gbp", "pi_test_abc123"), "granted", true},
		"tax on top":        {ledgerEvent("evt_18", "checkout.session.completed", "paid", 11880, "gbp"), "granted", true},
	}
	for name, tc := range cases {
		h := ledgerWebhookHost(t, false, "open", true)
		_, word := replyStatus(t, serveStripeWebhook(signedWebhook(tc.event)))
		if word != tc.want {
			t.Errorf("%s: %q, want %q", name, word, tc.want)
		}
		if got := len(planSQLCalls(h, "UPDATE lst_credits SET status = 'paid'")) == 1; got != tc.grant {
			t.Errorf("%s: granted = %v, want %v", name, got, tc.grant)
		}
	}
}

func TestLedgerWebhookEndedSession(t *testing.T) {
	h := ledgerWebhookHost(t, false, "open", true)
	if _, word := replyStatus(t, serveStripeWebhook(signedWebhook(ledgerEvent("evt_12", "checkout.session.expired", "unpaid", 0, "gbp")))); word != "cancelled" {
		t.Errorf("expired: %q", word)
	}
	if len(planSQLCalls(h, "SET status = 'expired'")) != 1 || len(planSQLCalls(h, "SET status = 'paid'")) != 0 {
		t.Error("an ended session did not expire the purchase, or granted")
	}
}

// Only the shipped four event types act: a refund changes nothing (ISC-8).
func TestLedgerWebhookRefundIsIgnored(t *testing.T) {
	h := ledgerWebhookHost(t, false, "paid", true)
	body := `{"id":"evt_13","type":"charge.refunded","data":{"object":{"id":"cs_test_c31","client_reference_id":"lcr-31","payment_status":"paid","currency":"gbp"}}}`
	if code, word := replyStatus(t, serveStripeWebhook(signedWebhook(body))); code != 200 || word != "ignored" {
		t.Errorf("refund: %d %q", code, word)
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("a refund event reached the database: %d calls", len(h.dbCalls()))
	}
}

func TestLedgerWebhookDatabaseErrorIs503(t *testing.T) {
	h := ledgerWebhookHost(t, false, "open", true)
	base := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == ledgerGrantSQL {
			return "", errNoRows
		}
		return base(c)
	}
	code, word := replyStatus(t, serveStripeWebhook(signedWebhook(ledgerEvent("evt_14", "checkout.session.completed", "paid", 9900, "gbp"))))
	if code != http.StatusServiceUnavailable || word != "unavailable" {
		t.Errorf("%d %q, want 503", code, word)
	}
	if len(planSQLCalls(h, "INSERT INTO lst_stripe_events")) != 0 {
		t.Error("an event was recorded after a failed grant")
	}
}

func TestLedgerWebhookSQLAvoidsGuardWords(t *testing.T) {
	for _, q := range []string{ledgerOfSessionSQL, ledgerEndedSQL, ledgerEventSQL} {
		assertGuardWords(t, q)
	}
}
