package main

import (
	"strings"
	"testing"
	"time"
)

func TestClientWriteSQLGuardWords(t *testing.T) {
	for name, sql := range map[string]string{
		"accept": acceptSQL, "decline": declineSQL, "ask": askSQL,
		"attempts": paymentAttemptsSQL, "payment": insertPaymentSQL,
	} {
		t.Run(name, func(t *testing.T) { assertGuardWords(t, sql) })
	}
	for _, sql := range []string{acceptSQL, declineSQL, askSQL, insertPaymentSQL} {
		if strings.Contains(strings.ToLower(sql), "now()") || strings.Contains(sql, "quote_versions SET") || strings.Contains(sql, "quote_lines") {
			t.Errorf("a client write uses the database clock or touches frozen rows: %.60q", sql)
		}
	}
}

func TestRecordAcceptanceArguments(t *testing.T) {
	h := newFakeHost(t)
	at := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	ok, err := recordAcceptance(acceptIn{QuoteID: 7, Version: 2, VersionHash: strings.Repeat("a", 64), State: "pending",
		Ticked: nil, TypedName: "Priya Shah", EarlyStart: true, EarlyStartText: "early", NoticeText: "notice",
		TotalMinor: 856800, DepositMinor: 171360, Currency: "GBP", At: at})
	if err != nil || !ok {
		t.Fatalf("recordAcceptance = %v, %v", ok, err)
	}
	c := h.dbCalls()[0]
	want := []any{int64(7), 2, strings.Repeat("a", 64), "pending", "[]", "Priya Shah", true, "early", "notice",
		int64(856800), int64(171360), "GBP", at}
	if c.sql != acceptSQL || len(c.args) != len(want) {
		t.Fatalf("call = %+v", c)
	}
	for i := range want {
		if c.args[i] != want[i] {
			t.Errorf("arg %d = %#v, want %#v", i+1, c.args[i], want[i])
		}
	}
	h.affected = func(call) int64 { return 0 }
	if ok, _ := recordAcceptance(acceptIn{}); ok {
		t.Error("0 rows read as success")
	}
}

func TestRecordDeclineAskAndPayment(t *testing.T) {
	h := newFakeHost(t)
	at := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	if ok, err := recordDecline(7, "Declined: The price", at); err != nil || !ok {
		t.Fatalf("recordDecline = %v, %v", ok, err)
	}
	if ok, err := recordAsk(7, "Asked for a change: x", at); err != nil || !ok {
		t.Fatalf("recordAsk = %v, %v", ok, err)
	}
	p := paymentIn{AcceptanceID: 3, Attempt: 1, SessionID: "cs_test_1", CheckoutURL: "https://checkout.stripe.com/c/pay/cs_test_1",
		AmountMinor: 171360, Currency: "GBP", ExpiresAt: at.Add(time.Hour), At: at}
	if ok, err := recordPayment(p); err != nil || !ok {
		t.Fatalf("recordPayment = %v, %v", ok, err)
	}
	c := h.dbCalls()
	if c[0].sql != declineSQL || c[0].args[0] != int64(7) || c[0].args[1] != "Declined: The price" || c[0].args[2] != at {
		t.Errorf("decline call = %+v", c[0])
	}
	if c[1].sql != askSQL || len(c[1].args) != 3 {
		t.Errorf("ask call = %+v", c[1])
	}
	if c[2].sql != insertPaymentSQL || c[2].args[0] != int64(3) || c[2].args[1] != 1 || c[2].args[2] != "cs_test_1" ||
		c[2].args[4] != int64(171360) || c[2].args[6] != at.Add(time.Hour) || c[2].args[7] != at {
		t.Errorf("payment call = %+v", c[2])
	}
	h.answer = func(call) (string, error) { return `2`, nil }
	if n, err := paymentAttempts(3); err != nil || n != 2 {
		t.Errorf("paymentAttempts = %d, %v", n, err)
	}
}

func TestDeclineText(t *testing.T) {
	if got, ok := declineText("price", ""); !ok || got != "Declined: The price" {
		t.Errorf("price = %q, %v", got, ok)
	}
	if got, ok := declineText("other", "too slow"); !ok || got != "Declined: Another reason: too slow" {
		t.Errorf("other = %q, %v", got, ok)
	}
	if _, ok := declineText("rude", ""); ok {
		t.Error("an unknown reason was accepted")
	}
	if got, _ := declineText("price", strings.Repeat("é", 500)); len([]rune(got)) != 200 {
		t.Errorf("decline text has %d characters, want 200", len([]rune(got)))
	}
}

func TestAskReason(t *testing.T) {
	if got := askReason("Can you\n do  Friday?"); got != "Asked for a change: Can you do Friday?" {
		t.Errorf("askReason = %q", got)
	}
	if got := askReason(strings.Repeat("x", 2000)); len(got) != 200 {
		t.Errorf("askReason length = %d, want 200", len(got))
	}
}
