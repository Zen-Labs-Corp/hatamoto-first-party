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
	for raw, want := range map[string]string{
		`{"credit_statement":"Text.","credit_frn":"123456"}`: "Text. FRN 123456",
		`{"credit_statement":"Text."}`:                       "Text.",
		`{"credit_frn":"123456"}`:                            "",
		`{}`:                                                 "",
	} {
		h.settings = raw
		if got := callStatement(t); got != want {
			t.Errorf("%s = %q, want %q", raw, got, want)
		}
	}
	h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	if got := callStatement(t); got != "" {
		t.Errorf("host error = %q", got)
	}
}
