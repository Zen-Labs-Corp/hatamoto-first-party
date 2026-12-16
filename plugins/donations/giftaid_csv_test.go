package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

const giftAidHead = "\xEF\xBB\xBFTitle,First name,Last name,House name or number,Postcode,Aggregated donations,Sponsored event,Donation date (DD/MM/YY),Amount\n"

func TestGiftAidCSVGolden(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `[{"id":9,"paid_at":"2027-01-20T09:00:00Z","amount_minor":1000,"first_name":"=cmd","last_name":"Lee","house":"3","postcode":"EC1A 1BB"},
{"id":4,"paid_at":"2027-01-02T12:00:00Z","amount_minor":2550,"first_name":"Ann","last_name":"` + strings.Repeat("L", 40) + `","house":"12 High St","postcode":"SW1A 1AA"}]`, nil
	}
	res := adminGet(t, adminReq("/admin/giftaid.csv", "owner", nil))
	if res.Status != 200 || res.Headers["Content-Type"] != "text/csv; charset=utf-8" ||
		res.Headers["Content-Disposition"] != `attachment; filename="giftaid.csv"` || res.Headers["Cache-Control"] != "no-store" {
		t.Fatalf("%d %v", res.Status, res.Headers)
	}
	want := giftAidHead +
		",Ann," + strings.Repeat("L", 35) + ",12 High St,SW1A 1AA,,,02/01/27,25.50\n" +
		",'=cmd,Lee,3,EC1A 1BB,,,20/01/27,10.00\n"
	if res.Body != want {
		t.Errorf("body:\n%q\nwant\n%q", res.Body, want)
	}
	if strings.Contains(res.Body, "@") || strings.Contains(res.Body, "G-") {
		t.Error("the file holds an email or a gift reference")
	}
}

func TestGiftAidCSVRange(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `[]`, nil }
	res := adminGet(t, adminReq("/admin/giftaid.csv", "owner", map[string][]string{"from": {"2027-01-01"}, "to": {"2027-01-31"}}))
	if res.Status != 200 || res.Body != giftAidHead {
		t.Fatalf("%d %q", res.Status, res.Body)
	}
	if a := h.dbCalls()[0].args; len(a) != 3 || a[0] != int64(0) || a[1] != "2027-01-01T00:00:00Z" || a[2] != "2027-02-01T00:00:00Z" {
		t.Errorf("args = %v", a)
	}
	adminGet(t, adminReq("/admin/giftaid.csv", "owner", nil))
	if a := h.dbCalls()[1].args; a[1] != nil || a[2] != nil {
		t.Errorf("open range args = %v", a)
	}
}

func TestGiftAidCSVRefusals(t *testing.T) {
	h := newFakeHost(t)
	if res := adminGet(t, adminReq("/admin/giftaid.csv", "editor", nil)); res.Status != http.StatusForbidden || len(h.dbCalls()) != 0 {
		t.Fatalf("editor: %d, %d db calls", res.Status, len(h.dbCalls()))
	}
	for _, q := range []map[string][]string{{"from": {"yesterday"}}, {"to": {"2027-13-01"}}} {
		if res := adminGet(t, adminReq("/admin/giftaid.csv", "owner", q)); res.Status != http.StatusBadRequest || len(h.dbCalls()) != 0 {
			t.Errorf("%v: %d", q, res.Status)
		}
	}
}

func TestGiftAidCSVBatchesAndCap(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		after := c.args[0].(int64)
		n := 500
		if after >= 1000 { // 3 batches: 500 + 500 + 120
			n = 120
		}
		var rows []string
		for i := 1; i <= n; i++ {
			rows = append(rows, fmt.Sprintf(`{"id":%d,"paid_at":"2027-01-02T12:00:00Z","amount_minor":100,"first_name":"A","last_name":"B","house":"1","postcode":"SW1A 1AA"}`, after+int64(i)))
		}
		return "[" + strings.Join(rows, ",") + "]", nil
	}
	res := adminGet(t, adminReq("/admin/giftaid.csv", "owner", nil))
	if res.Status != 200 || strings.Count(res.Body, "\n") != 1121 {
		t.Fatalf("%d, %d lines", res.Status, strings.Count(res.Body, "\n"))
	}
	if c := h.dbCalls(); len(c) != 3 || c[1].args[0] != int64(500) || c[2].args[0] != int64(1000) {
		t.Errorf("batches: %d calls", len(c))
	}
	h.answer = func(c call) (string, error) {
		var rows []string
		for i := 1; i <= 500; i++ {
			rows = append(rows, fmt.Sprintf(`{"id":%d,"paid_at":"2027-01-02T12:00:00Z","amount_minor":100,"first_name":"A","last_name":"B","house":"1","postcode":"SW1A 1AA"}`, c.args[0].(int64)+int64(i)))
		}
		return "[" + strings.Join(rows, ",") + "]", nil
	}
	if res := adminGet(t, adminReq("/admin/giftaid.csv", "owner", nil)); res.Status != http.StatusRequestEntityTooLarge {
		t.Errorf("endless list: %d", res.Status)
	}
}

func TestGiftAidSQLShape(t *testing.T) {
	for _, w := range []string{"refunded_minor = 0", "currency = 'GBP'", "interval '4 years'", "o.subscription_id = g.subscription_id",
		"x.email_lc", "x.ended_at IS NULL OR g.paid_at < x.ended_at", "o.status IN ('paid', 'refunded')", "x.scope = 'enduring'"} {
		if !strings.Contains(giftAidCSVSQL, w) {
			t.Errorf("giftAidCSVSQL lacks %q", w)
		}
	}
	if !strings.Contains(giftAidClaimSQL, giftAidCoversSQL) || !strings.Contains(giftAidClaimSQL, "refunded_minor = 0") {
		t.Error("giftAidClaimSQL lacks the coverage rule")
	}
	assertGuardWords(t, giftAidCSVSQL)
	assertGuardWords(t, giftAidClaimSQL)
}

// Two declarations on one email must not hand one person's gift to the other:
// the gift's own declaration, then its subscription's, then the newest.
func TestGiftAidCSVDeclarationOrder(t *testing.T) {
	order := "ORDER BY (x.gift_id = g.id) DESC, EXISTS (SELECT 1 FROM gifts s WHERE s.id = x.gift_id AND s.subscription_id = g.subscription_id) DESC, x.declared_at DESC, x.id DESC LIMIT 1"
	if !strings.Contains(giftAidCSVSQL, order) {
		t.Errorf("giftAidCSVSQL does not prefer the gift's own declaration:\n%s", giftAidCSVSQL)
	}
}

func TestGiftAidCapCellKeepsLimit(t *testing.T) {
	if got := []rune(capCell("="+strings.Repeat("a", 60), 35)); len(got) != 35 || got[0] != '\'' {
		t.Errorf("capCell = %q (%d runes)", string(got), len(got))
	}
	if got := capCell(strings.Repeat("-", 50), 40); len([]rune(got)) != 40 {
		t.Errorf("house = %d runes", len([]rune(got)))
	}
}
