package main

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

const placeHours = `[{"days":["Monday","Tuesday"],"opens":"09:00","closes":"17:30"},{"days":["Saturday"],"opens":"10:00","closes":"24:00"}]`

// placeRow is an index row with ld and rating fields on top of ldRowJSON.
func placeRow(ld, avg, count string) string {
	return strings.Replace(ldRowJSON("null", "open", "null", "null", "51.5", "-0.12", "exact"), "{",
		`{"ld":`+ld+`,"rating_avg":`+avg+`,"rating_count":`+count+`,`, 1)
}

func loadPlaceShape(t *testing.T) map[string]any {
	t.Helper()
	var shape map[string]any
	raw, err := os.ReadFile("testdata/jsonld_place_shape.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &shape); err != nil {
		t.Fatal(err)
	}
	return shape
}

// checkPlace checks a typed document against the place shape: the list of
// hours is checked item by item, the rest by checkShape.
func checkPlace(t *testing.T, doc map[string]any) []string {
	t.Helper()
	shape := loadPlaceShape(t)
	pattern, _ := shape["type_pattern"].(string)
	var errs []string
	if typ, _ := doc["@type"].(string); !regexp.MustCompile(pattern).MatchString(typ) {
		errs = append(errs, "@type "+typ)
	}
	hoursShape, _ := shape["openingHoursSpecification"].(map[string]any)
	items, _ := doc["openingHoursSpecification"].([]any)
	if len(items) == 0 {
		errs = append(errs, "no hours")
	}
	for _, it := range items {
		m, _ := it.(map[string]any)
		errs = append(errs, checkShape(hoursShape, m, "hours.")...)
	}
	rest := map[string]any{}
	for k, v := range doc {
		if k != "openingHoursSpecification" {
			rest[k] = v
		}
	}
	delete(shape, "openingHoursSpecification")
	delete(shape, "type_pattern")
	shape["required"] = []any{"name", "aggregateRating"}
	return append(errs, checkShape(shape, rest, "")...)
}

func TestJSONLDPlaceType(t *testing.T) {
	ldHost(t, placeRow(`{"type":"Restaurant","hours":`+placeHours+`}`, "4.26", "21"))
	got := enrich(t, map[string]any{"@type": "WebPage", "name": "Harbour Cafe", "url": "https://example.test/c"})
	if errs := checkPlace(t, got.Doc); len(errs) != 0 {
		t.Errorf("shape: %v in %v", errs, got.Doc)
	}
	if got.Doc["@type"] != "Restaurant" {
		t.Errorf("type = %v", got.Doc["@type"])
	}
	rating := got.Doc["aggregateRating"].(map[string]any)
	if rating["ratingValue"] != 4.3 || rating["reviewCount"] != float64(21) {
		t.Errorf("rating = %v", rating)
	}
	if _, ok := got.Doc["offers"]; ok {
		t.Error("an unpriced entry has no offer")
	}
	hours := got.Doc["openingHoursSpecification"].([]any)
	if len(hours) != 2 || hours[1].(map[string]any)["closes"] != "24:00" {
		t.Errorf("hours = %v", hours)
	}
}

func TestJSONLDPlaceTypePricedHasOffer(t *testing.T) {
	row := strings.Replace(placeRow(`{"type":"Product"}`, "null", "0"), `"price_minor":null`, `"price_minor":1250`, 1)
	ldHost(t, row)
	got := enrich(t, map[string]any{"name": "x"})
	if got.Doc["@type"] != "Product" || got.Doc["offers"] == nil {
		t.Errorf("doc = %v", got.Doc)
	}
}

func TestJSONLDLDWithoutTypeKeepsListingPath(t *testing.T) {
	ldHost(t, placeRow(`{"hours":`+placeHours+`}`, "null", "0"))
	got := enrich(t, map[string]any{"@type": "WebPage"})
	if got.Doc["@type"] != "RealEstateListing" || got.Doc["datePosted"] == nil || got.Doc["contentLocation"] == nil {
		t.Errorf("doc = %v", got.Doc)
	}
	if got.Doc["openingHoursSpecification"] == nil {
		t.Error("hours missing on the listing path")
	}
	if _, ok := got.Doc["aggregateRating"]; ok {
		t.Error("rating without reviews")
	}
}

func TestJSONLDNoRatingWithoutReviews(t *testing.T) {
	for _, row := range []string{
		placeRow(`{"type":"Restaurant"}`, "null", "0"),
		placeRow(`{"type":"Restaurant"}`, "4.5", "0"),
		placeRow(`{"type":"Restaurant"}`, "null", "3"),
	} {
		ldHost(t, row)
		if _, ok := enrich(t, map[string]any{}).Doc["aggregateRating"]; ok {
			t.Errorf("rating added for %s", row)
		}
	}
}

func TestJSONLDFeaturedDoesNotChangeDoc(t *testing.T) {
	ld := `{"type":"Restaurant","hours":` + placeHours + `}`
	var docs [2]string
	for i, featured := range []string{"false", "true"} {
		ldHost(t, strings.Replace(placeRow(ld, "4.5", "2"), "{", `{"featured":`+featured+`,`, 1))
		b, _ := json.Marshal(enrich(t, map[string]any{"name": "x"}).Doc)
		docs[i] = string(b)
	}
	if docs[0] != docs[1] {
		t.Errorf("featured changed the document:\n%s\n%s", docs[0], docs[1])
	}
}

func TestJSONLDSpecificTypeGainsHoursAndRating(t *testing.T) {
	ldHost(t, placeRow(`{"type":"Restaurant","hours":`+placeHours+`}`, "4.5", "2"))
	got := enrich(t, map[string]any{"@type": "Product", "name": "x", "aggregateRating": "mine"})
	if got.Doc["@type"] != "Product" || got.Doc["openingHoursSpecification"] == nil {
		t.Errorf("doc = %v", got.Doc)
	}
	if got.Doc["aggregateRating"] != "mine" {
		t.Error("own aggregateRating replaced")
	}
}

func TestJSONLDNoReviewItems(t *testing.T) {
	ldHost(t, placeRow(`{"type":"Restaurant"}`, "4.5", "50"))
	if _, ok := enrich(t, map[string]any{}).Doc["review"]; ok {
		t.Error("review items without review data")
	}
	if maxLDReviews != 5 {
		t.Error("review cap")
	}
}
