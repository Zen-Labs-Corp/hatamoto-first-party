package main

import (
	"encoding/json"
	"testing"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// callCredit calls the payment func with raw JSON arguments.
func callCredit(t *testing.T, args ...string) string {
	t.Helper()
	raw := make([]json.RawMessage, len(args))
	for i, a := range args {
		raw[i] = json.RawMessage(a)
	}
	in, _ := json.Marshal(raw)
	out, err := guest.Handle(guest.FuncExport("payment"), in)
	if err != nil {
		t.Fatalf("the func returned an error: %v", err)
	}
	return string(out)
}

var creditFields = []string{"credit_show", "credit_price", "credit_deposit", "credit_amount", "credit_monthly", "credit_fees",
	"credit_total", "credit_last", "credit_final", "credit_months", "credit_count", "credit_rate", "credit_apr",
	"credit_deposit_input", "credit_deposit_min", "credit_deposit_max", "credit_price_input"}

func TestPaymentCreditPrice(t *testing.T) {
	lastCredit = creditMemo{}
	h := newFakeHost(t)
	h.settings = `{"credit_apr":0,"credit_statement":"Example Motors is a credit broker, not a lender."}`
	for field, want := range map[string]string{
		"credit_monthly": "£187.50", "credit_count": "48", "credit_last": "", "credit_total": "£10,000.00",
		"credit_deposit": "£1,000.00", "credit_show": "1", "credit_price": "£10,000.00", "credit_amount": "£9,000.00",
		"credit_final": "", "credit_months": "48", "credit_rate": "0%", "credit_apr": "0%", "credit_fees": "£0.00",
		"credit_deposit_input": "1000", "credit_deposit_min": "1000", "credit_deposit_max": "9999", "credit_price_input": "10000",
	} {
		if got := callCredit(t, `""`, `"`+field+`"`, `10000`); got != want {
			t.Errorf("%s = %q, want %q", field, got, want)
		}
	}
	lastCredit = creditMemo{}
	if got := callCredit(t, `""`, `"credit_monthly"`, `"10000"`); got != "£187.50" {
		t.Errorf("digit string price = %q", got)
	}
}

func TestPaymentCreditEntry(t *testing.T) {
	lastCredit = creditMemo{}
	h := newFakeHost(t)
	h.settings = `{"credit_apr":9.9,"credit_statement":"Example Motors is a credit broker, not a lender."}`
	h.answer = func(call) (string, error) { return payRowJSON("1299500", "null"), nil }
	ex, ok := creditMaths(1299500, 130000, 48, creditTerms{APRbp: 990})
	if !ok {
		t.Fatal("maths refused")
	}
	for field, want := range map[string]string{
		"credit_monthly": formatMinor(ex.Regular, "GBP"), "credit_last": formatMinor(ex.Last, "GBP"),
		"credit_total": formatMinor(ex.TotalPayable, "GBP"), "credit_count": "47", "credit_rate": percentText(ex.RateBP),
		"credit_apr": "9.9%", "credit_deposit": "£1,300.00", "credit_amount": formatMinor(ex.CreditMinor, "GBP"),
		"credit_price": "£12,995.00",
	} {
		if got := callCredit(t, `"e1"`, `"`+field+`"`); got != want {
			t.Errorf("%s = %q, want %q", field, got, want)
		}
	}
	// the memo answers the rest of a render without another read
	n := len(h.dbCalls())
	callCredit(t, `"e1"`, `"credit_months"`)
	if len(h.dbCalls()) != n {
		t.Errorf("a second call read the row again")
	}
}

func TestPaymentCreditHidden(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{}`
	h.answer = func(call) (string, error) { return payRowJSON("1299500", "null"), nil }
	lastCredit = creditMemo{}
	for _, f := range creditFields {
		if got := callCredit(t, `"e1"`, `"`+f+`"`); got != "" {
			t.Errorf("APR unset: %s = %q", f, got)
		}
	}
	h.settings = `{"credit_apr":9.9,"credit_statement":"Example Motors is a credit broker, not a lender."}`
	for name, row := range map[string]string{
		"rent": payRowJSON("200000", `"month"`), "no price": payRowJSON("null", "null"), "zero": payRowJSON("0", "null"),
		"on request": `{"price_minor":1299500,"currency":"GBP","path":"/x","period":null,"qualifier":"on_request","status":"available"}`,
	} {
		lastCredit = creditMemo{}
		h.answer = func(call) (string, error) { return row, nil }
		if got := callCredit(t, `"e1"`, `"credit_monthly"`); got != "" {
			t.Errorf("%s: %q", name, got)
		}
	}
	for _, price := range []string{`0`, `"abc"`, `100000001`, `null`} {
		lastCredit = creditMemo{}
		if got := callCredit(t, `""`, `"credit_monthly"`, price); got != "" {
			t.Errorf("price %s: %q", price, got)
		}
	}
	lastCredit = creditMemo{}
	if got := callCredit(t, `""`, `"credit_monthly"`); got != "" {
		t.Errorf("no price: %q", got)
	}
}

func TestPaymentCreditTerm(t *testing.T) {
	lastCredit = creditMemo{}
	h := newFakeHost(t)
	h.settings = `{"credit_apr":9.9,"credit_statement":"Example Motors is a credit broker, not a lender."}`
	for i, want := range []string{"24", "36", "48", "60", ""} {
		if got := callCredit(t, `""`, `"credit_term"`, `10000`, string(rune('0'+i))); got != want {
			t.Errorf("term %d = %q, want %q", i, got, want)
		}
	}
	if got := callCredit(t, `""`, `"credit_term"`, `10000`); got != "" {
		t.Errorf("term without index = %q", got)
	}
}

func TestPaymentCreditKeepsOldFields(t *testing.T) {
	lastCredit = creditMemo{}
	h := newFakeHost(t)
	h.settings = `{"credit_apr":9.9,"credit_statement":"Example Motors is a credit broker, not a lender."}`
	h.answer = func(call) (string, error) { return payRowJSON("42500000", "null"), nil }
	if got := callPayment(t, "e1"); got != "10;£2,236;25;5" {
		t.Errorf("full = %q", got)
	}
	for field, want := range map[string]string{"deposit": "10", "monthly": "£2,236", "years": "25", "rate": "5", "price": "425000"} {
		if got := callPayment(t, "e1", field); got != want {
			t.Errorf("%s = %q, want %q", field, got, want)
		}
	}
	if got := callCredit(t, `"e1"`, `"monthly"`, `10000`); got != "" {
		t.Errorf("old field with 3 args = %q", got)
	}
}

func resetCredit() {
	lastCredit = creditMemo{}
	goodCredit = map[string]creditMemo{}
	creditSeen = false
}

func TestCreditRetriesSettingsOnce(t *testing.T) {
	resetCredit()
	h := newFakeHost(t)
	h.settings = `{"credit_apr":0,"credit_statement":"Example Motors is a credit broker, not a lender."}`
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
	if got := callCredit(t, `""`, `"credit_show"`, `10000`); got != "1" {
		t.Errorf("credit_show = %q, want 1 after one retry", got)
	}
}

func TestCreditServesLastGoodOnHostError(t *testing.T) {
	resetCredit()
	h := newFakeHost(t)
	h.settings = `{"credit_apr":0,"credit_statement":"Example Motors is a credit broker, not a lender."}`
	clock := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	origNow := now
	now = func() time.Time { return clock }
	t.Cleanup(func() { now = origNow })
	if got := callCredit(t, `""`, `"credit_monthly"`, `10000`); got != "£187.50" {
		t.Fatalf("good read = %q", got)
	}
	h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable}
	clock = clock.Add(creditMemoTTL + time.Second)
	if got := callCredit(t, `""`, `"credit_monthly"`, `10000`); got != "£187.50" {
		t.Errorf("last good = %q", got)
	}
	if got := callCredit(t, `""`, `"credit_unavailable"`, `10000`); got != "" {
		t.Errorf("unavailable with a last good example = %q", got)
	}
	clock = clock.Add(creditGoodTTL)
	if got := callCredit(t, `""`, `"credit_show"`, `10000`); got != "" {
		t.Errorf("credit_show after the last good expired = %q", got)
	}
	if got := callCredit(t, `""`, `"credit_unavailable"`, `10000`); got != "1" {
		t.Errorf("credit_unavailable = %q, want 1", got)
	}
}

func TestCreditUnavailableOnRowHostError(t *testing.T) {
	resetCredit()
	h := newFakeHost(t)
	h.settings = `{"credit_apr":9.9,"credit_statement":"Example Motors is a credit broker, not a lender."}`
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	if got := callCredit(t, `"e1"`, `"credit_unavailable"`); got != "1" {
		t.Errorf("credit_unavailable = %q, want 1", got)
	}
	if got := callCredit(t, `"e1"`, `"credit_show"`); got != "" {
		t.Errorf("credit_show = %q", got)
	}
}

func TestCreditUnavailableEmptyWhenNotConfigured(t *testing.T) {
	resetCredit()
	h := newFakeHost(t)
	h.settings = `{}`
	h.answer = func(call) (string, error) { return payRowJSON("1299500", "null"), nil }
	if got := callCredit(t, `"e1"`, `"credit_unavailable"`); got != "" {
		t.Errorf("credit_apr unset: %q", got)
	}
	resetCredit()
	h.settings = `{"credit_apr":9.9,"credit_statement":"Example Motors is a credit broker, not a lender."}`
	for name, row := range map[string]string{
		"no price": payRowJSON("null", "null"), "rent": payRowJSON("200000", `"month"`),
		"on request": `{"price_minor":1299500,"currency":"GBP","path":"/x","period":null,"qualifier":"on_request","status":"available"}`,
	} {
		lastCredit = creditMemo{}
		h.answer = func(call) (string, error) { return row, nil }
		if got := callCredit(t, `"e1"`, `"credit_unavailable"`); got != "" {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestCreditUnavailableColdInstance(t *testing.T) {
	resetCredit()
	h := newFakeHost(t)
	h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable}
	if got := callCredit(t, `""`, `"credit_unavailable"`, `10000`); got != "" {
		t.Errorf("cold instance = %q, want empty", got)
	}
}

func TestCreditState(t *testing.T) {
	state := func() string { return callCredit(t, `""`, `"credit_state"`, `10000`) }
	resetCredit()
	h := newFakeHost(t)
	h.settings = `{"credit_apr":9.9,"credit_statement":"Example Motors is a credit broker, not a lender."}`
	if got := state(); got != "show" {
		t.Errorf("example shown: %q, want show", got)
	}

	resetCredit()
	h.settings = `{}`
	if got := state(); got != "none" {
		t.Errorf("credit not set: %q, want none", got)
	}

	resetCredit()
	h.settings = `{"credit_apr":9.9,"credit_statement":"Example Motors is a credit broker, not a lender."}`
	h.answer = func(call) (string, error) { return payRowJSON("null", "null"), nil }
	if got := callCredit(t, `"e1"`, `"credit_state"`); got != "none" {
		t.Errorf("entry without a price: %q, want none", got)
	}

	resetCredit()
	h = newFakeHost(t)
	h.settings = `{"credit_apr":9.9,"credit_statement":"Example Motors is a credit broker, not a lender."}`
	clock := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	origNow := now
	now = func() time.Time { return clock }
	t.Cleanup(func() { now = origNow })
	if got := state(); got != "show" {
		t.Fatalf("good read: %q", got)
	}
	h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable}
	clock = clock.Add(creditMemoTTL + creditGoodTTL + time.Second)
	if got := state(); got != "unavailable" {
		t.Errorf("settings lost after a good read: %q, want unavailable", got)
	}

	resetCredit()
	if got := state(); got != "" {
		t.Errorf("cold instance, settings unreadable: %q, want empty", got)
	}
}

func TestCreditMarkedFields(t *testing.T) {
	resetCredit()
	h := newFakeHost(t)
	h.settings = `{"credit_apr":9.9,"credit_statement":"Text.","credit_frn":"123456"}`
	for _, f := range creditFields {
		plain := callCredit(t, `""`, `"`+f+`"`, `10000`)
		want := "=" + plain
		if plain == "" && f != "credit_last" && f != "credit_final" {
			want = ""
		}
		if got := callCredit(t, `""`, `"=`+f+`"`, `10000`); got != want {
			t.Errorf("=%s = %q, want %q", f, got, want)
		}
	}
	if got := callCredit(t, `""`, `"=credit_statement"`, `10000`); got != "=Text. FRN 123456" {
		t.Errorf("=credit_statement = %q", got)
	}
	if got := callCredit(t, `""`, `"=credit_nope"`, `10000`); got != "" {
		t.Errorf("unknown marked field = %q, want empty", got)
	}
	if got := callCredit(t, `""`, `"=credit_apr"`, `0`); got != "" {
		t.Errorf("hidden example = %q, want empty", got)
	}
	for _, f := range []string{"credit_last", "credit_final", "credit_apr", "credit_statement"} {
		if got := callCredit(t, `""`, `"=`+f+`"`, `0`); got != "" {
			t.Errorf("=%s of a hidden example = %q, want empty", f, got)
		}
	}
}

func TestCreditStatementPairsWithLastGood(t *testing.T) {
	resetCredit()
	h := newFakeHost(t)
	h.settings = `{"credit_apr":9.9,"credit_statement":"A."}`
	clock := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	origNow := now
	now = func() time.Time { return clock }
	t.Cleanup(func() { now = origNow })
	if got := callCredit(t, `""`, `"=credit_statement"`, `10000`); got != "=A." {
		t.Fatalf("good read statement = %q", got)
	}
	h.settings = `{"credit_apr":9.9,"credit_statement":"B."}`
	h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable}
	clock = clock.Add(creditMemoTTL + time.Second)
	if got := callCredit(t, `""`, `"=credit_apr"`, `10000`); got != "=9.9%" {
		t.Errorf("apr from last good = %q", got)
	}
	if got := callCredit(t, `""`, `"=credit_statement"`, `10000`); got != "=A." {
		t.Errorf("statement from last good = %q, want =A.", got)
	}
	if got := callCredit(t, `""`, `"credit_state"`, `10000`); got != "show" {
		t.Errorf("state = %q, want show", got)
	}
}

// State is answered by one instance, the marked fields by another whose memo
// has no shown example: every marked field answers empty, never a bare "=".
func TestCreditMarkedFieldsColdInstance(t *testing.T) {
	resetCredit()
	h := newFakeHost(t)
	h.settings = `{"credit_apr":9.9,"credit_statement":"Text."}`
	if got := callCredit(t, `""`, `"credit_state"`, `10000`); got != "show" {
		t.Fatalf("state = %q, want show", got)
	}
	resetCredit()
	h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable}
	for _, f := range append([]string{"credit_statement"}, creditFields...) {
		if got := callCredit(t, `""`, `"=`+f+`"`, `10000`); got != "" {
			t.Errorf("=%s on a cold instance = %q, want empty", f, got)
		}
	}
}

func TestCreditStateNoneWithoutStatement(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return payRowJSON("1299500", "null"), nil }
	cases := []struct {
		settings, state, apr string
	}{
		{`{"credit_apr":9.9}`, "none", ""},
		{`{"credit_apr":9.9,"credit_statement":"Example Motors is a credit broker, not a lender."}`, "show", "=9.9%"},
	}
	for _, c := range cases {
		resetCredit()
		h.settings = c.settings
		if got := callCredit(t, `"e1"`, `"credit_state"`); got != c.state {
			t.Errorf("%s: credit_state = %q, want %q", c.settings, got, c.state)
		}
		if got := callCredit(t, `"e1"`, `"=credit_apr"`); got != c.apr {
			t.Errorf("%s: =credit_apr = %q, want %q", c.settings, got, c.apr)
		}
		want := ""
		if got := callCredit(t, `"e1"`, `"credit_unavailable"`); got != want {
			t.Errorf("%s: credit_unavailable = %q", c.settings, got)
		}
	}
}

func TestCreditNoStatementIsNotUnavailableOnHostError(t *testing.T) {
	resetCredit()
	h := newFakeHost(t)
	h.settings = `{"credit_apr":9.9}`
	clock := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	origNow := now
	now = func() time.Time { return clock }
	t.Cleanup(func() { now = origNow })
	if got := callCredit(t, `""`, `"credit_state"`, `10000`); got != "none" {
		t.Fatalf("state = %q, want none", got)
	}
	h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable}
	clock = clock.Add(creditMemoTTL + time.Second)
	if got := callCredit(t, `""`, `"credit_unavailable"`, `10000`); got != "" {
		t.Errorf("credit_unavailable = %q, want empty", got)
	}
}
