package main

import (
	"strings"
	"testing"
)

func TestValidityText(t *testing.T) {
	for months, want := range map[int64]string{1: "Valid for 1 month", 18: "Valid for 18 months", 12: "Valid for 1 year", 60: "Valid for 5 years"} {
		if got := validityText(months); got != want {
			t.Errorf("validityText(%d) = %q, want %q", months, got, want)
		}
	}
}

func TestDayText(t *testing.T) {
	if got := dayText("2031-12-19"); got != "19 Dec 2031" {
		t.Errorf("dayText = %q", got)
	}
	if dayText("<script>") != "" {
		t.Error("dayText prints a bad date")
	}
}

func TestVoucherSectionsEscapeAndStayInsideTheirState(t *testing.T) {
	view := renderFlow(t, "sbk_voucher_view", map[string]any{
		"title": "Gift voucher", "state": "ok", "amount": "50 EUR", "code": "GV-9D3F-W7HA", "to": "Cy", "from": "Bea",
		"message": "<script>alert(1)</script>", "valid_until": "Valid until 19 Dec 2031", "hint": "h", "book_href": "/appointments", "book_label": "Book with this voucher",
	})
	for _, want := range []string{`<a class="sbk-book-btn" href="/appointments">Book with this voucher</a>`, "Print this page to give it by hand.", `class="sbk-voucher__code">GV-9D3F-W7HA</p>`, "For Cy", "From Bea", "Valid until 19 Dec 2031", "&lt;script&gt;alert(1)&lt;/script&gt;"} {
		if !strings.Contains(view, want) {
			t.Errorf("voucher view lacks %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "<script>") {
		t.Error("the message was not escaped")
	}
	expired := renderFlow(t, "sbk_voucher_view", map[string]any{"title": "Gift voucher", "state": "expired", "amount": "50 EUR",
		"text": "This voucher expired on 19 Dec 2031.", "code": "GV-9D3F-W7HA"})
	if strings.Contains(expired, "GV-9D3F-W7HA") || !strings.Contains(expired, "This voucher expired on 19 Dec 2031.") {
		t.Errorf("expired view:\n%s", expired)
	}
	if empty := renderFlow(t, "sbk_voucher_view", map[string]any{}); strings.TrimSpace(empty) != "" {
		t.Errorf("an empty content renders %q", empty)
	}
	if empty := renderFlow(t, "sbk_voucher_buy", map[string]any{}); strings.TrimSpace(empty) != "" {
		t.Errorf("an empty content renders %q", empty)
	}
}

func TestVoucherPageSQLGuardWords(t *testing.T) {
	for _, sql := range []string{voucherPageSQL, voucherServicesSQL} {
		assertGuardWords(t, sql)
		if strings.Contains(sql, ";") || strings.Contains(sql, "--") {
			t.Errorf("SQL holds ; or --: %.60q", sql)
		}
	}
	if strings.Contains(voucherPageSQL, "secret'") {
		t.Error("the page query must not answer the secret")
	}
}
