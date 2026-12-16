package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const (
	giftListPattern   = "/admin/giftcards"
	giftCheckPattern  = "/admin/giftcards/check"
	giftRedeemPattern = "/admin/giftcards/redeem"
)

// staffHost answers the statements of the staff routes: the signing key, the
// card lookup (card) and the changing statements (change).
func staffHost(t *testing.T, card, change string) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "WITH i AS (INSERT INTO tb_meta"):
			return `"` + strings.Repeat("ab", 32) + `"`, nil
		case strings.HasPrefix(c.sql, "SELECT COALESCE((SELECT jsonb_build_object('id', id, 'kind', kind"):
			return card, nil
		case strings.HasPrefix(c.sql, "WITH u AS (UPDATE tb_gift_cards"):
			return change, nil
		case strings.HasPrefix(c.sql, "SELECT COALESCE(jsonb_agg(to_jsonb(r) ORDER"):
			return `[{"id":4,"tail":"2345","recipient":"Rui","kind":"money","amount":5000,"balance":3000,"uses":0,"currency":"EUR","state":"active"}]`, nil
		case strings.HasPrefix(c.sql, "SELECT jsonb_build_object('cents'"):
			return `{"cents":3000}`, nil
		}
		t.Errorf("unexpected statement %.60q", c.sql)
		return "null", nil
	}
	return h
}

func expCard(state, until string) string {
	return `{"id":4,"kind":"money","state":"` + state + `","balance":5000,"amount":5000,"uses_left":0,"valid_until":"` + until + `","experience":"","party":0,"currency":"EUR","tail":"2345"}`
}

func TestEditorRedeems(t *testing.T) {
	h := staffHost(t, expCard("active", "2099-01-01T00:00:00Z"), `{"ok":true,"left":1150,"until":"2099-01-01T00:00:00Z"}`)
	code, body := adminPost(t, giftRedeemPattern, nil, asEditor, `{"code":"GC-ABCD-2345","amount":"38.50"}`)
	if code != http.StatusOK || body["left"] != float64(1150) || body["message"] != "Done. €11.50 left." {
		t.Fatalf("redeem = %d %v", code, body)
	}
	var found bool
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "WITH u AS (UPDATE tb_gift_cards SET balance_cents") {
			found = true
			if c.args[1] != int64(3850) || c.args[3] != "editor" || c.args[4] != "u-editor" || c.args[2] != nil {
				t.Errorf("redeem args = %v", c.args)
			}
		}
	}
	if !found {
		t.Error("no redeem statement ran")
	}
	for _, l := range h.logs {
		if strings.Contains(l, "ABCD") {
			t.Errorf("log holds the code: %q", l)
		}
	}
}

func TestEditorUsesExperience(t *testing.T) {
	staffHost(t, `{"id":5,"kind":"experience","state":"active","balance":0,"amount":9000,"uses_left":1,"valid_until":"2099-01-01T00:00:00Z","experience":"Tasting","party":2,"currency":"EUR","tail":"2345"}`,
		`{"ok":true,"party":2,"experience":"tasting"}`)
	code, body := adminPost(t, giftRedeemPattern, nil, asEditor, `{"code":"GC-ABCD-2345","use":true}`)
	if code != http.StatusOK || body["party"] != float64(2) || body["experience"] != "tasting" {
		t.Fatalf("use = %d %v", code, body)
	}
}

func TestCheckNotFound(t *testing.T) {
	staffHost(t, `null`, `{}`)
	for _, in := range []string{`{"code":"GC-ABCD-2345"}`, `{"code":"short"}`} {
		if code, body := adminPost(t, giftCheckPattern, nil, asEditor, in); code != http.StatusNotFound || body["error"] != "not_found" {
			t.Errorf("%s -> %d %v", in, code, body)
		}
	}
	staffHost(t, expCard("pending", "2099-01-01T00:00:00Z"), `{}`)
	if code, _ := adminPost(t, giftCheckPattern, nil, asEditor, `{"code":"GC-ABCD-2345"}`); code != http.StatusNotFound {
		t.Errorf("a pending card got %d", code)
	}
}

func TestCheckShowsCard(t *testing.T) {
	staffHost(t, expCard("active", "2099-01-01T00:00:00Z"), `{}`)
	code, body := adminPost(t, giftCheckPattern, nil, asEditor, `{"code":"GC-ABCD-2345"}`)
	if code != http.StatusOK || body["tail"] != "2345" || body["balance"] != float64(5000) || body["expired"] != false {
		t.Fatalf("check = %d %v", code, body)
	}
}

func TestRedeemExpired409(t *testing.T) {
	staffHost(t, expCard("active", "2020-01-01T00:00:00Z"), `{"ok":false,"left":null,"until":null}`)
	if code, body := adminPost(t, giftRedeemPattern, nil, asEditor, `{"code":"GC-ABCD-2345","amount":"5"}`); code != http.StatusConflict || body["error"] != "expired" {
		t.Errorf("expired = %d %v", code, body)
	}
	staffHost(t, expCard("void", "2099-01-01T00:00:00Z"), `{"ok":false}`)
	if code, body := adminPost(t, giftRedeemPattern, nil, asEditor, `{"code":"GC-ABCD-2345","amount":"5"}`); code != http.StatusConflict || body["error"] != "void" {
		t.Errorf("void = %d %v", code, body)
	}
	staffHost(t, expCard("active", "2099-01-01T00:00:00Z"), `{"ok":false}`)
	if code, body := adminPost(t, giftRedeemPattern, nil, asEditor, `{"code":"GC-ABCD-2345","amount":"500"}`); code != http.StatusConflict || body["error"] != "insufficient" {
		t.Errorf("insufficient = %d %v", code, body)
	}
}

func TestGiftBodiesAreStrict(t *testing.T) {
	staffHost(t, expCard("active", "2099-01-01T00:00:00Z"), `{"ok":true,"left":1}`)
	for _, in := range []string{
		`{"code":"GC-ABCD-2345","amount":"5","extra":1}`, `{"code":"GC-ABCD-2345"}`, `{"code":"GC-ABCD-2345","amount":"5","use":true}`,
		`{"code":"GC-ABCD-2345","amount":"0"}`, `{"code":"GC-ABCD-2345","amount":"-5"}`, `{"code":"GC-ABCD-2345","amount":"5.5"}`,
		`{"code":"GC-ABCD-2345","amount":"1000000"}`, `{"code":"GC-ABCD-2345","use":true}`, `{"code":"GC-ABCD-2345","amount":5}`,
	} {
		if code, _ := adminPost(t, giftRedeemPattern, nil, asEditor, in); code != http.StatusBadRequest {
			t.Errorf("redeem %s -> %d", in, code)
		}
	}
	if code, _ := adminPost(t, giftCheckPattern, nil, asEditor, `{"code":"GC-ABCD-2345","x":1}`); code != http.StatusBadRequest {
		t.Errorf("check with an unknown key -> %d", code)
	}
	for _, u := range []*sdk.HTTPUser{nil, {ID: "v", Role: "viewer"}} {
		if code, _ := adminPost(t, giftRedeemPattern, nil, u, `{"code":"GC-ABCD-2345","amount":"5"}`); code != http.StatusForbidden {
			t.Errorf("%v -> %d", u, code)
		}
	}
}

func TestListCSVHeaders(t *testing.T) {
	staffHost(t, `null`, `{}`)
	code, body := adminGet(t, giftListPattern, asEditor, nil)
	cards, _ := body["cards"].([]any)
	if code != http.StatusOK || body["outstanding"] != float64(3000) || body["currency"] != "EUR" || len(cards) != 1 {
		t.Fatalf("list = %d %v", code, body)
	}
	res, err := serve(sdk.HTTPRequest{Method: http.MethodGet, Path: giftListPattern, Pattern: giftListPattern, User: asEditor, Query: map[string][]string{"format": {"csv"}}})
	if err != nil {
		t.Fatal(err)
	}
	h := res.Headers
	if res.Status != 200 || h["Content-Type"] != "text/csv; charset=utf-8" || h["Content-Disposition"] != "attachment; filename=gift-cards.csv" {
		t.Errorf("csv = %d %v", res.Status, h)
	}
	if !strings.HasPrefix(res.Body, "code,to,kind,value,left,valid_until,state,issued\n...2345,Rui,money,50.00,30.00,") {
		t.Errorf("csv body = %q", res.Body)
	}
	if res, _ := serve(sdk.HTTPRequest{Method: http.MethodGet, Path: giftListPattern, Pattern: giftListPattern, User: asEditor, Query: map[string][]string{"format": {"xml"}}}); res.Status != http.StatusBadRequest {
		t.Errorf("format xml -> %d", res.Status)
	}
}
