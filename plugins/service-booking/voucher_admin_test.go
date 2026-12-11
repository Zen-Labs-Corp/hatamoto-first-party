package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func sellBody(row string) string { return `{"op":"sell","row":` + row + `}` }

func TestVoucherSQLUnderTheGuard(t *testing.T) {
	for _, sql := range []string{voucherListSQL, sellVoucherSQL} {
		assertGuardWords(t, sql)
		if strings.Contains(sql, ";") || strings.Contains(sql, "--") {
			t.Errorf("SQL holds ; or --: %.60q", sql)
		}
	}
	if strings.Contains(voucherListSQL, "secret") {
		t.Error("the list must not select the secret")
	}
}

func TestVoucherAdminRefusesBadRequests(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"currency":"EUR"}`
	h.answer = func(call) (string, error) { return `{"id":1}`, nil }
	good := `{"amount":5000,"method":"cash"}`
	cases := []struct{ name, body string }{
		{"wrong op", `{"op":"save","row":` + good + `}`},
		{"unknown key", sellBody(`{"amount":5000,"method":"cash","secret":"x"}`)},
		{"no method", sellBody(`{"amount":5000}`)},
		{"method voucher", sellBody(`{"amount":5000,"method":"voucher"}`)},
		{"below the minimum", sellBody(`{"amount":500,"method":"cash"}`)},
		{"above the maximum", sellBody(`{"amount":600000,"method":"cash"}`)},
		{"bad email", sellBody(`{"amount":5000,"method":"cash","to_email":"nope"}`)},
		{"control character in a name", sellBody("{\"amount\":5000,\"method\":\"cash\",\"to_name\":\"A\\u0007\"}")},
		{"message too long", sellBody(`{"amount":5000,"method":"cash","message":"` + strings.Repeat("x", 301) + `"}`)},
		{"send date in the past", sellBody(`{"amount":5000,"method":"cash","send_on":"2026-12-31"}`)},
		{"send date too far", sellBody(`{"amount":5000,"method":"cash","send_on":"2028-02-01"}`)},
		{"not a date", sellBody(`{"amount":5000,"method":"cash","send_on":"soon"}`)},
	}
	for _, c := range cases {
		if code, _ := adminPost(t, "/admin/vouchers", nil, asEditor, c.body); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", c.name, code)
		}
	}
	if n := len(h.dbCalls()); n != 0 {
		t.Errorf("refused sells made %d database calls", n)
	}
	if code, _ := adminPost(t, "/admin/vouchers", nil, nil, sellBody(good)); code != http.StatusForbidden {
		t.Errorf("no user = %d, want 403", code)
	}
	for _, body := range []string{`{"op":"redeem","row":{"cents":0}}`, `{"op":"redeem","row":{"cents":-5}}`, `{"op":"sell","row":{"cents":5}}`, `{"op":"redeem","row":{"cents":5,"booking_id":-1}}`} {
		if code, _ := adminPost(t, "/admin/vouchers/{id}/redeem", map[string]string{"id": "1"}, asEditor, body); code != http.StatusBadRequest {
			t.Errorf("redeem %s = %d, want 400", body, code)
		}
	}
	if code, _ := adminPost(t, "/admin/vouchers/{id}/redeem", map[string]string{"id": "x"}, asEditor, `{"op":"redeem","row":{"cents":5}}`); code != http.StatusNotFound {
		t.Errorf("redeem of a bad id = %d, want 404", code)
	}
	if code, _ := adminGet(t, "/admin/vouchers", asEditor, map[string][]string{"id": {"-1"}}); code != http.StatusBadRequest {
		t.Errorf("list with a bad id = %d, want 400", code)
	}
}

func TestGiftMailTime(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	set := defaultSettings()
	set.Loc = rome
	at := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	day := func(s string) time.Time { d, _ := parseDate(s); return d }
	if got, want := giftMailTime(day("2027-01-05"), set, at), time.Date(2027, 1, 5, 7, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("a later day = %v, want %v (08:00 in Rome)", got, want)
	}
	if got := giftMailTime(day("2027-01-01"), set, at); !got.Equal(at) {
		t.Errorf("today after 08:00 = %v, want now", got)
	}
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
