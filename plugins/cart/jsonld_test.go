package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const jsonldBase = "https://example.test"

func jsonldProduct(extra string) string {
	return `{"id":"p1","schema_slug":"product","name":"Tee","status":"published","path":"/products/tee",
	 "url":"https://example.test/products/tee","terms":[{"kind":"category","slug":"tops","name":"Tops"}],
	 "attributes":{"price":14,"sku":"TEE-1","gtin":"12345678","brand":"Acme","summary":"Soft cotton.",
	 "gallery":["/media/tee.jpg"]` + extra + `}}`
}

const jsonldZones = `[{"id":1,"name":"Home","countries":["GB","IE"],"rates":[
 {"key":"std","name":"Standard","amount":395,"days_min":2,"days_max":4},
 {"key":"free","name":"Free","amount":500,"free_over":1000}]}]`

// jsonldHost serves a product, its stock cell and the zones.
func jsonldHost(t *testing.T, product, settings, stock string) *fakeHost {
	h := hostWithProduct(t, product)
	h.settings = settings
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlStockMany:
			return stock, nil
		case sqlZones:
			return jsonldZones, nil
		}
		t.Errorf("unexpected statement %.60q", c.sql)
		return "null", nil
	}
	return h
}

func jsonldDoc() sdk.JSONLDDoc {
	return sdk.JSONLDDoc{
		Entity:  sdk.EntityRef{ID: "p1", SchemaSlug: "product", Status: "published"},
		BaseURL: jsonldBase,
		Doc:     map[string]any{"@context": "https://schema.org", "@type": "WebPage", "name": "Tee page", "url": jsonldBase + "/products/tee"},
	}
}

func enrichJSON(t *testing.T, d sdk.JSONLDDoc) string {
	t.Helper()
	out, err := enrichProduct(d)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.MarshalIndent(out.Doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(b) + "\n"
}

func TestJSONLDOfferGolden(t *testing.T) {
	jsonldHost(t, jsonldProduct(`,"specs":[{"label":"Fabric <b>","value":"100% \"organic\" cotton"},{"label":"Fit","value":"Relaxed"}]`),
		`{"shop_country":"DE","return_days":30}`, `{"p1":{"":9}}`)
	goldenFile(t, "cart_jsonld_offer.json", enrichJSON(t, jsonldDoc()))
}

func TestJSONLDAggregateGolden(t *testing.T) {
	jsonldHost(t, jsonldProduct(`,"specs":[{"label":"Fabric","value":"Cotton"}],"variants":[
	 {"key":"s","label":"Small","gtin":"4006381333931"},{"key":"m","label":"Medium","price":16,"sku":"TEE-M"},
	 {"key":"l","label":"Large","price":18}]`),
		`{}`, `{"p1":{"s":5,"m":0,"l":1}}`)
	goldenFile(t, "cart_jsonld_aggregate.json", enrichJSON(t, jsonldDoc()))
}

func TestJSONLDNoSpecsGolden(t *testing.T) {
	jsonldHost(t, jsonldProduct(""), `{"return_days":0}`, `{"p1":{"":0}}`)
	got := enrichJSON(t, jsonldDoc())
	if strings.Contains(got, "additionalProperty") {
		t.Error("additionalProperty without specs")
	}
	goldenFile(t, "cart_jsonld_nospecs.json", got)
}

func TestJSONLDSpecsCap(t *testing.T) {
	var rows []string
	for i := 0; i < 21; i++ {
		rows = append(rows, `{"label":"L`+string(rune('a'+i))+`","value":"v"}`)
	}
	jsonldHost(t, jsonldProduct(`,"specs":[`+strings.Join(rows, ",")+`]`), `{}`, `{"p1":{"":9}}`)
	out, _ := enrichProduct(jsonldDoc())
	if n := len(out.Doc["additionalProperty"].([]any)); n != 20 {
		t.Errorf("additionalProperty = %d rows", n)
	}
}

func TestJSONLDKeepsExistingKeysReplacesOwned(t *testing.T) {
	jsonldHost(t, jsonldProduct(""), `{}`, `{"p1":{"":9}}`)
	d := jsonldDoc()
	d.Doc["description"] = "Page text"
	out, _ := enrichProduct(d)
	if out.Doc["description"] != "Soft cotton." || out.Doc["name"] != "Tee page" || out.Doc["@type"] != "Product" {
		t.Errorf("doc = %v", out.Doc)
	}
	if d.Doc["@type"] != "WebPage" {
		t.Error("the input document was changed")
	}
}

func coreOffer() map[string]any {
	return map[string]any{"@type": "Offer", "price": 14.0, "priceCurrency": "AUD"}
}

func TestJSONLDReplacesCoreOffer(t *testing.T) {
	jsonldHost(t, jsonldProduct(""), `{}`, `{"p1":{"":9}}`)
	d := jsonldDoc()
	d.Doc["offers"] = coreOffer()
	out, _ := enrichProduct(d)
	offers, _ := out.Doc["offers"].(map[string]any)
	if offers["@type"] != "Offer" || offers["priceCurrency"] != "GBP" || !strings.HasSuffix(offers["availability"].(string), "InStock") {
		t.Errorf("offers = %v", offers)
	}
	if d.Doc["offers"].(map[string]any)["priceCurrency"] != "AUD" {
		t.Error("the input document was changed")
	}
}

func TestJSONLDReplacesCoreOfferAggregate(t *testing.T) {
	jsonldHost(t, jsonldProduct(`,"variants":[{"key":"s","label":"Small"},{"key":"m","label":"Medium","price":16}]`),
		`{}`, `{"p1":{"s":5,"m":1}}`)
	d := jsonldDoc()
	d.Doc["offers"] = coreOffer()
	out, _ := enrichProduct(d)
	offers, _ := out.Doc["offers"].(map[string]any)
	if offers["@type"] != "AggregateOffer" || offers["priceCurrency"] != "GBP" {
		t.Errorf("offers = %v", offers)
	}
}

func TestJSONLDHTMLSummaryDescription(t *testing.T) {
	jsonldHost(t, strings.Replace(jsonldProduct(""), `"summary":"Soft cotton."`, `"summary":"<p>Soft &amp; warm</p>"`, 1), `{}`, `{"p1":{"":9}}`)
	out, _ := enrichProduct(jsonldDoc())
	if out.Doc["description"] != "Soft & warm" {
		t.Errorf("description = %v", out.Doc["description"])
	}
}

func TestJSONLDStockFailureDropsCoreOffer(t *testing.T) {
	h := jsonldHost(t, jsonldProduct(""), `{}`, `{}`)
	h.answer = func(c call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	d := jsonldDoc()
	d.Doc["offers"] = coreOffer()
	out, _ := enrichProduct(d)
	if _, has := out.Doc["offers"]; has || out.Doc["@type"] != "Product" {
		t.Errorf("doc = %v", out.Doc)
	}
}

func TestJSONLDDraftUnchanged(t *testing.T) {
	jsonldHost(t, strings.Replace(jsonldProduct(""), `"published"`, `"draft"`, 1), `{}`, `{}`)
	out, _ := enrichProduct(jsonldDoc())
	if out.Doc["@type"] != "WebPage" || out.Doc["offers"] != nil {
		t.Errorf("draft enriched: %v", out.Doc)
	}
}

func TestJSONLDNonProductNoHostCall(t *testing.T) {
	h := newFakeHost(t)
	d := jsonldDoc()
	d.Entity.SchemaSlug = "page"
	out, err := enrichProduct(d)
	if err != nil || out.Doc["@type"] != "WebPage" || h.entityCalls != 0 || len(h.calls) != 0 {
		t.Errorf("err %v doc %v calls %d/%d", err, out.Doc, h.entityCalls, len(h.calls))
	}
	d = jsonldDoc()
	d.Entity.Status = "draft"
	enrichProduct(d)
	d.Entity.Status, d.Entity.ID = "published", "../x"
	enrichProduct(d)
	if h.entityCalls != 0 {
		t.Error("a draft or malformed id reached the host")
	}
}

func TestJSONLDHostFailureUnchanged(t *testing.T) {
	h := newFakeHost(t) // entities.get unavailable
	out, err := enrichProduct(jsonldDoc())
	if err != nil || out.Doc["@type"] != "WebPage" {
		t.Errorf("entities failure: %v %v", err, out.Doc)
	}
	h = jsonldHost(t, jsonldProduct(""), `{}`, `{}`)
	callHostFail := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnSettingsGet {
			return &sdk.HostError{Code: sdk.ErrUnavailable}
		}
		return callHostFail(fn, args, out)
	}
	out, err = enrichProduct(jsonldDoc())
	if err != nil || out.Doc["@type"] != "WebPage" {
		t.Errorf("settings failure: %v %v", err, out.Doc)
	}
	_ = h
	// A panic inside the hook is contained.
	callHost = func(string, any, any) error { panic("boom") }
	if out, err = enrichProduct(jsonldDoc()); err != nil || out.Doc["@type"] != "WebPage" {
		t.Errorf("panic: %v %v", err, out.Doc)
	}
}

func TestJSONLDStockFailureNoOffers(t *testing.T) {
	h := jsonldHost(t, jsonldProduct(""), `{}`, `{}`)
	h.answer = func(c call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	out, _ := enrichProduct(jsonldDoc())
	if _, has := out.Doc["offers"]; has || out.Doc["@type"] != "Product" || out.Doc["sku"] != "TEE-1" {
		t.Errorf("doc = %v", out.Doc)
	}
}

func TestJSONLDPickupOnlyNoShipping(t *testing.T) {
	jsonldHost(t, jsonldProduct(`,"pickup_only":true`), `{}`, `{"p1":{"":9}}`)
	out, _ := enrichProduct(jsonldDoc())
	offers := out.Doc["offers"].(map[string]any)
	if _, has := offers["shippingDetails"]; has {
		t.Error("shippingDetails on a collection-only product")
	}
	if offers["hasMerchantReturnPolicy"] == nil {
		t.Error("no return policy")
	}
}

func TestJSONLDNoOrderData(t *testing.T) {
	h := jsonldHost(t, jsonldProduct(""), `{}`, `{"p1":{"":9}}`)
	enrichProduct(jsonldDoc())
	if len(h.calls) == 0 {
		t.Fatal("no db call")
	}
	for _, c := range h.calls {
		if c.sql != sqlStockMany && c.sql != sqlZones {
			t.Errorf("unexpected statement %.60q", c.sql)
		}
	}
}

func TestJSONLDReadFailureDropsCoreOffer(t *testing.T) {
	for name, fail := range map[string]func(){
		"settings": func() {
			h := jsonldHost(t, jsonldProduct(""), `{}`, `{}`)
			_ = h
			real := callHost
			callHost = func(fn string, args, out any) error {
				if fn == sdk.FnSettingsGet {
					return &sdk.HostError{Code: sdk.ErrUnavailable}
				}
				return real(fn, args, out)
			}
		},
		"product": func() { newFakeHost(t) }, // entities.get unavailable
	} {
		t.Run(name, func(t *testing.T) {
			saved := callHost
			defer func() { callHost = saved }()
			fail()
			d := jsonldDoc()
			d.Doc["offers"] = coreOffer()
			out, err := enrichProduct(d)
			if err != nil {
				t.Fatal(err)
			}
			if _, has := out.Doc["offers"]; has || out.Doc["@type"] != "WebPage" {
				t.Errorf("doc = %v", out.Doc)
			}
			if _, has := d.Doc["offers"]; !has {
				t.Error("the input document was changed")
			}
		})
	}
}

func TestJSONLDShippingUsesLowestVariantAndSkipsLocal(t *testing.T) {
	h := jsonldHost(t, jsonldProduct(`,"weight_g":900,"variants":[
	 {"key":"s","label":"Small","price":16},{"key":"l","label":"Light","price":12,"weight_g":500}]`), `{}`, `{"p1":{"s":5,"l":1}}`)
	h.answer = func(c call) (string, error) {
		if c.sql == sqlZones {
			return `[{"id":1,"name":"Home","countries":["GB"],"rates":[
 {"key":"w","name":"By weight","kind":"weight","bands":[{"from":0,"to":600,"price":300},{"from":600,"to":0,"price":900}]},
 {"key":"v","name":"By value","kind":"value","bands":[{"from":0,"to":1500,"price":250},{"from":1500,"to":0,"price":0}]},
 {"key":"loc","name":"Local","amount":100,"postcodes":["LS1"]},
 {"key":"min","name":"Minimum","amount":100,"min_order":2000},
 {"key":"ok","name":"Reachable","amount":400,"min_order":1200}]}]`, nil
		}
		return `{"p1":{"s":5,"l":1}}`, nil
	}
	out, err := enrichProduct(jsonldDoc())
	if err != nil {
		t.Fatal(err)
	}
	details, _ := out.Doc["offers"].(map[string]any)["shippingDetails"].([]any)
	var got []string
	for _, d := range details {
		got = append(got, d.(map[string]any)["shippingRate"].(map[string]any)["value"].(string))
	}
	if strings.Join(got, ",") != "3.00,2.50,4.00" {
		t.Errorf("shipping rates = %v, want 3.00 (weight 500g), 2.50 (value 12.00), 4.00; local and 20.00 minimum skipped", got)
	}
}

// A table product: prices, barcodes and compare-at from the variant table, a
// continue variant at zero stock is a pre-order.
func TestJSONLDVariantsGolden(t *testing.T) {
	h := jsonldHost(t, jsonldProduct(""), `{}`, `{"p1":{"s-red":0,"m-red":3,"l-red":0}}`)
	h.variants = func(call) (string, error) {
		return `{"options":[{"name":"Size","values":["S","M","L"]},{"name":"Colour","values":["Red"]}],"variants":[
 {"key":"s-red","option1":"S","option2":"Red","price":1900,"compare_at":2400,"barcode":"4006381333931","sku":"TEE-S","oversell":"continue","position":1},
 {"key":"m-red","option1":"M","option2":"Red","price":1900,"barcode":"bad","position":2},
 {"key":"l-red","option1":"L","option2":"Red","price":2100,"position":3}]}`, nil
	}
	got := enrichJSON(t, jsonldDoc())
	for _, bad := range []string{"cost", "compare"} {
		if strings.Contains(got, bad) {
			t.Errorf("document has %q", bad)
		}
	}
	if n := strings.Count(got, `"priceValidUntil": "2027-12-31"`); n != 1 {
		t.Errorf("%d priceValidUntil, want 1 (only the offer with a compare-at price)", n)
	}
	goldenFile(t, "cart_jsonld_variants.json", got)
}
