package main

import (
	"net/http"
	"reflect"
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
	h.settings = `{"currency":"GBP","funds":[{"slug":"roof","label":"Roof repair"}]}`
	h.answer = func(c call) (string, error) {
		if c.sql == byDesignationSQL {
			return `[{"label":"Roof","gifts":3,"total":31000},{"label":"Where most needed","gifts":1,"total":500}]`, nil
		}
		return `{"today":84200,"month":931500,"paid_today":4,"paid_month":51}`, nil
	}
	h.entities = func(fn string, a map[string]any) (string, error) {
		return `{"items":[{"schema_slug":"campaign","name":"Winter warmth","status":"published","path":"/campaigns/winter","attributes":{"goal_amount":500}},` +
			`{"schema_slug":"page","name":"About","status":"published","path":"/about","attributes":{"goal_amount":1}},` +
			`{"schema_slug":"campaign","name":"Plain","status":"published","path":"/campaigns/plain","attributes":{}}],"next_cursor":null}`, nil
	}
	res := adminGet(t, adminReq("/admin/summary", "owner", nil))
	var got struct {
		CanExport     bool                `json:"can_export"`
		Month         string              `json:"month"`
		ByDesignation []map[string]any    `json:"by_designation"`
		Destinations  []map[string]string `json:"destinations"`
	}
	if err := jsonInto(res.Body, &got); err != nil || res.Status != 200 || !got.CanExport || got.Month != "£9,315" {
		t.Fatalf("owner: %d %s", res.Status, res.Body)
	}
	if len(got.ByDesignation) != 2 || got.ByDesignation[0]["label"] != "Roof" || got.ByDesignation[0]["total"] != "£310" || got.ByDesignation[0]["gifts"] != float64(3) {
		t.Errorf("by_designation %v", got.ByDesignation)
	}
	wantDest := []map[string]string{{"for": "fund:where_most_needed", "label": fundDefaultLabel}, {"for": "fund:roof", "label": "Roof repair"}, {"for": "/campaigns/winter", "label": "Winter warmth"}}
	if !reflect.DeepEqual(got.Destinations, wantDest) {
		t.Errorf("destinations %v", got.Destinations)
	}
	if !strings.Contains(adminGet(t, adminReq("/admin/summary", "editor", nil)).Body, `"can_export":false`) {
		t.Error("an editor must not get can_export")
	}
	c := h.dbCalls()[0]
	if c.args[0] != "2027-01-15T00:00:00Z" || c.args[1] != "2027-01-01T00:00:00Z" || c.args[2] != "GBP" {
		t.Errorf("args = %v", c.args)
	}
	by := h.dbCalls()[1]
	if by.args[0] != "2027-01-01T00:00:00Z" || by.args[1] != "GBP" {
		t.Errorf("by designation args = %v", by.args)
	}
	assertGuardWords(t, c.sql)
	assertGuardWords(t, byDesignationSQL)
}

func TestAdminSummaryDestinationsFailOpen(t *testing.T) {
	h := newFakeHost(t) // entities nil: entities.list fails
	h.settings = `{"currency":"GBP"}`
	h.answer = func(c call) (string, error) {
		if c.sql == byDesignationSQL {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable}
		}
		return `{"today":0,"month":0,"paid_today":0,"paid_month":0}`, nil
	}
	res := adminGet(t, adminReq("/admin/summary", "owner", nil))
	if res.Status != 200 || !strings.Contains(res.Body, `"by_designation":[]`) || !strings.Contains(res.Body, `"for":"fund:where_most_needed"`) {
		t.Errorf("%d %s", res.Status, res.Body)
	}
}

func TestAdminSummaryDestinationsByType(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"currency":"GBP","designation_types":["project","appeal"]}`
	h.answer = func(c call) (string, error) { return `{}`, nil }
	var schemas []any
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn == sdk.FnEntitiesList {
			schemas = append(schemas, a["schema_slug"])
		}
		return `{"items":[],"next_cursor":"c1"}`, nil
	}
	adminGet(t, adminReq("/admin/summary", "owner", nil))
	if len(schemas) != 4 || schemas[0] != "project" || schemas[2] != "appeal" {
		t.Errorf("list calls by schema: %v", schemas)
	}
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
		rows = append(rows, `{"id":`+itoa(200-i)+`,`+name+`,"when":"2027-01-14T10:30:00Z","amount_minor":2500,"currency":"GBP","to":"General","status":"paid","method":"cash"}`)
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
		got.Gifts[1]["when"] != "2027-01-14 10:30" || got.Gifts[1]["method"] != "cash" {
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

func giftAidSummaryHost(t *testing.T, settings string) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	h.settings = settings
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case byDesignationSQL:
			return `[]`, nil
		case giftAidClaimSQL:
			return `{"total":12000}`, nil
		}
		return `{"today":0,"month":0,"paid_today":0,"paid_month":0}`, nil
	}
	return h
}

func claimCalls(h *fakeHost) int {
	n := 0
	for _, c := range h.dbCalls() {
		if c.sql == giftAidClaimSQL {
			n++
		}
	}
	return n
}

func TestAdminSummaryGiftAid(t *testing.T) {
	h := giftAidSummaryHost(t, `{"currency":"GBP","gift_aid_enabled":true}`)
	res := adminGet(t, adminReq("/admin/summary", "owner", nil))
	if !strings.Contains(res.Body, `"giftaid_claim":"£30"`) || !strings.Contains(res.Body, `"giftaid_csv":"/admin/giftaid.csv"`) {
		t.Errorf("owner: %s", res.Body)
	}
	var claim call
	for _, c := range h.dbCalls() {
		if c.sql == giftAidClaimSQL {
			claim = c
		}
	}
	if claim.args[0] != "2023-01-15T12:00:00Z" {
		t.Errorf("claim since = %v", claim.args)
	}

	h = giftAidSummaryHost(t, `{"currency":"GBP","gift_aid_enabled":true}`)
	if res := adminGet(t, adminReq("/admin/summary", "editor", nil)); strings.Contains(res.Body, "giftaid") || claimCalls(h) != 0 {
		t.Errorf("editor: %s", res.Body)
	}
	h = giftAidSummaryHost(t, `{"currency":"GBP"}`)
	if res := adminGet(t, adminReq("/admin/summary", "owner", nil)); strings.Contains(res.Body, "giftaid") || claimCalls(h) != 0 {
		t.Errorf("switch off: %s", res.Body)
	}
}

func TestAdminSummaryGiftAidFailOpen(t *testing.T) {
	h := giftAidSummaryHost(t, `{"currency":"GBP","gift_aid_enabled":true}`)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == giftAidClaimSQL {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "total 12000"}
		}
		return inner(c)
	}
	res := adminGet(t, adminReq("/admin/summary", "owner", nil))
	if res.Status != 200 || strings.Contains(res.Body, "giftaid") {
		t.Errorf("%d %s", res.Status, res.Body)
	}
	n := 0
	for _, l := range h.logs {
		if strings.Contains(l, "giftaid") {
			n++
		}
		if strings.Contains(l, "12000") {
			t.Errorf("log leaks an amount: %q", l)
		}
	}
	if n != 1 {
		t.Errorf("logs = %v", h.logs)
	}
}

// gifts.marketing_consent and donors.marketing_consent both exist: selecting both into one
// subquery makes x.marketing_consent ambiguous and the CSV download fails on a real database.
func TestGiftsCSVSQLNamesMarketingOnce(t *testing.T) {
	if strings.Contains(giftsCSVSQL, "d.marketing_consent") {
		t.Error("giftsCSVSQL selects donors.marketing_consent next to g.*, which makes the column ambiguous")
	}
}
