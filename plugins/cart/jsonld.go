package main

import (
	"fmt"
	"strings"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.JSONLDEnrich, enrichProduct) }

const maxShippingDetails = 10

// enrichProduct turns the structured data of a published product page into a
// schema.org Product with offers, facts, delivery and return terms. @type,
// description and offers are the cart's and replace what the document holds
// (core adds a generic offer from the price); other keys are only added when
// missing. The input is never changed, and any problem returns the document as
// it came, minus core's generic offer: an error would leave the page uncached. It reads the catalogue, stock and zones, never an order.
func enrichProduct(d sdk.JSONLDDoc) (out sdk.JSONLDDoc, err error) {
	defer func() {
		if recover() != nil {
			out, err = d, nil
		}
	}()
	if d.Entity.SchemaSlug != schemaProduct || d.Entity.Status != "published" || !validProductID(d.Entity.ID) {
		return d, nil
	}
	f, err := readFlow()
	if err != nil {
		return withoutOffers(d), nil
	}
	p, code := getProduct(d.Entity.ID, f.Currency)
	if code != "" {
		return withoutOffers(d), nil
	}
	doc := make(map[string]any, len(d.Doc)+10)
	for k, v := range d.Doc {
		doc[k] = v
	}
	add := func(key string, v any) {
		if _, exists := doc[key]; !exists {
			doc[key] = v
		}
	}
	base := strings.TrimRight(d.BaseURL, "/")
	if !isAbsoluteURL(base) {
		base = ""
	}
	doc["@type"] = "Product"
	add("name", p.Name)
	if p.SKU != "" {
		add("sku", p.SKU)
	}
	if p.GTIN != "" {
		add("gtin", p.GTIN)
	}
	if p.Brand != "" {
		add("brand", map[string]any{"@type": "Brand", "name": p.Brand})
	}
	if p.Summary != "" {
		doc["description"] = p.Summary // cart owns the description (plain text)
	}
	if img := absoluteRef(base, p.Image); img != "" {
		add("image", img)
	}
	for _, t := range p.Terms {
		if t.Kind == "category" && t.Name != "" {
			add("category", t.Name)
			break
		}
	}
	if len(p.Specs) > 0 {
		props := make([]any, len(p.Specs))
		for i, s := range p.Specs {
			props[i] = map[string]any{"@type": "PropertyValue", "name": s.Label, "value": s.Value}
		}
		add("additionalProperty", props)
	}
	// Cart owns offers: drop the generic one (default currency) and set ours,
	// or none when the stock cannot be read.
	delete(doc, "offers")
	if stock, err := stockFor([]string{p.ID}); err == nil {
		if offers := productOffers(p, stock[p.ID], f, base); offers != nil {
			addTerms(offers, p, f)
			doc["offers"] = offers
		}
	}
	d.Doc = doc
	return d, nil
}

// withoutOffers is d without core's generic offer: when the product or its
// settings cannot be read, the page carries no offer rather than a wrong one.
// The input is not changed.
func withoutOffers(d sdk.JSONLDDoc) sdk.JSONLDDoc {
	if _, has := d.Doc["offers"]; !has {
		return d
	}
	doc := make(map[string]any, len(d.Doc))
	for k, v := range d.Doc {
		if k != "offers" {
			doc[k] = v
		}
	}
	d.Doc = doc
	return d
}

// absoluteRef resolves a path on this site against base; "" when it cannot.
func absoluteRef(base, ref string) string {
	switch {
	case ref == "":
		return ""
	case strings.HasPrefix(ref, "/"):
		if base == "" {
			return ""
		}
		return base + ref
	}
	return ref
}

const (
	schemaInStock    = "https://schema.org/InStock"
	schemaOutOfStock = "https://schema.org/OutOfStock"
	schemaPreOrder   = "https://schema.org/PreOrder"
)

func availabilityURL(inStock bool) string {
	if inStock {
		return schemaInStock
	}
	return schemaOutOfStock
}

// offerAvailability is the availability of one variant: a continue variant
// at zero stock is a pre-order.
func offerAvailability(p product, stock map[string]int, key, newStock string) string {
	n, tracked, backorder := availableFor(p, stock, key, newStock)
	if backorder {
		return schemaPreOrder
	}
	return availabilityURL(!tracked || n > 0)
}

// addSale marks an offer that has a compare-at price. schema.org has no field
// for the compare-at price itself, so the offer says how long the price holds:
// to the end of this year (UTC).
func addSale(o map[string]any, v variant) {
	if v.CompareAt > v.Price {
		o["priceValidUntil"] = fmt.Sprintf("%d-12-31", now().UTC().Year())
	}
}

// productOffers is the Offer of a product without variants, else an
// AggregateOffer with one Offer per variant.
func productOffers(p product, stock map[string]int, f flow, base string) map[string]any {
	lvl := stockState(p, stock, f.NewStock, f.LowStock)
	cur := f.Currency
	url := ""
	if base != "" {
		url = base + p.Path
	}
	withURL := func(o map[string]any) map[string]any {
		if url != "" {
			o["url"] = url
		}
		return o
	}
	if len(p.Variants) == 0 {
		o := withURL(map[string]any{
			"@type": "Offer", "price": cartmath.Decimal(p.Price, cur), "priceCurrency": cur,
			"availability":  offerAvailability(p, stock, "", f.NewStock),
			"itemCondition": "https://schema.org/NewCondition",
		})
		addSale(o, variant{Price: p.Price, CompareAt: p.Base.CompareAt})
		return o
	}
	low, high := p.priceRange()
	offers := make([]any, len(p.Variants))
	for i, v := range p.Variants {
		sku, _ := p.lineFacts(v.Key)
		o := withURL(map[string]any{
			"@type": "Offer", "name": v.Label, "price": cartmath.Decimal(v.Price, cur), "priceCurrency": cur,
			"availability":  offerAvailability(p, stock, v.Key, f.NewStock),
			"itemCondition": "https://schema.org/NewCondition",
		})
		addSale(o, v)
		if sku != "" {
			o["sku"] = sku
		}
		if g := p.VarExtra[v.Key].GTIN; g != "" {
			o["gtin"] = g
		}
		offers[i] = o
	}
	return withURL(map[string]any{
		"@type": "AggregateOffer", "lowPrice": cartmath.Decimal(low, cur), "highPrice": cartmath.Decimal(high, cur),
		"priceCurrency": cur, "offerCount": len(offers),
		"availability": availabilityURL(lvl.State != stockSoldOut),
		"offers":       offers,
	})
}

// addTerms puts delivery and return terms on the top offers node. Delivery is
// skipped for a collection-only product or when the zones cannot be read.
func addTerms(offers map[string]any, p product, f flow) {
	if !p.PickupOnly {
		if zs, err := loadZones(); err == nil {
			if details := shippingDetails(zs, p.lowestBasis(), f.Currency); len(details) > 0 {
				offers["shippingDetails"] = details
			}
		}
	}
	policy := map[string]any{
		"@type": "MerchantReturnPolicy", "applicableCountry": f.Country,
	}
	if f.ReturnDays > 0 {
		policy["returnMethod"] = "https://schema.org/ReturnByMail"
		policy["returnPolicyCategory"] = "https://schema.org/MerchantReturnFiniteReturnWindow"
		policy["merchantReturnDays"] = f.ReturnDays
	} else {
		policy["returnPolicyCategory"] = "https://schema.org/MerchantReturnNotPermitted"
	}
	offers["hasMerchantReturnPolicy"] = policy
}

// lowestBasis is the delivery basis of one unit of the lowest-priced variant:
// its price and its weight.
func (p product) lowestBasis() cartmath.Basis {
	key := ""
	price := p.Price
	for i, v := range p.Variants {
		if i == 0 || v.Price < price {
			key, price = v.Key, v.Price
		}
	}
	_, w := p.lineFacts(key)
	return cartmath.Basis{Items: price, WeightG: int64(w)}
}

// shippingDetails is one OfferShippingDetails per zone rate (country level,
// at most maxShippingDetails), priced for one unit of the basis. Local rates
// and rates with a minimum order above the basis are skipped.
func shippingDetails(zs []zone, basis cartmath.Basis, cur string) []any {
	var out []any
	for _, z := range zs {
		if len(z.Countries) == 0 {
			continue
		}
		dest := make([]any, len(z.Countries))
		for i, c := range z.Countries {
			dest[i] = map[string]any{"@type": "DefinedRegion", "addressCountry": c}
		}
		for _, r := range z.Rates {
			if len(out) == maxShippingDetails {
				return out
			}
			if len(r.Postcodes) > 0 || r.MinOrder > basis.Items {
				continue
			}
			d := map[string]any{
				"@type": "OfferShippingDetails",
				"shippingRate": map[string]any{
					"@type": "MonetaryAmount", "value": cartmath.Decimal(cartmath.RateAmount(r, basis), cur), "currency": cur,
				},
				"shippingDestination": dest,
			}
			if r.DaysMax > 0 {
				d["deliveryTime"] = map[string]any{
					"@type": "ShippingDeliveryTime",
					"transitTime": map[string]any{
						"@type": "QuantitativeValue", "minValue": r.DaysMin, "maxValue": r.DaysMax, "unitCode": "DAY",
					},
				}
			}
			out = append(out, d)
		}
	}
	return out
}
