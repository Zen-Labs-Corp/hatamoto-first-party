package main

import (
	"math"
	"slices"
	"strconv"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.JSONLDEnrich, enrichListing) }

// genericLD are the @types of an entry document that may become a RealEstateListing.
var genericLD = map[string]bool{"": true, "Thing": true, "WebPage": true, "ItemPage": true, "CreativeWork": true, "Article": true}

// ldRow is the part of an index row the structured data reads.
type ldRow struct {
	PriceMinor  *int64     `json:"price_minor"`
	Currency    string     `json:"currency"`
	Status      string     `json:"status"`
	ListedAt    string     `json:"listed_at"`
	Latitude    *float64   `json:"latitude"`
	Longitude   *float64   `json:"longitude"`
	Precision   string     `json:"precision"`
	Period      any        `json:"period"`
	Qualifier   any        `json:"qualifier"`
	LD          *entryLD   `json:"ld"` // schema type and opening hours kept at index time
	RatingAvg   *float64   `json:"rating_avg"`
	RatingCount int        `json:"rating_count"`
	Reviews     []ldReview `json:"reviews"`
	// Facets are the attributes of the entry, read by a type profile.
	Facets map[string]any `json:"facets"`
}

// ldReview is one published review of the entry: the public name, the stars,
// the text and the day it went live. Never an address.
type ldReview struct {
	Stars int    `json:"stars"`
	Name  string `json:"public_name"`
	Body  string `json:"body"`
	Date  string `json:"d"`
}

// maxLDReviews is the most review items a document may carry: the newest
// published reviews of the entry, which the review block always shows too.
const maxLDReviews = 5

// enrichListing makes the document of an indexed entry a RealEstateListing
// (a document with a specific @type keeps it and only gains the Offer)
// with an Offer, the posting date and, below the area precision rule, a
// place. Only keys the document does not have are added, the input is never
// changed, and any problem (a schema that is not indexed, a missing or hidden
// row, a host error) returns the document as it came.
func enrichListing(d sdk.JSONLDDoc) (out sdk.JSONLDDoc, err error) {
	defer func() {
		if recover() != nil {
			out, err = d, nil
		}
	}()
	s, ok := readSettings()
	if !ok || !s.accepts(d.Entity.SchemaSlug) || !entryIDRe.MatchString(d.Entity.ID) {
		return d, nil
	}
	specific := false
	profile, hasProfile := ldProfile{}, false
	switch t := d.Doc["@type"].(type) {
	case string:
		profile, hasProfile = ldProfiles[t]
		specific = !genericLD[t] && t != "RealEstateListing"
	case nil:
	default:
		specific = true // a list or object @type is kept as is
	}
	var a argList
	sql := `SELECT jsonb_build_object('price_minor', price_minor, 'currency', currency, 'status', status, 'listed_at', listed_at,
 'latitude', latitude, 'longitude', longitude, 'precision', location_precision,
 'period', facets -> ` + a.add(s.attr("price_period_attr")) + `::text, 'qualifier', facets -> ` + a.add(s.attr("price_qualifier_attr")) + `::text,
 'ld', ld, 'rating_avg', rating_avg, 'rating_count', rating_count, 'facets', facets,
 'reviews', (SELECT COALESCE(jsonb_agg(x ORDER BY x.p DESC, x.id DESC), '[]'::jsonb) FROM (SELECT id, published_at AS p, stars, public_name, body, to_char(published_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') AS d
  FROM lst_reviews WHERE entity_id = ` + a.add(d.Entity.ID) + `::text AND status = 'published' ORDER BY published_at DESC, id DESC LIMIT ` + strconv.Itoa(maxLDReviews) + `) x))
 FROM lst_entries WHERE entity_id = ` + a.add(d.Entity.ID) + `::text AND published`
	if !hasProfile { // a profile reads a hidden entry too: its page is served, and the ended rule needs the row
		sql += ` AND ` + statusCond(s.HiddenStatuses, true).Build(&a)
	}
	var r ldRow
	if dbJSON(sql, &r, a.args...) != nil || r.ListedAt == "" {
		return d, nil // listed_at is never null: an empty row is no row
	}
	doc := make(map[string]any, len(d.Doc)+4)
	for k, v := range d.Doc {
		doc[k] = v
	}
	add := func(key string, v any) {
		if _, exists := doc[key]; !exists {
			doc[key] = v
		}
	}
	if hasProfile {
		d.Doc = profileDoc(profile, r, doc, s, d.BaseURL)
		return d, nil
	}
	extras := func() {
		if r.LD != nil && len(r.LD.Hours) > 0 {
			add("openingHoursSpecification", hoursLD(r.LD.Hours))
		}
		if r.RatingCount >= 1 && r.RatingAvg != nil {
			add("aggregateRating", map[string]any{"@type": "AggregateRating", "ratingValue": ratingValue(*r.RatingAvg),
				"reviewCount": r.RatingCount, "bestRating": 5, "worstRating": 1})
		}
		if len(r.Reviews) > 0 {
			items := make([]any, 0, min(len(r.Reviews), maxLDReviews))
			for _, v := range r.Reviews[:min(len(r.Reviews), maxLDReviews)] {
				items = append(items, map[string]any{"@type": "Review", "author": map[string]any{"@type": "Person", "name": v.Name},
					"reviewRating":  map[string]any{"@type": "Rating", "ratingValue": v.Stars, "bestRating": 5, "worstRating": 1},
					"datePublished": v.Date, "reviewBody": v.Body})
			}
			add("review", items)
		}
	}
	if specific {
		if offer := offerFor(r, doc, s); offer != nil {
			add("offers", offer)
		}
		extras()
		d.Doc = doc
		return d, nil
	}
	if r.LD != nil && r.LD.Type != "" {
		// A typed entry is that type, not a property listing: no posting date
		// and no place; an Offer only when it has a price.
		doc["@type"] = r.LD.Type
		if offer := offerFor(r, doc, s); offer != nil {
			add("offers", offer)
		}
		extras()
		d.Doc = doc
		return d, nil
	}
	doc["@type"] = "RealEstateListing"
	if r.ListedAt != "" {
		add("datePosted", r.ListedAt)
	}
	if offer := offerFor(r, doc, s); offer != nil {
		add("offers", offer)
	}
	if r.Latitude != nil && r.Longitude != nil {
		lat, lng := *r.Latitude, *r.Longitude
		if r.Precision != "exact" {
			lat, lng = math.Round(lat*100)/100, math.Round(lng*100)/100
		}
		add("contentLocation", map[string]any{"@type": "Place",
			"geo": map[string]any{"@type": "GeoCoordinates", "latitude": lat, "longitude": lng}})
	}
	extras()
	d.Doc = doc
	return d, nil
}

// hoursLD is the openingHoursSpecification list of the stored hours rows.
func hoursLD(rows []hoursRow) []any {
	out := make([]any, 0, len(rows))
	for _, h := range rows {
		days := make([]any, 0, len(h.Days))
		for _, d := range h.Days {
			days = append(days, d)
		}
		out = append(out, map[string]any{"@type": "OpeningHoursSpecification", "dayOfWeek": days, "opens": h.Opens, "closes": h.Closes})
	}
	return out
}

// offerFor is the Offer of a row, nil without a price or for a price on request.
func offerFor(r ldRow, doc map[string]any, s settings) map[string]any {
	if r.PriceMinor == nil || attrText(r.Qualifier) == "on_request" {
		return nil
	}
	price := decimalPrice(*r.PriceMinor)
	offer := map[string]any{"@type": "Offer", "price": price, "priceCurrency": r.Currency}
	if av := availability(r.Status, s); av != "" {
		offer["availability"] = "https://schema.org/" + av
	}
	if u, _ := doc["url"].(string); u != "" {
		offer["url"] = u
	}
	if unit := map[string]string{"week": "WEE", "month": "MON", "year": "ANN"}[attrText(r.Period)]; unit != "" {
		offer["priceSpecification"] = map[string]any{"@type": "UnitPriceSpecification", "price": price,
			"priceCurrency": r.Currency, "unitCode": unit}
	}
	return offer
}

// availability maps a status to a schema.org ItemAvailability name: "" for no
// status, InStock for available, SoldOut for sold, let or an archived status,
// LimitedAvailability for any other shown status (reserved, under_offer, ...).
func availability(status string, s settings) string {
	switch status {
	case "":
		return ""
	case "available":
		return "InStock"
	case "sold", "let":
		return "SoldOut"
	}
	if slices.Contains(s.ArchivedStatuses, status) {
		return "SoldOut"
	}
	return "LimitedAvailability"
}

// decimalPrice shows minor units as plain decimal text: "425000", "1250.5".
func decimalPrice(minor int64) string {
	out := strconv.FormatInt(minor/100, 10)
	switch c := minor % 100; {
	case c == 0:
	case c%10 == 0:
		out += "." + strconv.FormatInt(c/10, 10)
	default:
		out += "." + strconv.FormatInt(100+c, 10)[1:]
	}
	return out
}
