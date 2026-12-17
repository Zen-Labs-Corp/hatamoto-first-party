package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func ledgerAdminReq(pattern string, user *sdk.HTTPUser) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "GET", Pattern: pattern, User: user, Query: ledgerQ}
}

func TestLedgerCSV(t *testing.T) {
	paid := int64(9900)
	rows := []csvLedgerSale{
		{ID: 2, CreatedAt: "2027-01-01T11:59:00Z", PaidAt: "2027-01-01T12:00:00+00:00", Plan: "=HYPERLINK(1)", Status: "paid", AmountMinor: 9900, PaidMinor: &paid,
			Currency: "GBP", Credits: 5, Used: 2, PaymentIntent: "pi_test_abc123"},
		{ID: 1, CreatedAt: "2027-01-01T11:00:00Z", Plan: "Five entries", Status: "open", AmountMinor: 2950, Currency: "GBP", Credits: 5},
	}
	out, fits, err := ledgerCSV(rows, maxCSVBytes)
	if err != nil || !fits {
		t.Fatalf("fits %v err %v", fits, err)
	}
	if !strings.HasPrefix(out, csvBOM) {
		t.Error("no BOM")
	}
	lines := strings.Split(strings.TrimSpace(strings.TrimPrefix(out, csvBOM)), "\n")
	if len(lines) != 3 || lines[0] != strings.Join(ledgerCSVHead, ",") {
		t.Fatalf("lines = %q", lines)
	}
	if want := "2,2027-01-01T11:59:00Z,2027-01-01T12:00:00Z,'=HYPERLINK(1),paid,99,99,GBP,5,2,pi_test_abc123"; lines[1] != want {
		t.Errorf("row = %s", lines[1])
	}
	if want := "1,2027-01-01T11:00:00Z,,Five entries,open,29.50,,GBP,5,0,"; lines[2] != want {
		t.Errorf("open row = %s", lines[2])
	}
	if _, fits, _ := ledgerCSV(rows, 10); fits {
		t.Error("an oversize file was written")
	}
	for _, sql := range []string{ledgerCSVSQL, ledgerSalesSQL} {
		if strings.Contains(sql, "email") || strings.Contains(sql, "contributor") || strings.Contains(sql, "session_id") {
			t.Errorf("sales SQL reads a buyer column: %.60s", sql)
		}
		assertGuardWords(t, sql)
	}
}

func TestLedgerCSVRoute(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return `[{"id":5,"plan":"Five entries","status":"paid","amount_minor":100,"paid_minor":100,"currency":"GBP","credits":5,"used":1}]`, nil
	}
	res, _ := serve(ledgerAdminReq("/admin/placements.csv", owner))
	if res.Status != 200 || !strings.HasPrefix(res.Headers["Content-Type"], "text/csv") || !strings.Contains(res.Headers["Content-Disposition"], "credit-sales-2027-01-01.csv") {
		t.Fatalf("%d %v", res.Status, res.Headers)
	}
	if !strings.Contains(res.Body, "Five entries") || !strings.Contains(h.dbCalls()[0].sql, "reason = 'purchase'") {
		t.Errorf("body %q", res.Body)
	}
}

func TestLedgerCSVTooManyRows(t *testing.T) {
	h := newFakeHost(t)
	n := 0
	h.answer = func(c call) (string, error) {
		var parts []string
		for i := 0; i < csvBatch; i++ {
			n++
			parts = append(parts, fmt.Sprintf(`{"id":%d,"plan":"x","status":"open","amount_minor":1,"currency":"GBP"}`, 1000000-n))
		}
		return "[" + strings.Join(parts, ",") + "]", nil
	}
	if res, _ := serve(ledgerAdminReq("/admin/placements.csv", owner)); res.Status != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d, want 413", res.Status)
	}
}

func TestLedgerSalesList(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return `{"rows":[{"id":5,"plan":"Five entries","status":"paid","credits":5,"used":1}],"total":1}`, nil
	}
	res, _ := serve(ledgerAdminReq("/admin/placements", owner))
	if res.Status != 200 || !strings.Contains(res.Body, `"Five entries"`) || !strings.Contains(res.Body, `"total":1`) {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	for _, bad := range []string{"contributor", "email", "payment_intent"} {
		if strings.Contains(res.Body, bad) || strings.Contains(ledgerSalesSQL, bad) {
			t.Errorf("the list holds %q", bad)
		}
	}
	if res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/placements", User: owner, Query: map[string][]string{"kind": {"credits"}, "page": {"0"}}}); res.Status != 400 {
		t.Errorf("page 0 = %d", res.Status)
	}
	if len(h.dbCalls()) != 1 {
		t.Errorf("db calls = %d", len(h.dbCalls()))
	}
}

func TestLedgerSalesOwnerOnly(t *testing.T) {
	h := newFakeHost(t)
	for _, p := range []string{"/admin/placements", "/admin/placements.csv"} {
		for _, user := range []*sdk.HTTPUser{nil, editor} {
			if res, _ := serve(ledgerAdminReq(p, user)); res.Status != http.StatusForbidden {
				t.Errorf("%s as %v = %d, want 403", p, user, res.Status)
			}
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Error("a refused request reached the database")
	}
}

func TestLedgerSalesWithoutKindKeepsPlacements(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return "[]", nil }
	if res, _ := serve(sdkGet("/admin/placements.csv")); res.Status != 200 {
		t.Fatalf("status %d", res.Status)
	}
	if c := h.dbCalls(); len(c) != 1 || !strings.Contains(c[0].sql, "lst_placements") {
		t.Errorf("calls = %v", c)
	}
}
