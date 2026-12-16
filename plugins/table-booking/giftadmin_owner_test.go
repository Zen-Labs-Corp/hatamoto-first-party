package main

import (
	"net/http"
	"strings"
	"testing"
)

const (
	giftIssuePattern  = "/admin/giftcards"
	giftAdjustPattern = "/admin/giftcards/{id}/adjust"
	giftVoidPattern   = "/admin/giftcards/{id}/void"
)

var giftFour = map[string]string{"id": "4"}

// ownerHost answers the statements of the owner routes.
func ownerHost(t *testing.T) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	h.entities = func(string, map[string]any) (string, error) {
		return `{"url":"https://restaurant.example/reserve"}`, nil
	}
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "WITH i AS (INSERT INTO tb_meta"):
			return `"` + strings.Repeat("ab", 32) + `"`, nil
		case strings.HasPrefix(c.sql, "WITH c AS (INSERT INTO tb_gift_cards"):
			return `7`, nil
		case strings.HasPrefix(c.sql, "UPDATE tb_gift_cards SET secret_sealed"):
			return `null`, nil
		case strings.HasPrefix(c.sql, "SELECT COALESCE((SELECT to_jsonb(currency)"):
			return `"EUR"`, nil
		case strings.HasPrefix(c.sql, "WITH u AS (UPDATE tb_gift_cards"):
			return `{"ok":true,"left":4000}`, nil
		case strings.HasPrefix(c.sql, "WITH o AS (SELECT id, balance_cents"):
			return `{"ok":true}`, nil
		}
		t.Errorf("unexpected statement %.60q", c.sql)
		return "null", nil
	}
	return h
}

func TestOwnerOnlyActions(t *testing.T) {
	h := ownerHost(t)
	issue := `{"amount":"50"}`
	adjust := `{"amount":"-10","reason":"goodwill"}`
	void := `{"reason":"lost card"}`
	for _, u := range []struct {
		pattern, body string
		pv            map[string]string
	}{{giftIssuePattern, issue, nil}, {giftAdjustPattern, adjust, giftFour}, {giftVoidPattern, void, giftFour}} {
		if code, _ := adminPost(t, u.pattern, u.pv, asEditor, u.body); code != http.StatusForbidden {
			t.Errorf("editor on %s got %d", u.pattern, code)
		}
	}
	if len(h.calls) != 0 {
		t.Fatalf("%d database calls for refused requests", len(h.calls))
	}
	code, body := adminPost(t, giftIssuePattern, nil, asOwner, issue)
	code2, body2 := adminPost(t, giftAdjustPattern, giftFour, asOwner, adjust)
	code3, _ := adminPost(t, giftVoidPattern, giftFour, asOwner, void)
	if code != http.StatusOK || code2 != http.StatusOK || code3 != http.StatusOK {
		t.Fatalf("owner got %d %d %d", code, code2, code3)
	}
	c, _ := body["code"].(string)
	if !strings.HasPrefix(c, "GC-") || len(c) != 12 || !strings.HasPrefix(body["link"].(string), "https://restaurant.example/gift-card?t=") {
		t.Errorf("issue = %v", body)
	}
	if body2["left"] != float64(4000) {
		t.Errorf("adjust = %v", body2)
	}
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "WITH u AS (UPDATE tb_gift_cards SET balance_cents") && (c.args[1] != int64(-1000) || c.args[3] != "owner" || c.args[4] != "u-owner") {
			t.Errorf("adjust args = %v", c.args)
		}
	}
	for _, l := range h.logs {
		if strings.Contains(l, strings.ReplaceAll(c, "-", "")[2:]) {
			t.Errorf("log holds the code: %q", l)
		}
	}
}

func TestReasonRequired(t *testing.T) {
	h := ownerHost(t)
	long := strings.Repeat("é", 201)
	for _, body := range []string{`{"amount":"5"}`, `{"amount":"5","reason":""}`, `{"amount":"5","reason":"  "}`, `{"amount":"5","reason":"` + long + `"}`, `{"amount":"5","reason":"x","extra":1}`} {
		if code, _ := adminPost(t, giftAdjustPattern, giftFour, asOwner, body); code != http.StatusBadRequest {
			t.Errorf("adjust %s -> %d", body, code)
		}
	}
	for _, body := range []string{`{}`, `{"reason":""}`, `{"reason":"` + long + `"}`} {
		if code, _ := adminPost(t, giftVoidPattern, giftFour, asOwner, body); code != http.StatusBadRequest {
			t.Errorf("void %s -> %d", body, code)
		}
	}
	for _, body := range []string{`{"amount":"0","reason":"x"}`, `{"amount":"","reason":"x"}`, `{"amount":"1.234","reason":"x"}`} {
		if code, _ := adminPost(t, giftAdjustPattern, giftFour, asOwner, body); code != http.StatusBadRequest {
			t.Errorf("adjust %s -> %d", body, code)
		}
	}
	for _, c := range h.calls {
		if strings.Contains(c.sql, "UPDATE tb_gift_cards SET") || strings.Contains(c.sql, "WITH o AS") {
			t.Errorf("a change ran: %.60q", c.sql)
		}
	}
	if code, _ := adminPost(t, giftAdjustPattern, giftFour, asOwner, `{"amount":"5","reason":"`+strings.Repeat("é", 200)+`"}`); code != http.StatusOK {
		t.Errorf("a 200-character reason got %d", code)
	}
}

func TestIssueChecksInput(t *testing.T) {
	h := ownerHost(t)
	for _, body := range []string{
		`{}`, `{"amount":"0"}`, `{"amount":"1000000"}`, `{"amount":"5","recipient_email":"nope"}`, `{"amount":"5","send_on":"31-12-2027"}`,
		`{"amount":"5","message":"` + strings.Repeat("a", 301) + `"}`, `{"amount":"5","extra":"x"}`, `{"amount":5}`,
	} {
		if code, _ := adminPost(t, giftIssuePattern, nil, asOwner, body); code != http.StatusBadRequest {
			t.Errorf("issue %s -> %d", body, code)
		}
	}
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "WITH c AS (INSERT") {
			t.Error("a bad issue reached the database")
		}
	}
}

func TestIssueNeedsSiteAddress(t *testing.T) {
	h := ownerHost(t)
	h.entities = nil
	code, out := adminPost(t, giftIssuePattern, nil, asOwner, `{"amount":"50"}`)
	if code != http.StatusServiceUnavailable || out["error"] != errNoSiteAddress {
		t.Errorf("issue without a site address -> %d %v", code, out)
	}
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "WITH c AS (INSERT") {
			t.Error("a card was issued without a site address")
		}
	}
}
