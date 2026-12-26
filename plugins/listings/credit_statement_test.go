package main

import (
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func callStatement(t *testing.T) string {
	t.Helper()
	out, err := guest.Handle(guest.FuncExport("credit_statement"), []byte(`[]`))
	if err != nil {
		t.Fatalf("the func returned an error: %v", err)
	}
	return string(out)
}

func TestCreditStatement(t *testing.T) {
	h := newFakeHost(t)
	lastStatement = ""
	t.Cleanup(func() { lastStatement = "" })
	for _, c := range []struct{ raw, want string }{
		{`{"credit_statement":"Text.","credit_frn":"123456"}`, "Text. FRN 123456"},
		{`{"credit_statement":"Text."}`, "Text."},
		{`{"credit_frn":"123456"}`, ""},
		{`{}`, ""},
	} {
		h.settings = c.raw
		if got := callStatement(t); got != c.want {
			t.Errorf("%s = %q, want %q", c.raw, got, c.want)
		}
	}
}

func TestCreditStatementHostErrorWithoutGoodValue(t *testing.T) {
	h := newFakeHost(t)
	lastStatement = ""
	t.Cleanup(func() { lastStatement = "" })
	h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	if got := callStatement(t); got != "" {
		t.Errorf("host error = %q, want empty", got)
	}
}

func TestCreditStatementLastGoodOnHostError(t *testing.T) {
	h := newFakeHost(t)
	lastStatement = ""
	t.Cleanup(func() { lastStatement = "" })
	h.settings = `{"credit_statement":"X","credit_frn":"1"}`
	if got := callStatement(t); got != "X FRN 1" {
		t.Fatalf("good read = %q", got)
	}
	h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	if got := callStatement(t); got != "X FRN 1" {
		t.Errorf("host error = %q, want the last good text", got)
	}
}

func TestCreditStatementRetriesOnce(t *testing.T) {
	h := newFakeHost(t)
	lastStatement = ""
	t.Cleanup(func() { lastStatement = "" })
	h.settings = `{"credit_statement":"Text."}`
	orig := callHost
	n := 0
	callHost = func(fn string, a, o any) error {
		if fn == sdk.FnSettingsGet {
			n++
			if n == 1 {
				return &sdk.HostError{Code: sdk.ErrUnavailable}
			}
		}
		return orig(fn, a, o)
	}
	t.Cleanup(func() { callHost = orig })
	if got := callStatement(t); got != "Text." {
		t.Errorf("after one failed read = %q", got)
	}
}
