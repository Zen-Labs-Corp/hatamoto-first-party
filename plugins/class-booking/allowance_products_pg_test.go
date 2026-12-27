package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestPGPlanProductSaveAndReload(t *testing.T) {
	e := openPG(t)
	post := func(user, body string) (int, map[string]any) {
		t.Helper()
		if user == "editor" {
			return adminPost(t, "/admin/products", nil, asEditor, body)
		}
		return adminPost(t, "/admin/products", nil, asOwner, body)
	}
	const plan = `{"name":"Sample Plan","kind":"membership","price_cents":19000,"applies_to":"all",` +
		`"includes":[{"kind":"day","quantity":6,"rollover_cap":null},{"kind":"hour","quantity":4,"rollover_cap":2}],` +
		`"discounts":[{"applies_to":"room","percent":30}],"member_info":"Door code 1234\nWifi: sample"}`
	code, out := post("owner", plan)
	if code != http.StatusOK {
		t.Fatalf("save: %d %v", code, out)
	}
	id := int64(out["product"].(map[string]any)["id"].(float64))
	p, err := loadProduct(id)
	if err != nil || p == nil {
		t.Fatal(err)
	}
	if len(p.Includes) != 2 || p.Includes[0].Kind != "day" || *p.Includes[0].Quantity != 6 || p.Includes[0].RolloverCap != nil ||
		p.Includes[1].Kind != "hour" || *p.Includes[1].Quantity != 4 || *p.Includes[1].RolloverCap != 2 {
		t.Errorf("includes = %+v", p.Includes)
	}
	if len(p.Discounts) != 1 || p.Discounts[0].AppliesTo != "room" || p.Discounts[0].Percent != 30 || p.MemberInfo != "Door code 1234\nWifi: sample" {
		t.Errorf("discounts %+v, info %q", p.Discounts, p.MemberInfo)
	}
	if got := planTerms(*p); got != "6 desk days a month · 4 room hours a month · 30% off rooms" {
		t.Errorf("terms = %q", got)
	}

	// A save replaces: hours unlimited, days gone, a day discount instead, no info.
	seed(t, e, `UPDATE cb_products SET stripe_price_id = 'price_1', stripe_price_key = '19000:EUR:month' WHERE id = $1`, id)
	code, out = post("owner", `{"id":`+id64(id)+`,"name":"Sample Plan","kind":"membership","price_cents":19000,"applies_to":"all",`+
		`"includes":[{"kind":"hour","quantity":null,"rollover_cap":null}],"discounts":[{"applies_to":"day","percent":20}],"member_info":""}`)
	if code != http.StatusOK {
		t.Fatalf("replace: %d %v", code, out)
	}
	p, _ = loadProduct(id)
	if len(p.Includes) != 1 || p.Includes[0].Kind != "hour" || p.Includes[0].Quantity != nil || len(p.Discounts) != 1 || p.Discounts[0].AppliesTo != "day" || p.MemberInfo != "" {
		t.Errorf("after replace: %+v %+v %q", p.Includes, p.Discounts, p.MemberInfo)
	}
	if got := planTerms(*p); got != "unlimited room hours · 20% off day passes" {
		t.Errorf("terms = %q", got)
	}
	if p.StripePriceKey != "19000:EUR:month" {
		t.Errorf("price key = %q", p.StripePriceKey)
	}

	// Saving without the keys clears them; archiving keeps the rows.
	code, _ = post("owner", `{"id":`+id64(id)+`,"name":"Sample Plan","kind":"membership","price_cents":19000,"applies_to":"all","includes":[{"kind":"day","quantity":2,"rollover_cap":null}]}`)
	if code != http.StatusOK {
		t.Fatal(code)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_plan_grants WHERE product_id = $1`, id); n != 1 {
		t.Errorf("grants = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_discounts WHERE product_id = $1`, id); n != 0 {
		t.Errorf("discounts = %d, want 0", n)
	}
	code, _ = adminPost(t, "/admin/products/{id}/archive", map[string]string{"id": id64(id)}, asOwner, `{}`)
	if code != http.StatusOK {
		t.Fatal(code)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_plan_grants WHERE product_id = $1`, id); n != 1 {
		t.Errorf("archive dropped the grants: %d", n)
	}

	// An editor is refused; an unknown key and a plan on a pack are 400.
	if code, _ = post("editor", plan); code != http.StatusForbidden {
		t.Errorf("editor: %d, want 403", code)
	}
	if code, _ = post("owner", `{"name":"P","kind":"membership","price_cents":100,"applies_to":"all","allowance_used":3}`); code != http.StatusBadRequest {
		t.Errorf("unknown key: %d, want 400", code)
	}
	if code, _ = post("owner", `{"name":"P","kind":"pack","credits":5,"validity_days":30,"price_cents":100,"applies_to":"all","member_info":"x"}`); code != http.StatusBadRequest {
		t.Errorf("member info on a pack: %d, want 400", code)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_products WHERE name = 'P'`); n != 0 {
		t.Errorf("a refused save left %d products", n)
	}
	if strings.Contains(planTerms(product{Kind: "pack", Credits: ip(5)}), "desk") {
		t.Error("a pack prints plan terms")
	}
}
