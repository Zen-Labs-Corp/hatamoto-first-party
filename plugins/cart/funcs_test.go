package main

import (
	"encoding/json/jsontext"
	"testing"

	"hatamoto.dev/sdk"
)

const plainProductJSON = `{"id":"p1","schema_slug":"product","name":"Tee","status":"published","path":"/products/tee","attributes":{"price":14}}`

func availabilityHost(t *testing.T, product, stock string) *fakeHost {
	h := hostWithProduct(t, product)
	h.answer = func(c call) (string, error) { return stock, nil }
	return h
}

func availText(t *testing.T, args ...string) string {
	t.Helper()
	var vals []jsontext.Value
	for _, a := range args {
		vals = append(vals, jsontext.Value(a))
	}
	text, err := availabilityFunc(vals)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	return text
}

func TestAvailabilityFuncTexts(t *testing.T) {
	for _, c := range []struct{ name, stock, settings, want string }{
		{"sold out", `{"p1":{"":0}}`, `{}`, "Sold out"},
		{"low", `{"p1":{"":2}}`, `{}`, "Only 2 left"},
		{"plenty", `{"p1":{"":40}}`, `{}`, ""},
		{"untracked", `{}`, `{"new_product_stock":"untracked"}`, ""},
		{"no row sold out", `{}`, `{}`, "Sold out"},
	} {
		h := availabilityHost(t, plainProductJSON, c.stock)
		h.settings = c.settings
		if got := availText(t, `"p1"`); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAvailabilityFuncBadArgs(t *testing.T) {
	h := availabilityHost(t, plainProductJSON, `{"p1":{"":0}}`)
	for _, args := range [][]string{nil, {`7`}, {`"../x"`}, {`"/products/tee"`}, {`null`}, {`{"a":1}`}} {
		if got := availText(t, args...); got != "" {
			t.Errorf("args %v: got %q", args, got)
		}
	}
	if h.entityCalls != 0 {
		t.Errorf("a bad argument reached the host (%d calls)", h.entityCalls)
	}
	if got := availText(t, `"p1"`, `"extra"`); got != "Sold out" {
		t.Errorf("two args: got %q", got)
	}
}

func TestAvailabilityFuncHostFailure(t *testing.T) {
	newFakeHost(t) // entities.get unavailable
	if got := availText(t, `"p1"`); got != "" {
		t.Errorf("entity failure: %q", got)
	}
	h := availabilityHost(t, plainProductJSON, "")
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	if got := availText(t, `"p1"`); got != "" {
		t.Errorf("db failure: %q", got)
	}
	callHost = func(string, any, any) error { panic("boom") }
	if got := availText(t, `"p1"`); got != "" {
		t.Errorf("panic: %q", got)
	}
}

func TestAvailabilityFuncDraft(t *testing.T) {
	draft := `{"id":"p1","schema_slug":"product","name":"Tee","status":"draft","path":"/products/tee","attributes":{"price":14}}`
	availabilityHost(t, draft, `{"p1":{"":0}}`)
	if got := availText(t, `"p1"`); got != "" {
		t.Errorf("draft: %q", got)
	}
}
