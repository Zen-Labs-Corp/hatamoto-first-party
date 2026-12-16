package main

import (
	"testing"
	"time"
)

func buySettings() giftSettings {
	return giftSettings{
		engineSettings: engineSettings{Currency: "EUR", Loc: time.UTC},
		ValidityMonths: 60,
		Presets:        []int64{2500, 5000, 10000},
	}
}

func TestBuyIgnoresPostedAmount(t *testing.T) {
	v := form("kind", "amount", "preset", "5000", "amount", "1", "price", "1", "amount_cents", "1", "other", "20")
	o, code := offerFrom(v, buySettings())
	if code != "" || o.Kind != "money" || o.Amount != 5000 {
		t.Fatalf("offer %+v, %q", o, code)
	}
	// With no preset a posted amount buys nothing.
	if _, code := offerFrom(form("kind", "amount", "amount", "5000"), buySettings()); code != "amount" {
		t.Errorf("posted amount alone: %q", code)
	}
}

func TestBuyPresetMustMatch(t *testing.T) {
	for _, p := range []string{"", "4999", "0", "-2500", "25", "2500.0", "x"} {
		if _, code := offerFrom(form("kind", "amount", "preset", p), buySettings()); code != "amount" {
			t.Errorf("preset %q accepted (%q)", p, code)
		}
	}
	if o, code := offerFrom(form("kind", "amount", "preset", "2500"), buySettings()); code != "" || o.Amount != 2500 {
		t.Errorf("listed preset: %+v %q", o, code)
	}
	if _, code := offerFrom(form("kind", "other"), buySettings()); code != "amount" {
		t.Errorf("unknown kind: %q", code)
	}
}

func TestBuyCustomBounds(t *testing.T) {
	cases := map[string]int64{"10": 1000, "500": 50000, "75": 7500, "9": 0, "501": 0, "0": 0, "": 0, "12.50": 0, "1e2": 0, "-20": 0}
	for in, want := range cases {
		o, code := offerFrom(form("kind", "amount", "preset", "other", "other", in), buySettings())
		if want == 0 {
			if code != "amount" {
				t.Errorf("other %q accepted: %+v", in, o)
			}
			continue
		}
		if code != "" || o.Amount != want {
			t.Errorf("other %q = %+v %q, want %d", in, o, code, want)
		}
	}
}

func TestBuySendAt(t *testing.T) {
	setNow(t, time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC))
	s := buySettings()
	if at, code := giftSendAt("", s); code != "" || !at.Equal(now()) {
		t.Errorf("empty: %v %q", at, code)
	}
	if at, code := giftSendAt("2027-01-01", s); code != "" || !at.Equal(now()) {
		t.Errorf("past: %v %q", at, code)
	}
	if at, code := giftSendAt("2027-02-01", s); code != "" || !at.Equal(time.Date(2027, 2, 1, 8, 0, 0, 0, time.UTC)) {
		t.Errorf("future: %v %q", at, code)
	}
	for _, d := range []string{"2032-01-11", "2027-13-01", "tomorrow"} {
		if _, code := giftSendAt(d, s); code != "date" {
			t.Errorf("%q: %q", d, code)
		}
	}
}

func TestBuyFields(t *testing.T) {
	ok := []string{"buyer_name", "Ana", "buyer_email", "Ana@Example.com", "recipient_name", "Rui", "message", "Happy birthday"}
	f, code := fieldsFrom(form(ok...), buySettings())
	if code != "" || f.BuyerEmail != "ana@example.com" || f.RecipientEmail != "" || f.Message != "Happy birthday" {
		t.Fatalf("%+v %q", f, code)
	}
	for name, kv := range map[string][]string{
		"name":  {"buyer_name", "", "buyer_email", "a@b.co", "recipient_name", "Rui"},
		"email": {"buyer_name", "Ana", "buyer_email", "nope", "recipient_name", "Rui"},
	} {
		if _, code := fieldsFrom(form(kv...), buySettings()); code != name {
			t.Errorf("%s: got %q", name, code)
		}
	}
	if _, code := fieldsFrom(form(append(ok, "recipient_email", "bad")...), buySettings()); code != "email" {
		t.Errorf("bad recipient email: %q", code)
	}
	long := make([]rune, 400)
	for i := range long {
		long[i] = 'é'
	}
	f, _ = fieldsFrom(form(append(ok, "message", string(long))...), buySettings())
	if len([]rune(f.Message)) != giftMessageRunes {
		t.Errorf("message runes = %d", len([]rune(f.Message)))
	}
}

// TestBuyKeysMissingFailsClosed: without Stripe keys nothing is stored and no
// provider call is made.
func TestBuyKeysMissingFailsClosed(t *testing.T) {
	h := holdHost(t, nil)
	h.entities = func(string, map[string]any) (string, error) { return `{"url":"https://example.com/reserve"}`, nil }
	f := withFakeStripeHost(t, h)
	h.settings = `{"timezone":"Europe/Lisbon"}`
	res, _ := serve(formPost("/gift-cards/buy", "kind", "amount", "preset", "2500", "buyer_name", "Ana", "buyer_email", "ana@example.com",
		"recipient_name", "Rui", "ft", freshToken()))
	path, q := location(t, res)
	if path != "/gift-cards" || q.Get("step") != "unavailable" || f.fetches() != 0 {
		t.Errorf("%s?%v, %d fetches", path, q, f.fetches())
	}
	for _, c := range h.calls {
		if len(c.sql) > 11 && c.sql[:11] == "INSERT INTO" && c.sql[12:25] == "tb_gift_cards" {
			t.Error("a card was stored")
		}
	}
}
