package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// productHost answers the product statements of a fake host: the row stays in
// h.row, so the sync's stored ids show up in the reload.
type productHost struct {
	*fakeHost
	row *product
}

func newProductHost(t *testing.T, row product) *productHost {
	t.Helper()
	h := &productHost{fakeHost: newFakeHost(t), row: &row}
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "WITH i AS (INSERT INTO cb_products"):
			return "5", nil
		case strings.HasPrefix(c.sql, "WITH u AS (UPDATE cb_products"):
			return "5", nil
		case strings.Contains(c.sql, "SELECT kind FROM cb_products"):
			return `"` + h.row.Kind + `"`, nil
		case strings.HasPrefix(c.sql, "SELECT (SELECT jsonb_build_object"):
			b, _ := json.Marshal(h.row)
			return string(b), nil
		case strings.HasPrefix(c.sql, "UPDATE cb_products SET stripe_product_id"):
			id := c.args[1].(string)
			h.row.StripeProductID = &id
		case strings.HasPrefix(c.sql, "UPDATE cb_products pr SET stripe_price_id"):
			id, key := c.args[1].(string), c.args[2].(string)
			h.row.StripePriceID, h.row.StripePriceKey = &id, key
		}
		return "null", nil
	}
	return h
}

func (h *productHost) sqlCount(prefix string) int {
	n := 0
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, prefix) {
			n++
		}
	}
	return n
}

const packBody = `{"name":"Sample Pack","kind":"pack","credits":5,"validity_days":90,"price_cents":10000,"applies_to":"all"}`

func samplePack() product {
	return product{ID: 5, Name: "Sample Pack", Kind: "pack", Credits: ip(5), ValidityDays: ip(90), PriceCents: 10000, Currency: "EUR", AppliesTo: "all", Active: true}
}

func TestProductsOwnerOnly(t *testing.T) {
	h := newProductHost(t, samplePack())
	for _, c := range []struct{ method, pattern string }{
		{http.MethodGet, "/admin/products"}, {http.MethodPost, "/admin/products"}, {http.MethodPost, "/admin/products/{id}/archive"},
	} {
		for name, u := range map[string]*sdk.HTTPUser{"editor": asEditor, "viewer": asViewer, "nobody": nil} {
			res, _ := serve(sdk.HTTPRequest{Method: c.method, Path: c.pattern, Pattern: c.pattern, PathValues: map[string]string{"id": "5"}, User: u, Body: packBody})
			if res.Status != http.StatusForbidden {
				t.Errorf("%s %s as %s: %d, want 403", c.method, c.pattern, name, res.Status)
			}
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d database calls for a refused user", len(h.calls))
	}
}

func TestProductCreateSyncs(t *testing.T) {
	h := newProductHost(t, samplePack())
	h.withStripeSettings()
	f := useStripe(t)
	f.answers["POST https://api.stripe.com/v1/products"] = [2]string{"200", `{"id":"prod_1"}`}
	f.answers["POST https://api.stripe.com/v1/prices"] = [2]string{"200", `{"id":"price_1"}`}
	code, out := adminPost(t, "/admin/products", nil, asOwner, packBody)
	if code != http.StatusOK || out["stripe"] != "synced" {
		t.Fatalf("%d %v", code, out)
	}
	if len(f.calls) != 2 {
		t.Fatalf("%d Stripe calls, want 2", len(f.calls))
	}
	pf := f.calls[1].form()
	if pf.Get("unit_amount") != "10000" || pf.Get("currency") != "eur" || pf.Get("product") != "prod_1" || pf.Has("recurring[interval]") {
		t.Errorf("price form %v", pf)
	}
	if f.calls[0].form().Get("name") != "Sample Pack" {
		t.Errorf("product form %v", f.calls[0].form())
	}
	if strings.Contains(h.logsText(), testStripeKey) {
		t.Error("log carries the key")
	}
	body, _ := json.Marshal(out)
	for _, leak := range []string{"prod_1", "price_1", testStripeKey} {
		if strings.Contains(string(body), leak) {
			t.Errorf("answer carries %q", leak)
		}
	}
}

func (h *fakeHost) logsText() string { return strings.Join(h.logs, "\n") }

func TestProductMembershipPriceIsMonthly(t *testing.T) {
	row := product{ID: 5, Name: "Sample Plan", Kind: "membership", PriceCents: 11900, Currency: "EUR", AppliesTo: "all", Active: true}
	h := newProductHost(t, row)
	h.withStripeSettings()
	f := useStripe(t)
	f.answers["POST https://api.stripe.com/v1/products"] = [2]string{"200", `{"id":"prod_1"}`}
	f.answers["POST https://api.stripe.com/v1/prices"] = [2]string{"200", `{"id":"price_1"}`}
	adminPost(t, "/admin/products", nil, asOwner, `{"name":"Sample Plan","kind":"membership","price_cents":11900,"applies_to":"all"}`)
	if len(f.calls) != 2 || f.calls[1].form().Get("recurring[interval]") != "month" {
		t.Fatalf("calls %+v", f.calls)
	}
}

func TestProductSaveStripeDown(t *testing.T) {
	h := newProductHost(t, samplePack())
	h.withStripeSettings()
	f := useStripe(t)
	f.answers["POST https://api.stripe.com/v1/products"] = [2]string{"500", `{"error":"` + testStripeKey + `"}`}
	code, out := adminPost(t, "/admin/products", nil, asOwner, packBody)
	if code != http.StatusOK || out["stripe"] != "pending" {
		t.Fatalf("%d %v", code, out)
	}
	if h.sqlCount("WITH i AS (INSERT INTO cb_products") != 1 {
		t.Error("the row was not saved")
	}
	if strings.Contains(h.logsText(), testStripeKey) {
		t.Error("log carries the key")
	}
}

func TestProductSaveUnconfigured(t *testing.T) {
	h := newProductHost(t, samplePack())
	f := useStripe(t)
	code, out := adminPost(t, "/admin/products", nil, asOwner, packBody)
	if code != http.StatusOK || out["stripe"] != "off" || len(f.calls) != 0 {
		t.Fatalf("%d %v, %d fetches", code, out, len(f.calls))
	}
	_ = h
}

func TestProductSaveUsesTheCurrencySetting(t *testing.T) {
	h := newProductHost(t, samplePack())
	h.settings = `{"currency":"USD"}`
	adminPost(t, "/admin/products", nil, asOwner, packBody)
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "WITH i AS (INSERT") && c.args[7] != "USD" {
			t.Errorf("currency arg %v, want USD", c.args[7])
		}
	}
	if code, _ := adminPost(t, "/admin/products", nil, asOwner, `{"name":"x","kind":"pack","credits":5,"validity_days":9,"price_cents":100,"applies_to":"all","currency":"JPY"}`); code != http.StatusBadRequest {
		t.Errorf("a body with a currency: %d, want 400", code)
	}
}

func TestProductKindImmutable(t *testing.T) {
	newProductHost(t, samplePack())
	code, out := adminPost(t, "/admin/products", nil, asOwner, `{"id":5,"name":"Sample Plan","kind":"membership","price_cents":100,"applies_to":"all"}`)
	if code != http.StatusConflict || out["error"] != "create a new product instead" {
		t.Fatalf("%d %v", code, out)
	}
}

func TestProductRoomRefused(t *testing.T) {
	h := newProductHost(t, samplePack())
	code, out := adminPost(t, "/admin/products", nil, asOwner, `{"name":"x","kind":"drop-in","price_cents":100,"applies_to":"room:2"}`)
	if code != http.StatusBadRequest || out["error"] != "rooms are not supported yet" {
		t.Fatalf("%d %v", code, out)
	}
	if h.sqlCount("WITH i AS") != 0 {
		t.Error("a refused product reached the database")
	}
}

func TestProductArchive(t *testing.T) {
	h := newProductHost(t, samplePack())
	f := useStripe(t)
	code, _ := adminPost(t, "/admin/products/{id}/archive", map[string]string{"id": "5"}, asOwner, "")
	if code != http.StatusOK || h.sqlCount("UPDATE cb_products SET active = false") != 1 || len(f.calls) != 0 {
		t.Errorf("%d, %d updates, %d fetches", code, h.sqlCount("UPDATE cb_products SET active = false"), len(f.calls))
	}
	if code, _ := adminPost(t, "/admin/products/{id}/archive", map[string]string{"id": "0"}, asOwner, ""); code != http.StatusBadRequest {
		t.Errorf("id 0: %d", code)
	}
}

func TestProductsGetHidesStripeIDs(t *testing.T) {
	row := samplePack()
	row.StripeProductID, row.StripePriceID, row.StripePriceKey = sp("prod_9"), sp("price_9"), "10000:EUR:once"
	h := newFakeHost(t)
	h.withStripeSettings()
	b, _ := json.Marshal([]product{row})
	h.answer = func(call) (string, error) { return string(b), nil }
	code, out := adminGet(t, "/admin/products", nil, asOwner, nil)
	if code != http.StatusOK || out["stripe_ready"] != true {
		t.Fatalf("%d %v", code, out)
	}
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), "price_9") || strings.Contains(string(raw), "prod_9") || strings.Contains(string(raw), testStripeKey) {
		t.Errorf("Stripe ids in the list: %s", raw)
	}
	if !strings.Contains(string(raw), `"stripe":"synced"`) || !strings.Contains(string(raw), "5 classes, valid 3 months") {
		t.Errorf("list %s", raw)
	}
}
