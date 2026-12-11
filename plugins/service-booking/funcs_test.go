package main

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk/guest"
)

// callFunc runs a template func through the SDK dispatcher; args is the JSON
// array the host sends.
func callFunc(t *testing.T, name, args string) string {
	t.Helper()
	out, err := guest.Handle(guest.FuncExport(name), []byte(args))
	if err != nil {
		t.Fatalf("%s%s: %v", name, args, err)
	}
	return string(out)
}

func answerWith(cell string) func(call) (string, error) {
	return func(call) (string, error) { return cell, nil }
}

func TestPriceLineFunc(t *testing.T) {
	h := newFakeHost(t)
	h.answer = answerWith(`{"active":true,"bookable":true,"from":6800,"lo":6800,"hi":7500}`)
	if got := callFunc(t, funcPriceLine, `["cut"]`); got != "from 68" {
		t.Errorf("overrides differ = %q", got)
	}
	if got := callFunc(t, funcPriceLine, `["cut",90]`); got != "68 to 90" {
		t.Errorf("with price_to = %q", got)
	}
	if got := callFunc(t, funcPriceLine, `["cut","90"]`); got != "68 to 90" {
		t.Errorf("with string price_to = %q", got)
	}
	if got := callFunc(t, funcPriceLine, `["cut",null]`); got != "from 68" {
		t.Errorf("with null price_to = %q", got)
	}
	if got := callFunc(t, funcPriceLine, `["cut",""]`); got != "from 68" {
		t.Errorf("with empty price_to = %q", got)
	}
	h.answer = answerWith(`{"active":false,"bookable":true,"from":6800,"lo":6800,"hi":6800}`)
	if got := callFunc(t, funcPriceLine, `["cut"]`); got != "" {
		t.Errorf("inactive = %q", got)
	}
	h.answer = answerWith(`{"active":true,"bookable":true,"from":1200,"lo":1200,"hi":1200}`)
	h.settings = `{"currency":"JPY"}`
	if got := callFunc(t, funcPriceLine, `["cut"]`); got != "1200" {
		t.Errorf("JPY = %q", got)
	}
	h.settings = `{"currency":"EUR"}`
	h.answer = answerWith(`{"active":true,"bookable":true,"from":3850,"lo":3850,"hi":3850}`)
	if got := callFunc(t, funcPriceLine, `["cut"]`); got != "38.50" {
		t.Errorf("decimals = %q", got)
	}
}

func TestBookableFunc(t *testing.T) {
	h := newFakeHost(t)
	h.answer = answerWith(`{"active":true,"bookable":true,"from":null,"lo":null,"hi":null}`)
	if got := callFunc(t, funcBookable, `["cut"]`); got != "1" {
		t.Errorf("active and bookable = %q", got)
	}
	h.answer = answerWith(`{"active":true,"bookable":false}`)
	if got := callFunc(t, funcBookable, `["cut"]`); got != "" {
		t.Errorf("not bookable online = %q", got)
	}
	h.answer = answerWith(`{"active":false,"bookable":true}`)
	if got := callFunc(t, funcBookable, `["cut"]`); got != "" {
		t.Errorf("inactive = %q", got)
	}
	h.answer = func(call) (string, error) { return "", errors.New("boom") }
	if got := callFunc(t, funcBookable, `["cut"]`); got != "" {
		t.Errorf("db error = %q", got)
	}
}

func TestStaffLineFunc(t *testing.T) {
	h := newFakeHost(t)
	for _, c := range []struct{ name, cell, want string }{
		{"two roles", `[{"name":"Priya","role":"Stylist"},{"name":"Mia","role":"Senior stylist"}]`, "Stylist or Senior stylist"},
		{"one role", `[{"name":"Priya","role":"Stylist"}]`, "Stylist"},
		{"no roles", `[{"name":"Priya","role":""},{"name":"Mia","role":""}]`, "Priya or Mia"},
		{"four roles", `[{"name":"a","role":"A"},{"name":"b","role":"B"},{"name":"c","role":"C"},{"name":"d","role":"D"}]`, "A, B or C"},
		{"duplicates", `[{"name":"a","role":"Stylist"},{"name":"b","role":"Stylist"},{"name":"c","role":"Colourist"}]`, "Stylist or Colourist"},
		{"five names", `[{"name":"a","role":""},{"name":"b","role":""},{"name":"c","role":""},{"name":"d","role":""}]`, "a, b or c"},
		{"nobody", `[]`, ""},
	} {
		h.answer = answerWith(c.cell)
		if got := callFunc(t, funcStaffLine, `["cut"]`); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestFuncsRejectBadArgs(t *testing.T) {
	h := newFakeHost(t)
	h.answer = answerWith(`{"active":true,"bookable":true,"from":6800,"lo":6800,"hi":6800}`)
	for _, name := range []string{funcPriceLine, funcBookable, funcStaffLine} {
		for _, args := range []string{`[]`, `[1]`, `[null]`, `[{"a":1}]`, `["../x"]`, `[""]`, `["a b"]`, `["cut",1,2]`, `["` + strings.Repeat("a", 65) + `"]`} {
			if got := callFunc(t, name, args); got != "" {
				t.Errorf("%s%s = %q", name, args, got)
			}
		}
	}
	// bookable and staff_line take exactly one argument.
	for _, name := range []string{funcBookable, funcStaffLine} {
		if got := callFunc(t, name, `["cut",90]`); got != "" {
			t.Errorf("%s with two arguments = %q", name, got)
		}
	}
	if len(h.dbCalls()) != 0 || len(h.entityCalls) != 0 {
		t.Errorf("bad arguments made host calls: %+v", h.calls)
	}
}

func TestFuncsFailOpen(t *testing.T) {
	h := newFakeHost(t)
	for _, name := range []string{funcPriceLine, funcBookable, funcStaffLine} {
		h.calls = nil
		h.answer = func(call) (string, error) { return "", errors.New("boom") }
		if got := callFunc(t, name, `["cut"]`); got != "" {
			t.Errorf("%s db error = %q", name, got)
		}
		h.answer = func(call) (string, error) { panic("host blew up") }
		if got := callFunc(t, name, `["cut"]`); got != "" {
			t.Errorf("%s panic = %q", name, got)
		}
		h.answer = answerWith(`"not an object"`)
		if got := callFunc(t, name, `["cut"]`); got != "" {
			t.Errorf("%s odd cell = %q", name, got)
		}
		if n := len(h.dbCalls()); n > 3 {
			t.Errorf("%s made %d db calls for 3 invocations", name, n)
		}
	}
	h.calls = nil
	h.answer = answerWith(`{"active":true,"bookable":true,"from":6800,"lo":6800,"hi":6800}`)
	for _, name := range []string{funcPriceLine, funcBookable, funcStaffLine} {
		h.calls = nil
		callFunc(t, name, `["cut"]`)
		if n := len(h.dbCalls()); n > 1 {
			t.Errorf("%s made %d db calls", name, n)
		}
	}
}

func TestStaffLineSQLGuard(t *testing.T) { assertGuardWords(t, staffLineSQL) }
