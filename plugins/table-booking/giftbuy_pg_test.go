package main

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// pgToken is a form token issued a minute ago under the key of the pg host.
func pgToken(t *testing.T) string {
	t.Helper()
	key, err := hmacKey()
	if err != nil {
		t.Fatal(err)
	}
	orig := now
	now = func() time.Time { return orig().Add(-time.Minute) }
	defer func() { now = orig }()
	return formToken(key)
}

// publicPost posts a form to a public route of the pg host.
func publicPost(t *testing.T, pattern string, kv ...string) sdk.HTTPResponse {
	t.Helper()
	res, err := serve(sdk.HTTPRequest{Method: "POST", Pattern: pattern,
		Headers: map[string]string{"content-type": "application/x-www-form-urlencoded", "origin": "https://restaurant.example"},
		Body:    form(append(kv, "ft", pgToken(t))...).Encode()})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

var buyBase = []string{"buyer_name", "Ana Reis", "buyer_email", "ana@example.com", "recipient_name", "Rui", "recipient_email", "rui@example.com", "message", "Enjoy"}

func buyKV(extra ...string) []string { return append(append([]string{}, buyBase...), extra...) }

func TestBuyCreatesPendingAndSessionPG(t *testing.T) {
	e := openPG(t)
	f := withFakeStripe(t, e)
	e.settings = withKeys(`{"venue_name":"The Cellar"}`)
	res := publicPost(t, "/gift-cards/buy", buyKV("kind", "amount", "preset", "5000", "amount", "1")...)
	path, q := location(t, res)
	if path != "/gift-cards" || q.Get("step") != "pay" || len(q.Get("t")) != 32 {
		t.Fatalf("redirect %s?%v", path, q)
	}
	var row struct {
		ID      int64  `json:"id"`
		State   string `json:"state"`
		Kind    string `json:"kind"`
		Amount  int64  `json:"amount_cents"`
		Balance int64  `json:"balance_cents"`
		Session string `json:"stripe_session_id"`
		URL     string `json:"checkout_url"`
		Sealed  bool   `json:"sealed"`
		Tail    string `json:"code_tail"`
		Until   any    `json:"valid_until"`
	}
	if err := dbJSON(`SELECT to_jsonb(g) FROM (SELECT id, state, kind, amount_cents, balance_cents, stripe_session_id, checkout_url,
		secret_sealed IS NOT NULL AS sealed, code_tail, valid_until FROM tb_gift_cards) g`, &row); err != nil {
		t.Fatal(err)
	}
	if row.State != "pending" || row.Kind != "money" || row.Amount != 5000 || row.Balance != 0 || !row.Sealed || row.Until != nil || row.Session == "" || row.URL == "" {
		t.Errorf("row %+v", row)
	}
	reqs := f.calls("POST /v1/checkout/sessions")
	if len(reqs) != 1 {
		t.Fatalf("%d sessions", len(reqs))
	}
	form := reqs[0].Form
	id := strconv.FormatInt(row.ID, 10)
	if form.Get("line_items[0][price_data][unit_amount]") != "5000" || form.Get("metadata[tb_kind]") != "gift" || form.Get("metadata[tb_gift]") != id ||
		form.Get("client_reference_id") != "gift-"+id || form.Get("allow_promotion_codes") != "" {
		t.Errorf("session form %v", form)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_ledger`); n != 0 {
		t.Errorf("%d ledger lines before payment", n)
	}
	// The sealed pair opens to the token the redirect carries.
	var sealed string
	if err := dbJSON(`SELECT to_jsonb(secret_sealed) FROM tb_gift_cards`, &sealed); err != nil {
		t.Fatal(err)
	}
	if tok, code, ok := openGiftPair(row.ID, sealed); !ok || tok != q.Get("t") || normaliseCode(code) != code || code[len(code)-4:] != row.Tail {
		t.Errorf("sealed pair %q %q %v", tok, code, ok)
	}
}

func TestBuyExperiencePricePG(t *testing.T) {
	e := openPG(t)
	f := withFakeStripe(t, e)
	seedVenue(t, e, 1)
	seed(t, e, `INSERT INTO tb_experiences (code, name, service_id, area_id, weekdays, times)
		VALUES ('tasting', 'Tasting', (SELECT id FROM tb_services), (SELECT id FROM tb_areas WHERE code = 'inside'), '{5}', '{19:30}')`)
	e.entries = `[{"slug":"t","name":"Tasting","status":"published","attributes":{"code":"tasting","price_per_person":"85.00","guests_min":2,"guests_max":4}}]`
	e.settings = withKeys("{}")
	if _, q := location(t, publicPost(t, "/gift-cards/buy", buyKV("kind", "experience", "exp", "tasting", "party", "3", "price", "1")...)); q.Get("step") != "pay" {
		t.Fatalf("step %v", q)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_cards WHERE kind = 'experience' AND amount_cents = 25500 AND party = 3
		AND experience_code = 'tasting' AND experience_name = 'Tasting'`); n != 1 {
		t.Error("the card does not carry the entry price times the party")
	}
	if got := f.calls("POST /v1/checkout/sessions")[0].Form.Get("line_items[0][price_data][unit_amount]"); got != "25500" {
		t.Errorf("session amount %s", got)
	}
	// A party outside the entry, or an unknown experience, buys nothing.
	for _, kv := range [][]string{{"exp", "tasting", "party", "5"}, {"exp", "tasting", "party", "1"}, {"exp", "nope", "party", "2"}} {
		_, q := location(t, publicPost(t, "/gift-cards/buy", buyKV(append([]string{"kind", "experience"}, kv...)...)...))
		if q.Get("step") == "pay" {
			t.Errorf("%v accepted", kv)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_cards`); n != 1 {
		t.Errorf("%d cards", n)
	}
}

func TestBuySessionErrorLeavesPendingPG(t *testing.T) {
	e := openPG(t)
	f := withFakeStripe(t, e)
	e.settings = withKeys("{}")
	f.failPath("POST /v1/checkout/sessions", http.StatusServiceUnavailable, `{}`)
	_, q := location(t, publicPost(t, "/gift-cards/buy", buyKV("kind", "amount", "preset", "2500")...))
	if q.Get("step") != "unavailable" {
		t.Errorf("step %v", q)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_cards WHERE state = 'pending' AND stripe_session_id IS NULL`); n != 1 {
		t.Error("the card is not left pending")
	}
}

func TestBuyAttachFailureExpiresSessionPG(t *testing.T) {
	e := openPG(t)
	f := withFakeStripe(t, e)
	e.settings = withKeys("{}")
	// An id the provider check accepts but the table refuses makes the attach fail.
	f.failPath("POST /v1/checkout/sessions", http.StatusOK, `{"id":"cs_test-dash","url":"https://checkout.stripe.com/c/pay/x"}`)
	_, q := location(t, publicPost(t, "/gift-cards/buy", buyKV("kind", "amount", "preset", "2500")...))
	if q.Get("step") != "unavailable" {
		t.Errorf("step %v", q)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_cards WHERE state = 'pending' AND stripe_session_id IS NULL`); n != 1 {
		t.Error("the card is not left pending")
	}
	if n := len(f.calls("POST /v1/checkout/sessions/cs_test-dash/expire")); n != 1 {
		t.Errorf("%d expire calls", n)
	}
}

func TestBuyBadCheckoutAddressPG(t *testing.T) {
	e := openPG(t)
	f := withFakeStripe(t, e)
	e.settings = withKeys("{}")
	f.failPath("POST /v1/checkout/sessions", http.StatusOK, `{"id":"cs_test_ok","url":"http://not-allowed.example/x"}`)
	_, q := location(t, publicPost(t, "/gift-cards/buy", buyKV("kind", "amount", "preset", "2500")...))
	if q.Get("step") != "unavailable" {
		t.Errorf("step %v", q)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_cards WHERE stripe_session_id IS NOT NULL`); n != 0 {
		t.Error("a bad checkout address was stored")
	}
}

func TestBuyPendingCapPG(t *testing.T) {
	e := openPG(t)
	withFakeStripe(t, e)
	e.settings = withKeys("{}")
	seed(t, e, `INSERT INTO tb_gift_cards (kind, currency, amount_cents, prefix, code_tail, code_hash, token_hash, send_at)
		SELECT 'money', 'EUR', 1000, 'GC', 'ABCD', 'c' || g, 't' || g, now() FROM generate_series(1, 50) g`)
	_, q := location(t, publicPost(t, "/gift-cards/buy", buyKV("kind", "amount", "preset", "2500")...))
	if q.Get("step") != "busy" {
		t.Errorf("step %v", q)
	}
}
