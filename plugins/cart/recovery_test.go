package main

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestRecoveryTokenIsHexAndHashed(t *testing.T) {
	a, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := newToken()
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(a) || a == b {
		t.Errorf("tokens %q %q", a, b)
	}
	if h := tokenHash(a); !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(h) || strings.Contains(h, a) {
		t.Errorf("hash %q", h)
	}
}

func TestRecoveryUnsubscribeHeaders(t *testing.T) {
	tok := "0123456789abcdef0123456789abcdef"
	h := unsubscribeHeaders("https://shop.example.test", tok)
	if h[sdk.HeaderListUnsubscribe] != "<https://shop.example.test/p/cart/remind/unsubscribe?t="+tok+">" ||
		h[sdk.HeaderListUnsubscribePost] != "List-Unsubscribe=One-Click" || len(h) != 2 {
		t.Errorf("headers = %v", h)
	}
	for _, origin := range []string{"", "http://shop.example.test", "ftp://x"} {
		if h := unsubscribeHeaders(origin, tok); h != nil {
			t.Errorf("origin %q gave headers %v", origin, h)
		}
	}
	if unsubscribeHeaders("https://shop.example.test", "") != nil {
		t.Error("an empty token gave headers")
	}
}

func TestRecoveryBudgetFromRows(t *testing.T) {
	for _, tc := range []struct {
		mails, confirms int
		want            recoveryBudget
	}{
		{0, 0, recoveryBudget{120, 20}},
		{100, 5, recoveryBudget{20, 15}},
		{110, 3, recoveryBudget{10, 10}}, // confirms never exceed the total left
		{130, 25, recoveryBudget{0, 0}},
	} {
		h := newFakeHost(t)
		h.answer = func(c call) (string, error) {
			if c.sql != sqlRecoveryCounts {
				return "null", nil
			}
			b, _ := json.Marshal(map[string]int{"mails": tc.mails, "confirms": tc.confirms})
			return string(b), nil
		}
		got, err := readRecoveryBudget()
		if err != nil || got != tc.want {
			t.Errorf("%+v: got %+v, %v", tc, got, err)
		}
		if h.calls[0].args[0] != "2027-01-01T12:00:00Z" {
			t.Errorf("hour start = %v", h.calls[0].args[0])
		}
	}
	assertGuardWords(t, sqlRecoveryCounts)
}

func TestRecoveryMailLogsNoAddress(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "sam@example.test"}
	}
	recoverMail(never)
	if len(h.logs) != 1 || strings.Contains(h.logs[0], "@") {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestMailSendsHeadersOnlyWhenSet(t *testing.T) {
	h := newFakeHost(t)
	if err := sendMail(outMail{To: "sam@example.test", Subject: "s", Text: "t"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.mails[0]["headers"]; ok {
		t.Errorf("empty headers were sent: %v", h.mails[0])
	}
	hdr := map[string]string{sdk.HeaderListUnsubscribe: "<https://shop.example.test/x>"}
	if err := sendMail(outMail{To: "sam@example.test", Subject: "s", Text: "t", Headers: hdr}); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.mails[1]["headers"].(map[string]string); got[sdk.HeaderListUnsubscribe] != hdr[sdk.HeaderListUnsubscribe] {
		t.Errorf("headers = %v", h.mails[1]["headers"])
	}
}
