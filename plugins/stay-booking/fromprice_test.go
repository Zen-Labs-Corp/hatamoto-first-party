package main

import (
	"encoding/json"
	"errors"
	"strings"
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
	h.settings = `{"currency":"EUR","prices_include_tax":true,"stripe_secret_key":"sk_test_abcdefghij12","stripe_webhook_secret":"whsec_abcdefghij12"}`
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
	h.settings = `{"currency":"EUR","prices_include_tax":false,"tax_percent":10,"stripe_secret_key":"sk_test_abcdefghij12","stripe_webhook_secret":"whsec_abcdefghij12"}`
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

func TestFromPriceKeylessSettingOff(t *testing.T) {
	h := priceHost(t, "13900")
	h.settings = `{"currency":"EUR","prices_include_tax":true}`
	if got := fromPrice(t, `["r1"]`); got != "" {
		t.Errorf("keyless, pay at hotel off: %q", got)
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("db calls: %+v", h.dbCalls())
	}
}

func TestFromPriceKeylessHotelOnly(t *testing.T) {
	h := priceHost(t, "13900")
	h.settings = `{"currency":"EUR","prices_include_tax":true,"allow_pay_at_hotel":true}`
	if got := fromPrice(t, `["r1"]`); got != "from EUR 139" {
		t.Errorf("got %q", got)
	}
	if c := h.dbCalls(); len(c) != 1 || c[0].args[1] != true {
		t.Errorf("calls = %+v", c)
	}
}

func roomPathHost(h *fakeHost, cell string) {
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn == sdk.FnEntitiesGet && (a["path"] == "/rooms/garden-double") {
			return cell, nil
		}
		return "", &sdk.HostError{Code: sdk.ErrNotFound, Message: "no"}
	}
}

func TestFromPricePath(t *testing.T) {
	h := priceHost(t, "13900")
	roomPathHost(h, `{"id":"r1","schema_slug":"room"}`)
	if got := fromPrice(t, `["/rooms/garden-double"]`); got != "from EUR 139" {
		t.Errorf("got %q", got)
	}
	if c := h.dbCalls(); len(c) != 1 || c[0].args[0] != "r1" {
		t.Errorf("db calls = %+v", c)
	}
	if len(h.entityCalls) != 1 {
		t.Errorf("entity calls = %d", len(h.entityCalls))
	}
	// A localized path is the translated entry, which has its own id and
	// no prices here, so it renders nothing.
	if got := fromPrice(t, `["/xx/rooms/garden-double"]`); got != "" {
		t.Errorf("locale prefix: %q", got)
	}
}

func TestFromPricePathNotRoom(t *testing.T) {
	h := priceHost(t, "13900")
	roomPathHost(h, `{"id":"p1","schema_slug":"page"}`)
	if got := fromPrice(t, `["/rooms/garden-double"]`); got != "" {
		t.Errorf("not a room: %q", got)
	}
	if got := fromPrice(t, `["/rooms/unknown"]`); got != "" {
		t.Errorf("unknown path: %q", got)
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("db calls = %+v", h.dbCalls())
	}
	h.entities = nil
	if got := fromPrice(t, `["/rooms/garden-double"]`); got != "" {
		t.Errorf("host unavailable: %q", got)
	}
}

func TestFromPriceBadPathNoHostCall(t *testing.T) {
	h := priceHost(t, "13900")
	roomPathHost(h, `{"id":"r1","schema_slug":"room"}`)
	for _, p := range []string{"/", "//rooms/x", "/rooms//x", "/rooms/../x", "/rooms/a.b", "/rooms/a b", "/rooms/x?y=1", "rooms/x/", "/" + strings.Repeat("a", 200)} {
		arg, _ := json.Marshal([]string{p})
		if got := fromPrice(t, string(arg)); got != "" {
			t.Errorf("%q = %q", p, got)
		}
	}
	if len(h.entityCalls) != 0 || len(h.dbCalls()) != 0 {
		t.Errorf("host called: %d entity, %d db", len(h.entityCalls), len(h.dbCalls()))
	}
}
