package main

import (
	"net/http"
	"strconv"
	"testing"

	"hatamoto.dev/sdk"
)

func id64(n int64) string { return strconv.FormatInt(n, 10) }

func TestPGProductRoundTrip(t *testing.T) {
	e := openPG(t)
	post := func(body string) map[string]any {
		t.Helper()
		code, out := adminPost(t, "/admin/products", nil, asOwner, body)
		if code != http.StatusOK {
			t.Fatalf("POST %s: %d %v", body, code, out)
		}
		return out
	}
	post(`{"name":"Sample Plan","kind":"membership","allowance_count":8,"allowance_period":"month","price_cents":11900,"applies_to":"all"}`)
	post(`{"name":"Sample Intro","kind":"intro","credits":3,"validity_days":21,"price_cents":3900,"applies_to":"all"}`)
	post(`{"name":"Sample Pack","kind":"pack","credits":10,"validity_days":180,"price_cents":19000,"applies_to":"category:Sample Class"}`)
	post(`{"name":"Sample Drop-in","kind":"drop-in","price_cents":2200,"applies_to":"all"}`)
	code, out := adminGet(t, "/admin/products", nil, asOwner, nil)
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, out)
	}
	var kinds []string
	var packID int64
	for _, v := range out["products"].([]any) {
		m := v.(map[string]any)
		kinds = append(kinds, m["kind"].(string))
		if m["kind"] == "pack" {
			packID = int64(m["id"].(float64))
		}
	}
	if len(kinds) != 4 || kinds[0] != "drop-in" || kinds[1] != "pack" || kinds[2] != "intro" || kinds[3] != "membership" {
		t.Fatalf("order %v", kinds)
	}
	// update keeps the kind, a price change stales the stored key
	seed(t, e, `UPDATE cb_products SET stripe_price_id = 'price_1', stripe_price_key = '19000:EUR:once' WHERE id = $1`, packID)
	code, _ = adminPost(t, "/admin/products", nil, asOwner, `{"id":`+id64(packID)+`,"name":"Sample Pack","kind":"pack","credits":10,"validity_days":180,"price_cents":18000,"applies_to":"all"}`)
	if code != http.StatusOK {
		t.Fatal(code)
	}
	p, err := loadProduct(packID)
	if err != nil || p == nil || p.PriceCents != 18000 || p.sellable() {
		t.Fatalf("after the price change: %+v %v", p, err)
	}
	if code, _ := adminPost(t, "/admin/products/{id}/archive", map[string]string{"id": id64(packID)}, asOwner, ""); code != http.StatusOK {
		t.Fatal(code)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_products WHERE id = $1 AND NOT active`, packID); n != 1 {
		t.Error("not archived")
	}
	// restoring through the save
	post(`{"id":` + id64(packID) + `,"name":"Sample Pack","kind":"pack","credits":10,"validity_days":180,"price_cents":18000,"applies_to":"all","active":true}`)
	if n := count(t, e, `SELECT count(*) FROM cb_products WHERE id = $1 AND active`, packID); n != 1 {
		t.Error("not restored")
	}
	if code, _ := adminPost(t, "/admin/products/{id}/archive", map[string]string{"id": "999999"}, asOwner, ""); code != http.StatusNotFound {
		t.Errorf("missing product: %d", code)
	}
	if code, _ := adminPost(t, "/admin/products", nil, asOwner, `{"id":999999,"name":"x","kind":"pack","credits":5,"validity_days":9,"price_cents":100,"applies_to":"all"}`); code != http.StatusNotFound {
		t.Errorf("update of a missing product: %d", code)
	}
}

func TestPGProductChecks(t *testing.T) {
	e := openPG(t)
	for _, body := range []string{
		`{"name":"x","kind":"pack","credits":5,"validity_days":9,"allowance_count":2,"allowance_period":"week","price_cents":100,"applies_to":"all"}`,
		`{"name":"x","kind":"drop-in","price_cents":100,"applies_to":"room:1"}`,
		`{"name":"x","kind":"membership","allowance_count":2,"price_cents":100,"applies_to":"all"}`,
	} {
		if code, out := adminPost(t, "/admin/products", nil, asOwner, body); code != http.StatusBadRequest {
			t.Errorf("%s: %d %v", body, code, out)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM cb_products`); n != 0 {
		t.Errorf("%d rows written by refused saves", n)
	}
	// the database itself refuses a pack with an allowance
	err := e.host(sdk.FnDBExec, map[string]any{"sql": `INSERT INTO cb_products (name, kind, price_cents, currency, allowance_count, allowance_period) VALUES ('x', 'pack', 100, 'EUR', 2, 'week')`, "args": []any{}}, nil)
	if err == nil {
		t.Error("cb_products_allowance_chk did not refuse a pack with an allowance")
	}
}
