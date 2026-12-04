package main

import (
	"net/url"
	"strings"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.JSONLDEnrich, enrichHotel) }

// genericTypes are the @types of a document that may become a Hotel.
var genericTypes = map[string]bool{"": true, "Thing": true, "WebPage": true, "Organization": true, "LocalBusiness": true}

// enrichHotel adds hotel structured data: the home page document becomes a
// Hotel, a room entry becomes a HotelRoom with an Offer at its from price. Only
// keys the document does not have are added, the input is never changed, and
// any problem returns the document as it came.
func enrichHotel(d sdk.JSONLDDoc) (out sdk.JSONLDDoc, err error) {
	defer func() {
		if recover() != nil {
			out, err = d, nil
		}
	}()
	s, ok := readFlowSettings()
	if !ok {
		return d, nil
	}
	doc := make(map[string]any, len(d.Doc)+8)
	for k, v := range d.Doc {
		doc[k] = v
	}
	add := func(key string, v any) {
		if _, exists := doc[key]; !exists {
			doc[key] = v
		}
	}
	switch {
	case d.Entity.SchemaSlug == roomSchema && roomIDRe.MatchString(d.Entity.ID):
		enrichRoom(doc, add, d, s)
	case isHome(d):
		enrichHome(doc, add, s)
	default:
		return d, nil
	}
	d.Doc = doc
	return d, nil
}

// isHome reports the document of the site's home page.
func isHome(d sdk.JSONLDDoc) bool {
	base := strings.TrimRight(d.BaseURL, "/")
	if !isAbsoluteURL(base) {
		return false
	}
	for _, key := range []string{"url", "@id"} {
		if u, _ := d.Doc[key].(string); u == base || u == base+"/" {
			return true
		}
	}
	return false
}

// isAbsoluteURL reports an http or https URL with a host.
func isAbsoluteURL(s string) bool {
	rest, ok := strings.CutPrefix(s, "https://")
	if !ok {
		rest, ok = strings.CutPrefix(s, "http://")
	}
	return ok && rest != "" && !strings.ContainsAny(s, " \r\n") && rest[0] != '/'
}

func enrichHome(doc map[string]any, add func(string, any), s flowSettings) {
	if t, _ := doc["@type"].(string); genericTypes[t] {
		doc["@type"] = "Hotel"
	}
	if s.Base.HotelName != "" {
		add("name", s.Base.HotelName)
	}
	if s.Address != "" {
		add("address", map[string]any{"@type": "PostalAddress", "streetAddress": s.Address})
	}
	if s.Phone != "" {
		add("telephone", s.Phone)
	}
	if s.ContactEmail != "" {
		add("email", s.ContactEmail)
	}
	add("checkinTime", s.Base.CheckinFrom)
	add("checkoutTime", s.Base.CheckoutBy)
}

func enrichRoom(doc map[string]any, add func(string, any), d sdk.JSONLDDoc, s flowSettings) {
	if t, _ := doc["@type"].(string); !strings.HasSuffix(t, "Room") {
		doc["@type"] = "HotelRoom"
	}
	var e roomEntry
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": d.Entity.ID}, &e); err == nil {
		if n, ok := attrInt(e.Attributes["max_adults"], 1, maxAdults); ok {
			add("occupancy", map[string]any{"@type": "QuantitativeValue", "maxValue": n})
		}
	}
	if !s.stripeReady() && !s.Base.AllowPayAtHotel {
		return
	}
	cents, ok, err := minNightly(d.Entity.ID, s.Base, !s.stripeReady())
	if err != nil || !ok {
		return
	}
	offer := map[string]any{"@type": "Offer", "price": decimalAmount(cents, s.Base.Currency),
		"priceCurrency": strings.ToUpper(s.Base.Currency), "availability": "https://schema.org/InStock"}
	if base := strings.TrimRight(d.BaseURL, "/"); isAbsoluteURL(base) {
		offer["url"] = base + pathBook + "?" + url.Values{qRoom: {d.Entity.ID}}.Encode()
	}
	add("offers", offer)
}
