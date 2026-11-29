package main

import (
	"encoding/json"
	"errors"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func fromPrice(t *testing.T, arg string) string {
	t.Helper()
	out, err := guest.Handle(guest.FuncExport(funcFromPrice), []byte(arg))
	if err != nil {
		t.Fatalf("the func returned an error: %v", err)
	}
	return string(out)
}

// priceHost answers the lowest-price query with cents (JSON null for none).
func priceHost(t *testing.T, cents string) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"currency":"EUR","prices_include_tax":true}`
	h.answer = func(c call) (string, error) {
		return `{"cents":` + cents + `}`, nil
	}
	return h
}

func TestFromPrice(t *testing.T) {
	h := priceHost(t, "13900")
	if got := fromPrice(t, `["r1"]`); got != "from EUR 139" {
		t.Errorf("got %q", got)
	}
	if c := h.dbCalls(); len(c) != 1 || c[0].args[0] != "r1" {
		t.Errorf("calls = %+v", c)
	}
	// A price in cents is rounded up to the whole unit.
	priceHost(t, "13901")
	if got := fromPrice(t, `["r1"]`); got != "from EUR 140" {
		t.Errorf("got %q", got)
	}
	// Tax on top of the prices is added by the adapter.
	h = priceHost(t, "10000")
	h.settings = `{"currency":"EUR","prices_include_tax":false,"tax_percent":10}`
	if got := fromPrice(t, `["r1"]`); got != "from EUR 110" {
		t.Errorf("tax on top: %q", got)
	}
}

func TestFromPriceUnknownEmpty(t *testing.T) {
	priceHost(t, "null")
	if got := fromPrice(t, `["nope"]`); got != "" {
		t.Errorf("a room without a price: %q", got)
	}
	for _, arg := range []string{`[]`, `[1]`, `[null]`, `["a b"]`, `["../x"]`, `[""]`, `["r1","r2"]`, `[{"a":1}]`} {
		if got := fromPrice(t, arg); got != "" {
			t.Errorf("%s = %q", arg, got)
		}
	}
}

func TestFromPriceFailsOpen(t *testing.T) {
	h := priceHost(t, "13900")
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"} }
	if got := fromPrice(t, `["r1"]`); got != "" {
		t.Errorf("db error: %q", got)
	}
	h.answer = func(call) (string, error) { panic("boom") }
	if got := fromPrice(t, `["r1"]`); got != "" {
		t.Errorf("panic: %q", got)
	}
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(string, any, any) error { return errors.New("host gone") }
	if got := fromPrice(t, `["r1"]`); got != "" {
		t.Errorf("settings error: %q", got)
	}
}

func TestFromPriceWithoutKeys(t *testing.T) {
	h := priceHost(t, "13900")
	if h.settings == "" || json.Valid([]byte(h.settings)) == false {
		t.Fatal("bad fixture")
	}
	if got := fromPrice(t, `["r1"]`); got != "from EUR 139" {
		t.Errorf("without Stripe keys: %q", got)
	}
}
