package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const discountListCell = `{"discounts":[{"id":4,"code":"SPRING10","title":"","type":"percent","value":1000,"scope":"order",
  "scope_ids":[],"min_spend":0,"min_qty":0,"starts_at":null,"ends_at":null,"max_uses":100,"once_per_email":true,
  "active":true,"used":38,"held":2,"amount_off":41200,"updated_at":"2027-01-01T10:00:00+00:00"}],
  "collections":[{"id":3,"title":"Knitwear"}]}`

// discountsHost answers the discount statements with the given cells.
func discountsHost(t *testing.T, answers map[string]string) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"currency":"GBP"}`
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlDiscountList:
			return discountListCell, nil
		case sqlCollectionsExist:
			if a, ok := answers[c.sql]; ok {
				return a, nil
			}
			return `{"n":1}`, nil
		}
		if a, ok := answers[c.sql]; ok {
			if strings.HasPrefix(a, "ERR:") {
				return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: a[4:]}
			}
			return a, nil
		}
		return "null", nil
	}
	return h
}

func discountsPostAs(role string, body any) (sdk.HTTPResponse, error) {
	r := adminRequest("POST", routeAdminDiscounts, role)
	if s, ok := body.(string); ok {
		r.Body = s
	} else {
		b, _ := json.Marshal(body)
		r.Body = string(b)
	}
	return serve(r)
}

func newDiscount() map[string]any {
	return map[string]any{"code": "SPRING10", "title": "", "type": "percent", "value": 1250, "scope": "order",
		"scope_ids": []string{}, "min_spend": 0, "min_qty": 0, "starts_at": "", "ends_at": "", "max_uses": 100,
		"once_per_email": true, "active": true}
}

func with(d map[string]any, kv ...any) map[string]any {
	out := map[string]any{}
	for k, v := range d {
		out[k] = v
	}
	for i := 0; i < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}

func saveDiscountBody(d map[string]any, token string) map[string]any {
	return map[string]any{"action": "save", "discount": d, "updated_at": token}
}

func TestAdminDiscountsList(t *testing.T) {
	discountsHost(t, nil)
	resp, err := serve(adminRequest("GET", routeAdminDiscounts, "owner"))
	if err != nil || resp.Status != 200 {
		t.Fatalf("list = %d %v %s", resp.Status, err, resp.Body)
	}
	var got struct {
		Discounts   []map[string]any `json:"discounts"`
		Collections []map[string]any `json:"collections"`
		Currency    string           `json:"currency"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Discounts) != 1 || got.Discounts[0]["used"] != float64(38) || got.Discounts[0]["held"] != float64(2) ||
		got.Discounts[0]["amount_off"] != float64(41200) || len(got.Collections) != 1 || got.Currency != "GBP" {
		t.Errorf("answer = %s", resp.Body)
	}
}

func TestAdminDiscountsEditorRefused(t *testing.T) {
	h := discountsHost(t, nil)
	for _, role := range []string{"editor", "viewer", ""} {
		if resp, _ := serve(adminRequest("GET", routeAdminDiscounts, role)); resp.Status != 403 {
			t.Errorf("GET as %q = %d", role, resp.Status)
		}
		if resp, _ := discountsPostAs(role, saveDiscountBody(newDiscount(), "")); resp.Status != 403 {
			t.Errorf("POST as %q = %d", role, resp.Status)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("refused requests made host calls: %v", h.calls)
	}
}

func TestAdminDiscountsCreate(t *testing.T) {
	h := discountsHost(t, map[string]string{sqlDiscountInsert: `{"id":9,"full":false}`})
	// A percentage typed as 12.5 arrives as 1250 basis points.
	resp, err := discountsPostAs("owner", saveDiscountBody(with(newDiscount(), "starts_at", "2026-12-20T09:00:00Z"), ""))
	if err != nil || resp.Status != 200 {
		t.Fatalf("create = %d %v %s", resp.Status, err, resp.Body)
	}
	var got map[string]any
	_ = json.Unmarshal([]byte(resp.Body), &got)
	if got["id"] != float64(9) || got["updated_at"] == "" {
		t.Errorf("answer = %v", got)
	}
	var ins call
	for _, c := range h.calls {
		if c.sql == sqlDiscountInsert {
			ins = c
		}
	}
	if ins.args[0] != "SPRING10" || ins.args[3] != int64(1250) || ins.args[8] != "2026-12-20T09:00:00Z" || ins.args[9] != "" {
		t.Errorf("insert args = %v", ins.args)
	}
}

func TestAdminDiscountsAutomaticOffer(t *testing.T) {
	discountsHost(t, map[string]string{sqlDiscountInsert: `{"id":2,"full":false}`})
	offer := with(newDiscount(), "code", "", "title", "Free delivery", "type", "free_shipping", "value", 0, "once_per_email", false)
	if resp, _ := discountsPostAs("owner", saveDiscountBody(offer, "")); resp.Status != 200 {
		t.Errorf("offer = %d %s", resp.Status, resp.Body)
	}
}

func TestAdminDiscountsEdit(t *testing.T) {
	h := discountsHost(t, map[string]string{sqlDiscountUpdate: `{"done":true}`})
	d := with(newDiscount(), "id", 4)
	resp, _ := discountsPostAs("owner", saveDiscountBody(d, "2027-01-01T10:00:00+00:00"))
	if resp.Status != 200 {
		t.Fatalf("edit = %d %s", resp.Status, resp.Body)
	}
	for _, c := range h.calls {
		if c.sql == sqlDiscountUpdate && (c.args[0] != int64(4) || c.args[14] != "2027-01-01T10:00:00+00:00") {
			t.Errorf("update args = %v", c.args)
		}
	}
	if statementsRun(h, sqlDiscountUpdate) != 1 {
		t.Error("update not run")
	}
}

func TestAdminDiscountsStaleToken(t *testing.T) {
	discountsHost(t, map[string]string{sqlDiscountUpdate: `{"done":false}`})
	resp, _ := discountsPostAs("owner", saveDiscountBody(with(newDiscount(), "id", 4), "2027-01-01T10:00:00+00:00"))
	if resp.Status != 409 || !strings.Contains(resp.Body, "Changed elsewhere, reload.") {
		t.Errorf("stale = %d %s", resp.Status, resp.Body)
	}
	// An edit without its token is not a save.
	if resp, _ := discountsPostAs("owner", saveDiscountBody(with(newDiscount(), "id", 4), "")); resp.Status != 400 {
		t.Errorf("no token = %d", resp.Status)
	}
}

func TestAdminDiscountsDuplicateCode(t *testing.T) {
	discountsHost(t, map[string]string{sqlDiscountInsert: `ERR:duplicate key value violates unique constraint "discounts_code"`})
	resp, _ := discountsPostAs("owner", saveDiscountBody(newDiscount(), ""))
	if resp.Status != 409 || !strings.Contains(resp.Body, "That code is already used.") {
		t.Errorf("duplicate = %d %s", resp.Status, resp.Body)
	}
}

func TestAdminDiscountsFull(t *testing.T) {
	discountsHost(t, map[string]string{sqlDiscountInsert: `{"id":null,"full":true}`})
	resp, _ := discountsPostAs("owner", saveDiscountBody(newDiscount(), ""))
	if resp.Status != 400 || !strings.Contains(resp.Body, "200 discounts") {
		t.Errorf("full = %d %s", resp.Status, resp.Body)
	}
}

func TestAdminDiscountsValidation(t *testing.T) {
	h := discountsHost(t, nil)
	ids := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = "p" + strings.Repeat("x", i%5) + string(rune('a'+i%26)) + strings.Repeat("0", i/26)
		}
		return out
	}
	cases := []struct {
		name string
		d    map[string]any
		want string
	}{
		{"short code", with(newDiscount(), "code", "ab"), "3 to 32"},
		{"bad code char", with(newDiscount(), "code", "SPRING 10"), "3 to 32"},
		{"offer without title", with(newDiscount(), "code", "", "once_per_email", false), "title"},
		{"long title", with(newDiscount(), "title", strings.Repeat("a", 81)), "title"},
		{"unknown type", with(newDiscount(), "type", "bogo"), "Choose a type"},
		{"percent zero", with(newDiscount(), "value", 0), "percentage"},
		{"percent over", with(newDiscount(), "value", 10001), "percentage"},
		{"fixed zero", with(newDiscount(), "type", "fixed", "value", 0), "above zero"},
		{"fixed huge", with(newDiscount(), "type", "fixed", "value", maxRefundAmount+1), "above zero"},
		{"free shipping with value", with(newDiscount(), "type", "free_shipping", "value", 5), "Free delivery"},
		{"free shipping on products", with(newDiscount(), "type", "free_shipping", "value", 0, "scope", "products", "scope_ids", []string{"p1"}), "Free delivery"},
		{"unknown scope", with(newDiscount(), "scope", "everything"), "applies to"},
		{"order with ids", with(newDiscount(), "scope_ids", []string{"p1"}), "whole-order"},
		{"products none", with(newDiscount(), "scope", "products"), "1 to 100 products"},
		{"products 101", with(newDiscount(), "scope", "products", "scope_ids", ids(101)), "1 to 100 products"},
		{"product id long", with(newDiscount(), "scope", "products", "scope_ids", []string{strings.Repeat("a", 65)}), "64 characters"},
		{"collections 21", with(newDiscount(), "scope", "collections", "scope_ids", func() []string {
			out := make([]string, 21)
			for i := range out {
				out[i] = string(rune('1'+i%9)) + strings.Repeat("0", i/9)
			}
			return out
		}()), "1 to 20 collections"},
		{"collection not a number", with(newDiscount(), "scope", "collections", "scope_ids", []string{"knitwear"}), "exist"},
		{"negative spend", with(newDiscount(), "min_spend", -1), "minimum spend"},
		{"quantity over", with(newDiscount(), "min_qty", 10000), "minimum quantity"},
		{"uses over", with(newDiscount(), "max_uses", 1_000_001), "Total uses"},
		{"once per email without code", with(newDiscount(), "code", "", "title", "Offer"), "needs a code"},
		{"bad start", with(newDiscount(), "starts_at", "tomorrow"), "start date"},
		{"bad end", with(newDiscount(), "ends_at", "2026-12-20"), "end date"},
		{"end before start", with(newDiscount(), "starts_at", "2026-12-20T09:00:00Z", "ends_at", "2026-12-20T09:00:00Z"), "after the start"},
	}
	for _, c := range cases {
		resp, _ := discountsPostAs("owner", saveDiscountBody(c.d, ""))
		if resp.Status != 400 || !strings.Contains(resp.Body, c.want) {
			t.Errorf("%s = %d %s, want 400 with %q", c.name, resp.Status, resp.Body, c.want)
		}
	}
	if statementsRun(h, sqlDiscountInsert) != 0 {
		t.Error("an invalid discount reached the insert")
	}
}

func TestAdminDiscountsCollectionMustExist(t *testing.T) {
	discountsHost(t, map[string]string{sqlCollectionsExist: `{"n":1}`, sqlDiscountInsert: `{"id":5,"full":false}`})
	d := with(newDiscount(), "scope", "collections", "scope_ids", []string{"3", "8"})
	resp, _ := discountsPostAs("owner", saveDiscountBody(d, ""))
	if resp.Status != 400 || !strings.Contains(resp.Body, "exist") {
		t.Errorf("missing collection = %d %s", resp.Status, resp.Body)
	}
	d = with(newDiscount(), "scope", "collections", "scope_ids", []string{"3"})
	if resp, _ := discountsPostAs("owner", saveDiscountBody(d, "")); resp.Status != 200 {
		t.Errorf("collection scope = %d %s", resp.Status, resp.Body)
	}
}

func TestAdminDiscountsRefusesUnknownKeys(t *testing.T) {
	discountsHost(t, nil)
	for _, k := range []string{"uses"} {
		resp, _ := discountsPostAs("owner", saveDiscountBody(with(newDiscount(), k, 1), ""))
		if resp.Status != 400 {
			t.Errorf("%s accepted: %d", k, resp.Status)
		}
	}
}

func TestAdminDiscountsAccess(t *testing.T) {
	h := discountsHost(t, map[string]string{sqlDiscountInsert: `{"id":5,"full":false}`})
	tiers17 := make([]string, 17)
	for i := range tiers17 {
		tiers17[i] = "tier" + strings.Repeat("a", i)
	}
	for name, d := range map[string]map[string]any{
		"unknown level": with(newDiscount(), "access_level", "gold"),
		"bad slug":      with(newDiscount(), "access_tiers", []string{"Bad_Slug"}),
		"17 tiers":      with(newDiscount(), "access_tiers", tiers17),
	} {
		if resp, _ := discountsPostAs("owner", saveDiscountBody(d, "")); resp.Status != 400 {
			t.Errorf("%s = %d %s, want 400", name, resp.Status, resp.Body)
		}
	}
	if statementsRun(h, sqlDiscountInsert) != 0 {
		t.Error("an invalid member scope reached the insert")
	}
	d := with(newDiscount(), "access_level", "members", "access_tiers", []string{"friends", "friends"})
	if resp, _ := discountsPostAs("owner", saveDiscountBody(d, "")); resp.Status != 200 {
		t.Fatalf("members + friends = %d %s", resp.Status, resp.Body)
	}
	var ins call
	for _, c := range h.calls {
		if c.sql == sqlDiscountInsert {
			ins = c
		}
	}
	if ins.args[14] != "members" || ins.args[15] != `["friends"]` {
		t.Errorf("insert access args = %v %v", ins.args[14], ins.args[15])
	}
}

func TestAdminDiscountsDelete(t *testing.T) {
	h := discountsHost(t, map[string]string{sqlDiscountDelete: `{"done":true,"used":false}`})
	del := map[string]any{"action": "delete", "discount": map[string]any{"id": 4}}
	if resp, _ := discountsPostAs("owner", del); resp.Status != 200 {
		t.Errorf("delete = %d %s", resp.Status, resp.Body)
	}
	if statementsRun(h, sqlDiscountDelete) != 1 {
		t.Error("delete not run")
	}
}

func TestAdminDiscountsDeleteUsed(t *testing.T) {
	discountsHost(t, map[string]string{sqlDiscountDelete: `{"done":false,"used":true}`})
	del := map[string]any{"action": "delete", "discount": map[string]any{"id": 4}}
	resp, _ := discountsPostAs("owner", del)
	if resp.Status != 409 || !strings.Contains(resp.Body, "Used by orders. Turn it off instead.") {
		t.Errorf("delete used = %d %s", resp.Status, resp.Body)
	}
	if resp, _ := discountsPostAs("owner", map[string]any{"action": "delete", "discount": map[string]any{}}); resp.Status != 400 {
		t.Errorf("delete without id = %d", resp.Status)
	}
}
