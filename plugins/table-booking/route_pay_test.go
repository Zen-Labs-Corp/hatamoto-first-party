package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func payBooking(kind string, extra string) string {
	return strings.Replace(heldBooking, `"confirm_text":""`, `"confirm_text":"","pay_kind":"`+kind+`","pay_cents":4000,"noshow_fee_cents":4000,"per_guest_cents":2000,"currency":"EUR","details_saved":true`+extra, 1)
}

func payPost(extra ...string) sdk.HTTPRequest {
	return formPost("/book/pay", append([]string{"t", strings.Repeat("a", 32)}, extra...)...)
}

// payHost is a flow host whose startPay and session record statements answer
// like the database: found, nothing open, no customer yet.
func payHost(t *testing.T, kind, extra string) (*flowHost, *fakeStripe) {
	h := newFlowHost(t, nil)
	h.booking = payBooking(kind, extra)
	f := withFakeStripeHost(t, h.fakeHost)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "WITH b AS (SELECT b.id, b.hold_id, b.stripe_customer_id"):
			return `{"found":true,"attempt":0,"open":false,"customer":null,"currency":"EUR","cents":4000,"extended":1}`, nil
		case strings.HasPrefix(c.sql, "INSERT INTO tb_payments"), strings.HasPrefix(c.sql, "UPDATE tb_bookings SET stripe_customer_id"):
			return `null`, nil
		}
		return inner(c)
	}
	return h, f
}

func startCalls(h *flowHost) []call {
	var out []call
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "WITH b AS (SELECT b.id, b.hold_id, b.stripe_customer_id") {
			out = append(out, c)
		}
	}
	return out
}

// TestPayIgnoresTamperedFields: amount, party and rule in the form change
// nothing; the Checkout amount is the row's.
func TestPayIgnoresTamperedFields(t *testing.T) {
	h, f := payHost(t, "deposit", "")
	res, _ := serve(payPost("amount", "1", "party", "99", "rule", "0", "price", "1", "agree", "1"))
	path, q := location(t, res)
	if path != "/reserve/details" || q.Get("step") != "pay" {
		t.Fatalf("redirect %s?%v", path, q)
	}
	reqs := f.calls("POST /v1/checkout/sessions")
	if len(reqs) != 1 {
		t.Fatalf("%d sessions", len(reqs))
	}
	form := reqs[0].Form
	if form.Get("line_items[0][price_data][unit_amount]") != "4000" || form.Get("mode") != "payment" ||
		form.Get("metadata[tb_booking]") != "9" || form.Get("metadata[tb_kind]") != "deposit" {
		t.Errorf("session form %v", form)
	}
	// The statement carries the booking row's kind, not a form value.
	if sc := startCalls(h); len(sc) != 1 || sc[0].args[0] != int64(9) || sc[0].args[1] != "deposit" {
		t.Errorf("start calls %v", sc)
	}
	if form.Get("success_url") != "https://example.com/reserve/confirmed?t="+strings.Repeat("a", 32) {
		t.Errorf("success_url %q", form.Get("success_url"))
	}
	if form.Get("allow_promotion_codes") != "" {
		t.Error("promotion codes are off by default")
	}
}

func TestPayUnknownOptionNoCheckout(t *testing.T) {
	h, f := payHost(t, "prepaid", `,"experience_code":"tasting","experience_name":"Tasting"`)
	origin := h.entities
	h.entities = func(fn string, a map[string]any) (string, error) {
		if a["schema_slug"] == experienceSchema {
			return tastingEntries, nil
		}
		return origin(fn, a)
	}
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "SELECT to_jsonb(e) FROM tb_experiences") {
			return tastingRow, nil
		}
		return inner(c)
	}
	res, _ := serve(payPost("option", "Free drinks"))
	if path, q := location(t, res); path != "/reserve/details" || q.Get("step") != "option" {
		t.Errorf("unknown option: %s?%v", path, q)
	}
	if f.fetches() != 0 || len(startCalls(h)) != 0 {
		t.Errorf("%d Stripe calls, %d start statements for an unknown option", f.fetches(), len(startCalls(h)))
	}
	// A known price goes through with the total from the entry.
	res, _ = serve(payPost())
	if path, q := location(t, res); path != "/reserve/details" || q.Get("step") != "pay" {
		t.Errorf("plain price: %s?%v", path, q)
	}
	sc := startCalls(h)
	if len(sc) != 1 || sc[0].args[3] != "" || sc[0].args[4] != int64(8500) || sc[0].args[5] != int64(17000) {
		t.Errorf("start args %v", sc)
	}
}

func TestPayNeedsAgreeForGuarantee(t *testing.T) {
	h, f := payHost(t, "guarantee", "")
	res, _ := serve(payPost())
	if path, q := location(t, res); path != "/reserve/details" || q.Get("step") != "agree" {
		t.Errorf("no tick: %s?%v", path, q)
	}
	if f.fetches() != 0 || len(startCalls(h)) != 0 {
		t.Error("nothing may start without the tick")
	}
	res, _ = serve(payPost("agree", "1"))
	if path, q := location(t, res); path != "/reserve/details" || q.Get("step") != "pay" {
		t.Errorf("ticked: %s?%v", path, q)
	}
	if n := len(f.calls("POST /v1/customers")); n != 1 {
		t.Errorf("%d customers", n)
	}
	reqs := f.calls("POST /v1/checkout/sessions")
	if len(reqs) != 1 || reqs[0].Form.Get("mode") != "setup" || reqs[0].Form.Get("customer") == "" ||
		!strings.Contains(reqs[0].Form.Get("custom_text[submit][message]"), "€40") {
		t.Errorf("session %v", reqs)
	}
}

func TestPayKeysMissingAsksToCall(t *testing.T) {
	h, f := payHost(t, "deposit", "")
	h.settings = `{"timezone":"Europe/Lisbon"}`
	res, _ := serve(payPost("agree", "1"))
	if path, q := location(t, res); path != "/reserve/details" || q.Get("step") != "call" {
		t.Errorf("no keys: %s?%v", path, q)
	}
	if f.fetches() != 0 || len(startCalls(h)) != 0 {
		t.Error("nothing may start without keys")
	}
}

func TestPayRefusesBookingsThatCannotPay(t *testing.T) {
	h, f := payHost(t, "none", "")
	res, _ := serve(payPost("agree", "1"))
	if path, _ := location(t, res); path != "/reserve/details" || f.fetches() != 0 {
		t.Errorf("pay_kind none: %s", path)
	}
	h.booking = strings.Replace(payBooking("deposit", ""), `"details_saved":true`, `"details_saved":false`, 1)
	res, _ = serve(payPost())
	if _, q := location(t, res); q.Get("step") != "" || f.fetches() != 0 {
		t.Errorf("details not saved: %v", q)
	}
	h.booking = strings.Replace(payBooking("deposit", ""), `"held"`, `"confirmed"`, 1)
	res, _ = serve(payPost())
	if path, _ := location(t, res); path != "/reserve/confirmed" || f.fetches() != 0 {
		t.Errorf("confirmed: %s", path)
	}
	h.booking = strings.Replace(payBooking("deposit", ""), `"held"`, `"expired"`, 1)
	res, _ = serve(payPost())
	if path, q := location(t, res); path != "/reserve" || q.Get("step") != "lapsed" {
		t.Errorf("expired: %s?%v", path, q)
	}
}

func TestPayPromoOnlyForPayments(t *testing.T) {
	h, f := payHost(t, "deposit", "")
	h.settings = withKeys(`{"timezone":"Europe/Lisbon","allow_promotion_codes":true}`)
	serve(payPost())
	if reqs := f.calls("POST /v1/checkout/sessions"); len(reqs) != 1 || reqs[0].Form.Get("allow_promotion_codes") != "true" {
		t.Errorf("deposit with promo: %v", reqs)
	}
	h2, f2 := payHost(t, "guarantee", "")
	h2.settings = withKeys(`{"timezone":"Europe/Lisbon","allow_promotion_codes":true}`)
	serve(payPost("agree", "1"))
	if reqs := f2.calls("POST /v1/checkout/sessions"); len(reqs) != 1 || reqs[0].Form.Get("allow_promotion_codes") != "" {
		t.Errorf("guarantee with promo: %v", reqs)
	}
}

func TestPaySQLGuardWords(t *testing.T) {
	for _, s := range []string{startPaySQL, recordSessionSQL, setCustomerSQL, saveDetailsSQL, storedDetailsSQL} {
		assertGuardWords(t, s)
	}
}

// TestDetailsOfPayableBookingGoToPayStep: the details are saved, nothing is
// confirmed, and the guest is sent to the pay step; the limit is checked first.
func TestDetailsOfPayableBookingGoToPayStep(t *testing.T) {
	h := newFlowHost(t, nil)
	h.booking = payBooking("deposit", "")
	saves, limit := 0, "0"
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "WITH u AS (UPDATE tb_bookings SET name"):
			saves++
			return `{"saved":true}`, nil
		case strings.HasPrefix(c.sql, "SELECT to_jsonb(count(*)) FROM tb_bookings WHERE email"):
			return limit, nil
		}
		return inner(c)
	}
	res, _ := serve(detailsPost("notes", "vegan"))
	if path, q := location(t, res); path != "/reserve/details" || q.Get("step") != "pay" || saves != 1 || h.confirmed != 0 {
		t.Errorf("save: %s?%v saves %d confirmed %d", path, q, saves, h.confirmed)
	}
	h.sealOff = true
	res, _ = serve(detailsPost("notes", "vegan"))
	if _, q := location(t, res); q.Get("step") != "nonote" || saves != 2 {
		t.Errorf("note not sealed: %v", q)
	}
	h.sealOff, limit = false, "5"
	res, _ = serve(detailsPost())
	if _, q := location(t, res); q.Get("step") != "limit" || saves != 2 || h.confirmed != 0 {
		t.Errorf("limit: %v saves %d", q, saves)
	}
}
