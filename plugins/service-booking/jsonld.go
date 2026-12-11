package main

import (
	"net/url"
	"strings"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.JSONLDEnrich, enrichService) }

// genericTypes are the @types of a document that may become a Service.
var genericTypes = map[string]bool{"": true, "Thing": true, "WebPage": true, "CreativeWork": true}

// enrichService adds Service structured data to a service entry's document: a
// generic @type becomes Service, and the provider and an Offer are added when
// the document has none. The duration is not printed (schema.org has no
// property for it). Every other entity returns before any host call, the input
// is never changed, and any problem returns the document as it came.
func enrichService(d sdk.JSONLDDoc) (out sdk.JSONLDDoc, err error) {
	defer func() {
		if recover() != nil {
			out, err = d, nil
		}
	}()
	if d.Entity.SchemaSlug != serviceSchema || !serviceIDPattern.MatchString(d.Entity.ID) {
		return d, nil
	}
	f, ok, err := loadPriceFacts(d.Entity.ID)
	if err != nil || !ok || !f.Active {
		return d, nil
	}
	cur := loadSettings().Currency
	var to int64
	var hasTo bool
	var e entry
	if callHost(sdk.FnEntitiesGet, map[string]any{"id": d.Entity.ID}, &e) == nil {
		to, hasTo = attrCents(e.Attributes["price_to"], cur)
	}
	doc := make(map[string]any, len(d.Doc)+3)
	for k, v := range d.Doc {
		doc[k] = v
	}
	add := func(key string, v any) {
		if _, exists := doc[key]; !exists {
			doc[key] = v
		}
	}
	if t, _ := doc["@type"].(string); genericTypes[t] {
		doc["@type"] = "Service"
	}
	base := strings.TrimRight(d.BaseURL, "/")
	if isAbsoluteURL(base) {
		add("provider", map[string]any{"@id": base + "#organization"})
	}
	if offer := serviceOffer(f, to, hasTo, cur, base, d.Entity.ID); offer != nil {
		add("offers", offer)
	}
	d.Doc = doc
	return d, nil
}

// serviceOffer is the Offer of a service: the single price, or a price range
// (a "from" price has no maximum), with the booking link when bookable. nil
// when there is neither a price nor a booking link.
func serviceOffer(f priceFacts, to int64, hasTo bool, cur, base, id string) map[string]any {
	offer := map[string]any{"@type": "Offer"}
	priced := true
	switch {
	case hasTo && f.From != nil && to > *f.From:
		offer["priceSpecification"] = priceSpec(*f.From, &to, cur)
	case f.Lo != nil && f.Hi != nil && *f.Lo != *f.Hi:
		offer["priceSpecification"] = priceSpec(*f.Lo, nil, cur)
	case f.Lo != nil:
		offer["price"] = decimalAmount(*f.Lo, cur)
	case f.From != nil:
		offer["price"] = decimalAmount(*f.From, cur)
	default:
		priced = false
	}
	if offer["price"] != nil {
		offer["priceCurrency"] = strings.ToUpper(cur)
	}
	linked := f.Bookable && isAbsoluteURL(base)
	if linked {
		offer["url"] = base + "/appointments?service=" + url.QueryEscape(id)
	}
	if !priced && !linked {
		return nil
	}
	return offer
}

func priceSpec(min int64, max *int64, cur string) map[string]any {
	spec := map[string]any{"@type": "PriceSpecification", "minPrice": decimalAmount(min, cur), "priceCurrency": strings.ToUpper(cur)}
	if max != nil {
		spec["maxPrice"] = decimalAmount(*max, cur)
	}
	return spec
}

// isAbsoluteURL reports an http or https URL with a host.
func isAbsoluteURL(s string) bool {
	rest, ok := strings.CutPrefix(s, "https://")
	if !ok {
		rest, ok = strings.CutPrefix(s, "http://")
	}
	return ok && rest != "" && !strings.ContainsAny(s, " \r\n") && rest[0] != '/'
}
