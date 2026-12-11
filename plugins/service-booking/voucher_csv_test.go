package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestVouchersCSV(t *testing.T) {
	rows := []csvVoucher{
		{ID: 1, Code: "GV-ABCD-EFGH", Status: "active", Currency: "EUR", Amount: 5050, Balance: 5, Service: "=SUM(A1)",
			BuyerName: "+Bea", BuyerEmail: "@bea@example.test", ToName: "Cy, \"C\"", SendOn: "2027-01-03", ExpiresOn: "2032-01-03",
			CreatedAt: "2027-01-01T13:00:00+01:00"},
		{ID: 2, Code: "GV-JJJJ-KKKK", Status: "void", Currency: "JPY", Amount: 12000, CreatedAt: "2027-01-01T12:00:00Z"},
		{ID: 3, Code: "GV-MMMM-NNNN", Status: "active", Currency: "KWD", Amount: 25000, Balance: 1, CreatedAt: "2027-01-01T12:00:00Z"},
	}
	body, fits, err := vouchersCSV(rows, maxCSVBytes)
	if err != nil || !fits {
		t.Fatalf("%v %v", fits, err)
	}
	if !strings.HasPrefix(body, "\xEF\xBB\xBFcode,status,currency,amount,balance,service,buyer_name,buyer_email,to_name,to_email,send_on,expires_on,created_at\n") {
		t.Errorf("BOM or header: %q", body[:90])
	}
	lines := strings.Split(strings.TrimSpace(body), "\n")
	want := []string{
		`GV-ABCD-EFGH,active,EUR,50.50,0.05,'=SUM(A1),'+Bea,'@bea@example.test,"Cy, ""C""",,2027-01-03,2032-01-03,2027-01-01T12:00:00Z`,
		`GV-JJJJ-KKKK,void,JPY,12000,0,,,,,,,,2027-01-01T12:00:00Z`,
		`GV-MMMM-NNNN,active,KWD,25.000,0.001,,,,,,,,2027-01-01T12:00:00Z`,
	}
	for i, w := range want {
		if lines[i+1] != w {
			t.Errorf("row %d = %s\nwant    %s", i+1, lines[i+1], w)
		}
	}
	if strings.Contains(body, "secret") || strings.Contains(body, "message") {
		t.Error("the export names the secret or the message")
	}
	if _, fits, _ := vouchersCSV(rows, 200); fits {
		t.Error("a file over the cap must not be returned")
	}
}

func voucherCSVHost(t *testing.T, batch string) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "id > $1") {
			return batch, nil
		}
		return "null", nil
	}
	return h
}

func TestVouchersCSVRoute(t *testing.T) {
	one := `[{"id":1,"code":"GV-ABCD-EFGH","status":"active","currency":"EUR","amount":20000,"balance":20000,"created_at":"2027-01-01T12:00:00Z"}]`
	h := voucherCSVHost(t, one)
	res, err := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/exports/vouchers.csv", User: asOwner})
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("%v %d %s", err, res.Status, res.Body)
	}
	if res.Headers["Content-Type"] != "text/csv; charset=utf-8" || res.Headers["Content-Disposition"] != `attachment; filename="vouchers-2027-01-01.csv"` ||
		res.Headers["Cache-Control"] != "no-store" {
		t.Errorf("headers = %v", res.Headers)
	}
	if !strings.HasPrefix(res.Body, "\xEF\xBB\xBFcode,") || !strings.Contains(res.Body, "200.00") {
		t.Errorf("body = %q", res.Body)
	}
	if h.calls[0].args[0] != int64(0) {
		t.Errorf("first batch starts after %v, want 0", h.calls[0].args[0])
	}
	assertGuardWords(t, vouchersCSVSQL)
	if strings.Contains(vouchersCSVSQL, "secret") || strings.Contains(vouchersCSVSQL, "message") {
		t.Error("the export statement selects the secret or the message")
	}
	if res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/exports/vouchers.csv", User: asEditor}); res.Status != http.StatusForbidden || strings.Contains(res.Body, "GV-ABCD") {
		t.Errorf("editor: %d", res.Status)
	}
	if res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/exports/vouchers.csv"}); res.Status != http.StatusForbidden {
		t.Errorf("no user: %d", res.Status)
	}
}

func TestVouchersCSVTooLarge(t *testing.T) {
	row := `{"id":1,"code":"GV-ABCD-EFGH","status":"active","currency":"EUR","amount":1,"created_at":"2027-01-01T12:00:00Z"}`
	batch := "[" + strings.Repeat(row+",", csvBatch-1) + row + "]"
	voucherCSVHost(t, batch)
	res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/exports/vouchers.csv", User: asOwner})
	if res.Status != http.StatusRequestEntityTooLarge || strings.Contains(res.Body, "code,") {
		t.Errorf("%d %.80s", res.Status, res.Body)
	}
}
