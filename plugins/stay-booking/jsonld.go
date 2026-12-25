package main

import (
	"cmp"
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

// allHomesSQL is true when the site has room types and every active one is a whole home.
const allHomesSQL = `SELECT jsonb_build_object('all_homes', COALESCE(bool_and(stay_kind = 'entire_place'), false)) FROM stay_room_types WHERE active`

// allHomes is true on a site that sells only whole homes; any error is false (Hotel).
func allHomes() bool {
	var res struct {
		AllHomes bool `json:"all_homes"`
	}
	return dbJSON(allHomesSQL, &res) == nil && res.AllHomes
}

func enrichHome(doc map[string]any, add func(string, any), s flowSettings) {
	if t, _ := doc["@type"].(string); genericTypes[t] {
		doc["@type"] = "Hotel"
		if allHomes() {
			doc["@type"] = "LodgingBusiness"
		}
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
	var e roomEntry
	err := callHost(sdk.FnEntitiesGet, map[string]any{"id": d.Entity.ID}, &e)
	if err == nil && stayKind(e.Attributes) == kindHome {
		enrichVacationRental(doc, add, d, s, factOf(e))
	} else {
		if t, _ := doc["@type"].(string); !strings.HasSuffix(t, "Room") {
			doc["@type"] = "HotelRoom"
		}
		if err == nil {
			if n, ok := attrInt(e.Attributes["max_adults"], 1, maxAdults); ok {
				add("occupancy", map[string]any{"@type": "QuantitativeValue", "maxValue": n})
			}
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

// enrichVacationRental describes a whole-home entry as schema.org
// VacationRental. The address stays area-only (the location text), with no
// coordinates; the registration number is the licenseNum property.
func enrichVacationRental(doc map[string]any, add func(string, any), d sdk.JSONLDDoc, s flowSettings, f roomFact) {
	doc["@type"] = []any{"VacationRental"}
	add("identifier", d.Entity.ID)
	place := map[string]any{"@type": "Accommodation", "additionalType": "EntirePlace"}
	if f.MaxAdults > 0 {
		place["occupancy"] = map[string]any{"@type": "QuantitativeValue", "maxValue": f.MaxAdults + f.MaxChildren}
	}
	if f.Bedrooms > 0 {
		place["numberOfBedrooms"] = f.Bedrooms
	}
	if f.Bathrooms > 0 {
		place["numberOfBathroomsTotal"] = f.Bathrooms
	}
	if f.Beds != "" {
		place["bed"] = f.Beds
	}
	add("containsPlace", place)
	add("checkinTime", cmp.Or(f.CheckInFrom, s.Base.CheckinFrom))
	add("checkoutTime", cmp.Or(f.CheckOutBy, s.Base.CheckoutBy))
	if f.Location != "" {
		add("address", map[string]any{"@type": "PostalAddress", "addressLocality": f.Location})
	}
	if f.Registration != "" {
		add("additionalProperty", []any{map[string]any{"@type": "PropertyValue", "name": "licenseNum", "value": f.Registration}})
	}
}
