package main

import (
	"encoding/json"
	"math"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func TestMonthlyPayment(t *testing.T) {
	for _, c := range []struct {
		price int64
		dep   int
		rate  float64
		years int
		want  int64
	}{
		{425000, 10, 5, 25, 2236},
		{100000, 0, 6, 30, 600},
		{200000, 0, 0, 25, 667},
		{250000, 25, 4.5, 20, 1186},
	} {
		in, ok := clampInput(payInput{c.price, c.dep, c.rate, c.years})
		if !ok {
			t.Fatalf("%+v not ok", c)
		}
		if got := monthlyPayment(in); got != c.want {
			t.Errorf("%+v: monthly = %d, want %d", c, got, c.want)
		}
	}
}

func TestClampInput(t *testing.T) {
	for _, p := range []int64{0, -1, 1_000_000_000_000} {
		if _, ok := clampInput(payInput{p, 10, 5, 25}); ok {
			t.Errorf("price %d must not be ok", p)
		}
	}
	in, ok := clampInput(payInput{maxPriceUnits, 96, 30, 0})
	if !ok || in.DepositPct != 95 || in.RatePct != 25 || in.Years != 1 {
		t.Errorf("high clamp = %+v %v", in, ok)
	}
	in, _ = clampInput(payInput{1, -5, -3, 99})
	if in.DepositPct != 0 || in.RatePct != 0 || in.Years != 50 {
		t.Errorf("low clamp = %+v", in)
	}
	in, _ = clampInput(payInput{1, 0, math.NaN(), 5})
	if in.RatePct != 0 {
		t.Errorf("NaN rate = %v", in.RatePct)
	}
	for _, price := range []int64{1, maxPriceUnits} {
		for _, dep := range []int{-1, 0, 95, 96} {
			for _, rate := range []float64{-1, 0, 0.01, 25, 26, math.Inf(1)} {
				for _, years := range []int{0, 1, 50, 51} {
					in, ok := clampInput(payInput{price, dep, rate, years})
					m := monthlyPayment(in)
					if !ok || m < 0 || math.IsNaN(float64(m)) {
						t.Fatalf("%+v gives %d", in, m)
					}
				}
			}
		}
	}
}

func payRowJSON(price string, period string) string {
	return `{"price_minor":` + price + `,"currency":"GBP","path":"/for-sale/seaview","period":` + period + `,"status":"available"}`
}

func callPayment(t *testing.T, args ...string) string {
	t.Helper()
	raw := make([]json.RawMessage, len(args))
	for i, a := range args {
		raw[i], _ = json.Marshal(a)
	}
	in, _ := json.Marshal(raw)
	out, err := guest.Handle(guest.FuncExport("payment"), in)
	if err != nil {
		t.Fatalf("the func returned an error: %v", err)
	}
	return string(out)
}

func TestPaymentFunc(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return payRowJSON("42500000", "null"), nil }
	if got := callPayment(t, "e1"); got != "10;£2,236;25;5" {
		t.Errorf("full = %q", got)
	}
	for field, want := range map[string]string{"deposit": "10", "monthly": "£2,236", "years": "25", "rate": "5", "price": "425000", "nope": ""} {
		if got := callPayment(t, "e1", field); got != want {
			t.Errorf("field %s = %q, want %q", field, got, want)
		}
	}
	h.settings = `{"payment_deposit_percent":25,"payment_rate_percent":4.5,"payment_years":20}`
	h.answer = func(call) (string, error) { return payRowJSON("25000000", `"none"`), nil }
	if got := callPayment(t, "e1"); got != "25;£1,186;20;4.5" {
		t.Errorf("settings = %q", got)
	}
	for _, c := range h.dbCalls() {
		if c.fn != sdk.FnDBQuery {
			t.Errorf("host call %s: the func must only read", c.fn)
		}
	}
	if len(h.kvCalls) != 0 || len(h.logs) != 0 {
		t.Errorf("kv %v logs %v", h.kvCalls, h.logs)
	}
}

func TestPaymentFuncEmpty(t *testing.T) {
	h := newFakeHost(t)
	for name, answer := range map[string]func(call) (string, error){
		"rent":     func(call) (string, error) { return payRowJSON("200000", `"month"`), nil },
		"no price": func(call) (string, error) { return payRowJSON("null", "null"), nil },
		"no row":   func(call) (string, error) { return "null", nil },
		"junk":     func(call) (string, error) { return `"junk"`, nil },
		"error": func(call) (string, error) {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		},
	} {
		h.answer = answer
		if got := callPayment(t, "e1"); got != "" {
			t.Errorf("%s: %q", name, got)
		}
		if got := callPayment(t, "e1", "monthly"); got != "" {
			t.Errorf("%s monthly: %q", name, got)
		}
	}
	h.answer = func(call) (string, error) { return payRowJSON("42500000", "null"), nil }
	before := len(h.dbCalls())
	for _, id := range []string{"", "a b", "e1;drop", "<script>"} {
		if got := callPayment(t, id); got != "" {
			t.Errorf("id %q: %q", id, got)
		}
	}
	if len(h.dbCalls()) != before {
		t.Error("a bad id must not reach the database")
	}
	if got, err := guest.Handle(guest.FuncExport("payment"), []byte(`[1,2,3]`)); err != nil || len(got) != 0 {
		t.Errorf("three args: %q %v", got, err)
	}
	if got, err := guest.Handle(guest.FuncExport("payment"), []byte(`[7]`)); err != nil || len(got) != 0 {
		t.Errorf("number id: %q %v", got, err)
	}
	if len(h.kvCalls) != 0 {
		t.Errorf("kv calls %v", h.kvCalls)
	}
}

func payRowQualifierJSON(price, qualifier string) string {
	return `{"price_minor":` + price + `,"currency":"GBP","path":"/for-sale/seaview","period":null,"qualifier":"` + qualifier + `","status":"available"}`
}

// An entry whose qualifier is on_request has no price to estimate from: every
// form of the func gives "".
func TestPaymentFuncOnRequest(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return payRowQualifierJSON("42500000", "on_request"), nil }
	for _, field := range []string{"", "price", "monthly", "deposit"} {
		args := []string{"e1"}
		if field != "" {
			args = append(args, field)
		}
		if got := callPayment(t, args...); got != "" {
			t.Errorf("on_request %q = %q", field, got)
		}
	}
	h.answer = func(call) (string, error) { return payRowQualifierJSON("42500000", "guide_price"), nil }
	if got := callPayment(t, "e1", "price"); got != "425000" {
		t.Errorf("other qualifier price = %q", got)
	}
}

func TestPaymentFuncSettingsFailureIsEmpty(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return payRowJSON("42500000", "null"), nil }
	h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	if got := callPayment(t, "e1"); got != "" {
		t.Errorf("func = %q", got)
	}
	if n := len(h.dbCalls()); n != 0 {
		t.Errorf("%d db calls without settings", n)
	}
}
