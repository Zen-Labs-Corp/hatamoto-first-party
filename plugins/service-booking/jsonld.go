package main

import (
	"net/url"
	"strings"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.JSONLDEnrich, enrichEntity) }

// enrichEntity is the filter: a service entry goes to enrichService and a team
// member entry to enrichTeam; every other entity returns before any host call.
func enrichEntity(d sdk.JSONLDDoc) (sdk.JSONLDDoc, error) {
	if d.Entity.SchemaSlug == staffSchema {
		return enrichTeam(d)
	}
	return enrichService(d)
}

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

// maxLanguages is how many languages of a team member are printed.
const maxLanguages = 10

// enrichTeam fills the gaps of a team member entry's document from its
// attributes: jobTitle (profession), knowsLanguage (languages) and a
// hasCredential (regulator, registration number and register link) when both
// the regulator and the number are set. A key the document has is never
// changed, nor are @type and @id; any problem returns the document as it came.
func enrichTeam(d sdk.JSONLDDoc) (out sdk.JSONLDDoc, err error) {
	defer func() {
		if recover() != nil {
			out, err = d, nil
		}
	}()
	if !serviceIDPattern.MatchString(d.Entity.ID) {
		return d, nil
	}
	var e entry
	if callHost(sdk.FnEntitiesGet, map[string]any{"id": d.Entity.ID}, &e) != nil {
		return d, nil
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
	text := func(key string) string {
		v, _ := e.Attributes[key].(string)
		return strings.TrimSpace(v)
	}
	if v := text("profession"); v != "" {
		add("jobTitle", v)
	}
	var langs []string
	raw, _ := e.Attributes["languages"].([]any)
	for _, l := range raw {
		if s, _ := l.(string); strings.TrimSpace(s) != "" && len(langs) < maxLanguages {
			langs = append(langs, strings.TrimSpace(s))
		}
	}
	if len(langs) > 0 {
		add("knowsLanguage", langs)
	}
	if reg, num := text("regulator"), text("registration_number"); reg != "" && num != "" {
		cred := map[string]any{
			"@type":              "EducationalOccupationalCredential",
			"credentialCategory": "license",
			"recognizedBy":       map[string]any{"@type": "Organization", "name": reg},
			"identifier":         num,
		}
		if u := text("register_url"); isAbsoluteURL(u) {
			cred["url"] = u
		}
		add("hasCredential", cred)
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
