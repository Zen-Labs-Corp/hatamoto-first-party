package main

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// checkShape walks the hand-written shape and reports every mismatch of doc:
// "@type" must be equal, "required" keys must exist, a string is a regexp the
// value must match, a list holds the allowed values and an object is a shape
// of a nested object (checked when the key is present).
func checkShape(shape map[string]any, doc map[string]any, path string) []string {
	var errs []string
	if want, ok := shape["@type"].(string); ok && doc["@type"] != want {
		errs = append(errs, fmt.Sprintf("%s@type = %v, want %s", path, doc["@type"], want))
	}
	if req, ok := shape["required"].([]any); ok {
		for _, k := range req {
			if _, ok := doc[k.(string)]; !ok {
				errs = append(errs, path+"lacks "+k.(string))
			}
		}
	}
	for k, rule := range shape {
		v, present := doc[k]
		if !present || k == "@type" || k == "required" || k == "forbidden_top_level" {
			continue
		}
		switch rule := rule.(type) {
		case string:
			if s, _ := v.(string); !regexp.MustCompile(rule).MatchString(s) {
				errs = append(errs, fmt.Sprintf("%s%s = %v does not match %s", path, k, v, rule))
			}
		case []any:
			if !slices.Contains(rule, v) {
				errs = append(errs, fmt.Sprintf("%s%s = %v not allowed", path, k, v))
			}
		case map[string]any:
			sub, ok := v.(map[string]any)
			if !ok {
				errs = append(errs, path+k+" is not an object")
				continue
			}
			errs = append(errs, checkShape(rule, sub, path+k+".")...)
		}
	}
	if forb, ok := shape["forbidden_top_level"].([]any); ok && path == "" {
		for _, k := range forb {
			if _, ok := doc[k.(string)]; ok {
				errs = append(errs, "forbidden top level key "+k.(string))
			}
		}
	}
	return errs
}

func loadShape(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile("testdata/jsonld_listing_shape.json")
	if err != nil {
		t.Fatal(err)
	}
	var shape map[string]any
	if err := json.Unmarshal(raw, &shape); err != nil {
		t.Fatal(err)
	}
	return shape
}

func ldRowJSON(price, status, period, qualifier, lat, lng, precision string) string {
	return `{"price_minor":` + price + `,"currency":"GBP","status":"` + status + `","listed_at":"2026-12-01T10:00:00+00:00",
"latitude":` + lat + `,"longitude":` + lng + `,"precision":"` + precision + `","period":` + period + `,"qualifier":` + qualifier + `}`
}

func enrich(t *testing.T, doc map[string]any) sdk.JSONLDDoc {
	t.Helper()
	in, _ := json.Marshal(sdk.JSONLDDoc{Entity: sdk.EntityRef{ID: "e1", SchemaSlug: "listing"}, BaseURL: "https://example.test", Doc: doc})
	out, err := guest.Handle(sdk.JSONLDEnrich.Export(), in)
	if err != nil {
		t.Fatalf("filter returned an error: %v", err)
	}
	var got sdk.JSONLDDoc
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func ldHost(t *testing.T, row string) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return row, nil }
	return h
}

func TestJSONLDShape(t *testing.T) {
	ldHost(t, ldRowJSON("42500000", "available", "null", "null", "51.50735", "-0.12776", "area"))
	got := enrich(t, map[string]any{"@type": "WebPage", "name": "Seaview", "url": "https://example.test/seaview"})
	if errs := checkShape(loadShape(t), got.Doc, ""); len(errs) != 0 {
		t.Errorf("shape: %v in %v", errs, got.Doc)
	}
	offer := got.Doc["offers"].(map[string]any)
	if offer["price"] != "425000" || offer["priceCurrency"] != "GBP" || offer["availability"] != "https://schema.org/InStock" ||
		offer["url"] != "https://example.test/seaview" || got.Doc["datePosted"] != "2026-12-01T10:00:00+00:00" || got.Doc["name"] != "Seaview" {
		t.Errorf("doc = %v", got.Doc)
	}
	if _, ok := offer["priceSpecification"]; ok {
		t.Error("a sale has no price specification")
	}
}

func TestJSONLDShapeRejects(t *testing.T) {
	bad := map[string]any{"@type": "RealEstateListing", "geo": map[string]any{}, "offers": map[string]any{"@type": "Offer", "price": "1,000", "priceCurrency": "GBP", "availability": "https://schema.org/Nope"}}
	if errs := checkShape(loadShape(t), bad, ""); len(errs) < 3 {
		t.Errorf("the checker found only %v", errs)
	}
}

func TestJSONLDAvailability(t *testing.T) {
	h := ldHost(t, "")
	for status, want := range map[string]string{
		"available": "InStock", "under_offer": "LimitedAvailability", "sold_stc": "LimitedAvailability", "let_agreed": "LimitedAvailability",
		"sold": "SoldOut", "let": "SoldOut", "withdrawn_x": "LimitedAvailability", "reserved": "LimitedAvailability",
	} {
		h.answer = func(call) (string, error) {
			return ldRowJSON("10000000", status, "null", "null", "null", "null", "area"), nil
		}
		offer := enrich(t, map[string]any{}).Doc["offers"].(map[string]any)
		got := strings.TrimPrefix(fmt.Sprint(offer["availability"]), "https://schema.org/")
		if want == "" {
			if _, ok := offer["availability"]; ok {
				t.Errorf("%s: availability %v, want none", status, got)
			}
		} else if got != want {
			t.Errorf("%s: availability %s, want %s", status, got, want)
		}
	}
	h.settings = `{"archived_statuses":"sold,let,completed"}`
	h.answer = func(call) (string, error) {
		return ldRowJSON("10000000", "completed", "null", "null", "null", "null", "area"), nil
	}
	if offer := enrich(t, nil).Doc["offers"].(map[string]any); offer["availability"] != "https://schema.org/SoldOut" {
		t.Errorf("custom archived status: %v", offer)
	}
}

func TestJSONLDGeoPrecision(t *testing.T) {
	h := ldHost(t, "")
	for precision, want := range map[string][2]float64{"area": {51.51, -0.13}, "": {51.51, -0.13}, "weird": {51.51, -0.13}, "exact": {51.50735, -0.12776}} {
		h.answer = func(call) (string, error) {
			return ldRowJSON("10000000", "available", "null", "null", "51.50735", "-0.12776", precision), nil
		}
		got := enrich(t, nil)
		geo := got.Doc["contentLocation"].(map[string]any)["geo"].(map[string]any)
		if geo["latitude"] != want[0] || geo["longitude"] != want[1] || geo["@type"] != "GeoCoordinates" {
			t.Errorf("precision %q: geo = %v, want %v", precision, geo, want)
		}
		if _, ok := got.Doc["geo"]; ok {
			t.Error("geo must sit under contentLocation")
		}
		if raw, _ := json.Marshal(got.Doc); precision != "exact" && (strings.Contains(string(raw), "51.50735") || strings.Contains(string(raw), "0.12776")) {
			t.Errorf("precision %q leaks the stored coordinate: %s", precision, raw)
		}
	}
	h.answer = func(call) (string, error) {
		return ldRowJSON("10000000", "available", "null", "null", "null", "null", "exact"), nil
	}
	if _, ok := enrich(t, nil).Doc["contentLocation"]; ok {
		t.Error("no coordinates, no place")
	}
}

func TestJSONLDPeriodAndQualifier(t *testing.T) {
	h := ldHost(t, ldRowJSON("125050", `available`, `"month"`, "null", "null", "null", "area"))
	offer := enrich(t, nil).Doc["offers"].(map[string]any)
	spec, _ := offer["priceSpecification"].(map[string]any)
	if offer["price"] != "1250.5" || spec["unitCode"] != "MON" || spec["@type"] != "UnitPriceSpecification" || spec["price"] != "1250.5" {
		t.Errorf("offer = %v", offer)
	}
	for period, unit := range map[string]string{"week": "WEE", "year": "ANN"} {
		h.answer = func(call) (string, error) {
			return ldRowJSON("100", "available", `"`+period+`"`, "null", "null", "null", "area"), nil
		}
		spec, _ := enrich(t, nil).Doc["offers"].(map[string]any)["priceSpecification"].(map[string]any)
		if spec["unitCode"] != unit {
			t.Errorf("%s: %v", period, spec)
		}
	}
	h.answer = func(call) (string, error) {
		return ldRowJSON("42500000", "available", "null", `"on_request"`, "null", "null", "area"), nil
	}
	got := enrich(t, nil)
	if _, ok := got.Doc["offers"]; ok || got.Doc["@type"] != "RealEstateListing" {
		t.Errorf("on request: %v", got.Doc)
	}
	h.answer = func(call) (string, error) {
		return `{"price_minor":null,"currency":"GBP","status":"available","listed_at":"2026-12-01T10:00:00+00:00"}`, nil
	}
	if _, ok := enrich(t, nil).Doc["offers"]; ok {
		t.Error("no price, no offers")
	}
}

func TestJSONLDKeepsExisting(t *testing.T) {
	ldHost(t, ldRowJSON("42500000", "available", "null", "null", "51.5", "-0.1", "area"))
	own := map[string]any{"@type": "Offer-made-by-theme"}
	in := map[string]any{"@type": "ItemPage", "offers": own, "datePosted": "2020-01-01", "contentLocation": "Brighton"}
	got := enrich(t, in)
	if got.Doc["offers"].(map[string]any)["@type"] != "Offer-made-by-theme" || got.Doc["datePosted"] != "2020-01-01" || got.Doc["contentLocation"] != "Brighton" {
		t.Errorf("doc = %v", got.Doc)
	}
	if _, ok := in["@type"]; !ok || in["@type"] != "ItemPage" || len(in) != 4 {
		t.Errorf("the input changed: %v", in)
	}
}

func TestJSONLDLeavesDocAlone(t *testing.T) {
	h := ldHost(t, ldRowJSON("42500000", "available", "null", "null", "null", "null", "area"))
	// A specific type keeps its @type and gains offers.
	if got := enrich(t, map[string]any{"@type": "Product"}); got.Doc["@type"] != "Product" || got.Doc["offers"] == nil || len(got.Doc) != 2 {
		t.Errorf("product: %v", got.Doc)
	}
	// A schema that is not indexed makes no db call.
	before := len(h.dbCalls())
	in, _ := json.Marshal(sdk.JSONLDDoc{Entity: sdk.EntityRef{ID: "p1", SchemaSlug: "page"}, Doc: map[string]any{"@type": "WebPage"}})
	out, err := guest.Handle(sdk.JSONLDEnrich.Export(), in)
	var got sdk.JSONLDDoc
	if err != nil || json.Unmarshal(out, &got) != nil || got.Doc["@type"] != "WebPage" || len(got.Doc) != 1 || len(h.dbCalls()) != before {
		t.Errorf("foreign schema: %v %v calls %d", got.Doc, err, len(h.dbCalls())-before)
	}
	for name, answer := range map[string]func(call) (string, error){
		"missing row": func(call) (string, error) { return "null", nil },
		"junk":        func(call) (string, error) { return `"junk"`, nil },
		"error": func(call) (string, error) {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		},
	} {
		h.answer = answer
		if got := enrich(t, map[string]any{"@type": "WebPage"}); got.Doc["@type"] != "WebPage" || len(got.Doc) != 1 {
			t.Errorf("%s: %v", name, got.Doc)
		}
	}
}

func TestJSONLDHiddenRowQuery(t *testing.T) {
	h := ldHost(t, ldRowJSON("42500000", "available", "null", "null", "null", "null", "area"))
	enrich(t, nil)
	calls := h.dbCalls()
	if len(calls) != 1 || !strings.Contains(calls[0].sql, "NOT (") || !hasArg(calls[0].args, `["withdrawn"]`) || !hasArg(calls[0].args, "e1") {
		t.Fatalf("calls = %+v", calls)
	}
	assertGuardWords(t, calls[0].sql)
}

func TestDecimalPrice(t *testing.T) {
	for minor, want := range map[int64]string{42500000: "425000", 125050: "1250.5", 125005: "1250.05", 99: "0.99", 0: "0"} {
		if got := decimalPrice(minor); got != want {
			t.Errorf("%d = %q, want %q", minor, got, want)
		}
	}
}

func TestJSONLDSettingsFailureLeavesDoc(t *testing.T) {
	h := ldHost(t, ldRowJSON("42500000", "available", "null", "null", "null", "null", "area"))
	h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	if got := enrich(t, map[string]any{"@type": "WebPage"}); got.Doc["@type"] != "WebPage" || len(got.Doc) != 1 {
		t.Errorf("doc = %v", got.Doc)
	}
	if n := len(h.dbCalls()); n != 0 {
		t.Errorf("%d db calls without settings", n)
	}
}

// reviewsRow adds a reviews array of n rows, newest first, to an index row.
func reviewsRow(row string, n int) string {
	items := make([]string, n)
	for i := range items {
		items[i] = fmt.Sprintf(`{"id":%d,"p":"x","stars":%d,"public_name":"Reviewer %d","body":"Text %d","d":"2026-12-%02d"}`, n-i, 5-i%5, i, i, 20-i)
	}
	return strings.Replace(row, "{", `{"reviews":[`+strings.Join(items, ",")+`],`, 1)
}

func TestJSONLDReviewItems(t *testing.T) {
	// A typed entry, a specific type and the listing path all carry the items.
	for name, c := range map[string]struct {
		row string
		doc map[string]any
	}{
		"listing path":  {ldRowJSON("42500000", "available", "null", "null", "51.5", "-0.12", "area"), map[string]any{"@type": "WebPage"}},
		"specific type": {ldRowJSON("42500000", "available", "null", "null", "51.5", "-0.12", "area"), map[string]any{"@type": "Product"}},
		"typed entry":   {placeRow(`{"type":"Service"}`, "4.5", "7"), map[string]any{"@type": "WebPage"}},
	} {
		ldHost(t, reviewsRow(c.row, 5))
		got := enrich(t, c.doc)
		items, _ := got.Doc["review"].([]any)
		if len(items) != 5 {
			t.Fatalf("%s: %d review items in %v", name, len(items), got.Doc)
		}
		first := items[0].(map[string]any)
		author := first["author"].(map[string]any)
		rating := first["reviewRating"].(map[string]any)
		if first["@type"] != "Review" || author["@type"] != "Person" || author["name"] != "Reviewer 0" || rating["ratingValue"] != float64(5) ||
			rating["bestRating"] != float64(5) || rating["worstRating"] != float64(1) || first["datePublished"] != "2026-12-20" || first["reviewBody"] != "Text 0" {
			t.Errorf("%s: first = %v", name, first)
		}
		if raw, _ := json.Marshal(got.Doc); strings.Contains(string(raw), "@example") || strings.Contains(string(raw), `"email"`) {
			t.Errorf("%s: address in %s", name, raw)
		}
	}
}

func TestJSONLDReviewItemsCappedAndAdditive(t *testing.T) {
	ldHost(t, reviewsRow(ldRowJSON("42500000", "available", "null", "null", "51.5", "-0.12", "area"), 8))
	got := enrich(t, map[string]any{"@type": "Product"})
	if items, _ := got.Doc["review"].([]any); len(items) != maxLDReviews {
		t.Errorf("%d items, cap %d", len(items), maxLDReviews)
	}
	ldHost(t, reviewsRow(ldRowJSON("42500000", "available", "null", "null", "51.5", "-0.12", "area"), 3))
	if got := enrich(t, map[string]any{"@type": "Product", "review": "mine"}); got.Doc["review"] != "mine" {
		t.Error("own review replaced")
	}
	ldHost(t, ldRowJSON("42500000", "available", "null", "null", "51.5", "-0.12", "area"))
	if _, ok := enrich(t, map[string]any{"@type": "Product"}).Doc["review"]; ok {
		t.Error("review without rows")
	}
}

func TestJSONLDReviewQueryReadsPublishedOnly(t *testing.T) {
	h := ldHost(t, ldRowJSON("1", "available", "null", "null", "51.5", "-0.12", "area"))
	enrich(t, map[string]any{})
	sql := h.dbCalls()[0].sql
	assertGuardWords(t, sql)
	for _, want := range []string{"FROM lst_reviews", "status = 'published'", "ORDER BY published_at DESC, id DESC LIMIT 5"} {
		if !strings.Contains(sql, want) {
			t.Errorf("SQL lacks %q", want)
		}
	}
	for _, bad := range []string{"email", "manage_hash", "confirm_hash"} {
		if strings.Contains(sql, bad) {
			t.Errorf("SQL reads %q", bad)
		}
	}
}

func TestPGJSONLDReviewItems(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, status, name, path) VALUES ('e1', 'listing', 'published', 'Cedar Hall', '/a')`)
	for i := 1; i <= 6; i++ {
		pgFuncReview(t, e, "e1", fmt.Sprintf("p%d@example.com", i), "published", fmt.Sprintf("Published %d", i), 1+i%5, i)
	}
	pgFuncReview(t, e, "e1", "held@example.com", "held", "Held text", 5, 0)
	got := enrich(t, map[string]any{"@type": "Product"})
	items, _ := got.Doc["review"].([]any)
	if len(items) != 5 {
		t.Fatalf("%d items: %v", len(items), got.Doc)
	}
	for i, it := range items {
		if body := it.(map[string]any)["reviewBody"]; body != fmt.Sprintf("Published %d", i+1) {
			t.Errorf("item %d = %v, newest first expected", i, body)
		}
	}
	if raw, _ := json.Marshal(got.Doc); strings.Contains(string(raw), "Held text") || strings.Contains(string(raw), "@example") {
		t.Errorf("held review or address in %s", raw)
	}
}
