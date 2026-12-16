package main

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func adminReq(path, role string, q map[string][]string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "GET", Pattern: path, Path: path, Query: q, User: &sdk.HTTPUser{ID: "u1", Role: role}}
}

func adminGet(t *testing.T, r sdk.HTTPRequest) sdk.HTTPResponse {
	t.Helper()
	res, err := serve(r)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestAdminSummary(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"currency":"GBP"}`
	h.answer = func(call) (string, error) {
		return `{"today":84200,"month":931500,"paid_today":4,"paid_month":51}`, nil
	}
	res := adminGet(t, adminReq("/admin/summary", "owner", nil))
	want := `{"can_export":true,"currency":"GBP","month":"£9,315","month_name":"January","paid_month":51,"paid_today":4,"today":"£842"}`
	if res.Status != 200 || res.Body != want {
		t.Fatalf("owner: %d %s", res.Status, res.Body)
	}
	if !strings.Contains(adminGet(t, adminReq("/admin/summary", "editor", nil)).Body, `"can_export":false`) {
		t.Error("an editor must not get can_export")
	}
	c := h.dbCalls()[0]
	if c.args[0] != "2027-01-15T00:00:00Z" || c.args[1] != "2027-01-01T00:00:00Z" || c.args[2] != "GBP" {
		t.Errorf("args = %v", c.args)
	}
	assertGuardWords(t, c.sql)
}

func TestAdminGiftsFilters(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `[]`, nil }
	q := map[string][]string{"from": {"2027-01-01"}, "to": {"2027-01-31"}, "status": {"paid"}, "designation": {"fund:general"}, "before": {"90"}}
	res := adminGet(t, adminReq("/admin/gifts", "editor", q))
	if res.Status != 200 || res.Body != `{"gifts":[],"next_before":null}` {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	c := h.dbCalls()[0]
	want := []any{"2027-01-01T00:00:00Z", "2027-02-01T00:00:00Z", "paid", "fund:general", int64(90), 51}
	for i, w := range want {
		if c.args[i] != w {
			t.Errorf("arg %d = %v (%T), want %v", i+1, c.args[i], c.args[i], w)
		}
	}
	if strings.Contains(strings.ToLower(c.sql), "email") {
		t.Error("the list query must not select the email")
	}
	assertGuardWords(t, c.sql)
}

func TestAdminGiftsPageAndNames(t *testing.T) {
	h := newFakeHost(t)
	var rows []string
	for i := 0; i < 51; i++ {
		name := `"first_name":"Ann","last_name":"Lee"`
		if i == 0 {
			name = `"first_name":"","last_name":""`
		}
		rows = append(rows, `{"id":`+itoa(200-i)+`,`+name+`,"when":"2027-01-14T10:30:00Z","amount_minor":2500,"currency":"GBP","to":"General","status":"paid"}`)
	}
	h.answer = func(call) (string, error) { return "[" + strings.Join(rows, ",") + "]", nil }
	res := adminGet(t, adminReq("/admin/gifts", "editor", nil))
	var got struct {
		Gifts []map[string]any `json:"gifts"`
		Next  int64            `json:"next_before"`
	}
	if err := jsonInto(res.Body, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Gifts) != 50 || got.Next != 151 {
		t.Fatalf("%d gifts, next %d", len(got.Gifts), got.Next)
	}
	if got.Gifts[0]["name"] != "Anonymous" || got.Gifts[1]["name"] != "Ann Lee" || got.Gifts[1]["amount"] != "£25" ||
		got.Gifts[1]["when"] != "2027-01-14 10:30" {
		t.Errorf("gifts = %v %v", got.Gifts[0], got.Gifts[1])
	}
	if strings.Contains(res.Body, "@") {
		t.Error("an editor's list holds no email")
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestAdminGiftsBadParams(t *testing.T) {
	newFakeHost(t)
	for _, q := range []map[string][]string{
		{"from": {"15/01/2027"}}, {"to": {"2027-13-01"}}, {"status": {"bogus"}}, {"before": {"x"}}, {"before": {"0"}},
	} {
		if res := adminGet(t, adminReq("/admin/gifts", "owner", q)); res.Status != http.StatusBadRequest {
			t.Errorf("%v: status %d", q, res.Status)
		}
	}
}

func TestAdminGiftsCSV(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `[{"id":7,"when":"2027-01-14T10:30:00Z","first_name":"=cmd","last_name":"Lee","email":"a@example.org","marketing":true,
"amount_minor":2500,"currency":"GBP","to":"General","status":"refunded","refunded_minor":500,"tribute":"Sam"}]`, nil
	}
	res := adminGet(t, adminReq("/admin/gifts.csv", "owner", nil))
	if res.Status != 200 || res.Headers["Content-Type"] != "text/csv; charset=utf-8" ||
		res.Headers["Content-Disposition"] != `attachment; filename="gifts.csv"` {
		t.Fatalf("%d %v", res.Status, res.Headers)
	}
	head := "\xEF\xBB\xBFDate (UTC),Gift reference,First name,Last name,Email,Marketing consent,Amount,Currency,To,Status,Refunded,In memory of\n"
	if !strings.HasPrefix(res.Body, head) {
		t.Errorf("BOM or header: %q", res.Body)
	}
	if !strings.Contains(res.Body, "2027-01-14T10:30:00Z,G-7,'=cmd,Lee,a@example.org,Yes,25.00,GBP,General,refunded,5.00,Sam\n") {
		t.Errorf("row: %q", res.Body)
	}
	assertGuardWords(t, h.dbCalls()[0].sql)
}

func TestAdminGiftsCSVEditorForbidden(t *testing.T) {
	h := newFakeHost(t)
	if res := adminGet(t, adminReq("/admin/gifts.csv", "editor", nil)); res.Status != http.StatusForbidden || len(h.dbCalls()) != 0 {
		t.Fatalf("status %d, %d db calls", res.Status, len(h.dbCalls()))
	}
	r := adminReq("/admin/gifts.csv", "owner", nil)
	r.User = nil
	if res := adminGet(t, r); res.Status != http.StatusForbidden {
		t.Fatalf("no user: %d", res.Status)
	}
}
