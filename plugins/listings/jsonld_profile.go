package main

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// ldProfile is what enrich adds to a document of one schema.org root type,
// read from attributes named by the role convention below (contract section
// 27). The profile is chosen by the @type of the document, which the content
// type declares; the plugin never looks at a schema slug.
type ldProfile struct {
	Title, DatePosted, DirectApply, Remote, DropEnded bool
	// Amount, Org and Place are the schema.org property names that take the
	// amount range, the organization and the place.
	Amount, Org, Place string
}

var ldProfiles = map[string]ldProfile{
	"JobPosting": {Title: true, DatePosted: true, DirectApply: true, Remote: true, DropEnded: true,
		Amount: "baseSalary", Org: "hiringOrganization", Place: "jobLocation"},
}

// ldRole names the attributes a profile reads (contract section 27, "role
// attributes"). The amount range has no fixed names: it is found by the
// suffixes _currency, _min, _max and _period of the attributes.
var ldRole = struct{ OrgName, OrgRef, Locality, Country, Mode, RemoteValue, Regions, Apply, DirectValue, OrgSite, OrgLogo string }{
	"company_name", "company", "location", "country", "workplace", "remote", "remote_regions", "apply_mode", "on_site", "website", "logo"}

var currencyCodeRe = regexp.MustCompile(`^[A-Za-z]{3}$`)

// endedStatuses are the statuses that end an entry whatever the settings say.
var endedStatuses = []string{"closed", "filled"}

// profileDoc applies a profile to doc, which is a copy the caller owns, and
// returns the document to publish. Only keys the document lacks are added; no
// offers, hours or rating are. An ended entry of a DropEnded profile gets a
// plain WebPage node instead (a nil document would be ignored by the host and
// an empty one would leave it nothing to build on).
func profileDoc(p ldProfile, r ldRow, doc map[string]any, s settings, base string) map[string]any {
	if p.DropEnded && ended(r, doc, s) {
		page := map[string]any{"@context": "https://schema.org", "@type": "WebPage"}
		if c, ok := doc["@context"]; ok {
			page["@context"] = c
		}
		for _, k := range []string{"url", "name"} {
			if v, ok := doc[k].(string); ok && v != "" {
				page[k] = v
			}
		}
		return page
	}
	add := func(key string, v any) {
		if _, exists := doc[key]; !exists && key != "" {
			doc[key] = v
		}
	}
	if name, _ := doc["name"].(string); p.Title && name != "" {
		add("title", name)
	}
	if p.DatePosted && r.ListedAt != "" {
		add("datePosted", r.ListedAt)
	}
	if amt := amountOf(r.Facets); amt != nil {
		add(p.Amount, amt)
	}
	if org := organizationOf(r, base); org != nil {
		add(p.Org, org)
	}
	locality := plainText(attrText(r.Facets[ldRole.Locality]), false)
	country := plainText(attrText(r.Facets[ldRole.Country]), false)
	if p.Remote && attrText(r.Facets[ldRole.Mode]) == ldRole.RemoteValue {
		add("jobLocationType", "TELECOMMUTE")
		var regions []any
		for _, name := range textList(r.Facets[ldRole.Regions]) {
			regions = append(regions, map[string]any{"@type": "Country", "name": name})
		}
		if len(regions) == 0 && country != "" {
			regions = append(regions, map[string]any{"@type": "Country", "name": country})
		}
		if len(regions) > 0 {
			add("applicantLocationRequirements", regions)
		}
	} else if locality != "" || country != "" {
		addr := map[string]any{"@type": "PostalAddress"}
		if locality != "" {
			addr["addressLocality"] = locality
		}
		if country != "" {
			addr["addressCountry"] = country
		}
		add(p.Place, map[string]any{"@type": "Place", "address": addr})
	}
	if p.DirectApply && attrText(r.Facets[ldRole.Apply]) == ldRole.DirectValue {
		add("directApply", true)
	}
	return doc
}

// ended reports an entry whose status has ended (closed, filled, archived or hidden) or whose validThrough has passed.
func ended(r ldRow, doc map[string]any, s settings) bool {
	if slices.Contains(endedStatuses, r.Status) || slices.Contains(s.ArchivedStatuses, r.Status) ||
		slices.Contains(s.HiddenStatuses, r.Status) {
		return true
	}
	v, _ := doc["validThrough"].(string)
	if v == "" {
		return false
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t.Before(now())
	}
	if t, err := time.Parse("2006-01-02", v); err == nil {
		return t.Before(now().UTC().Truncate(24 * time.Hour)) // valid through the end of that day
	}
	return false
}

// organizationOf is the organization of an entry: the entry its reference
// attribute names (one host read, any problem falls back), else the name
// attribute alone.
func organizationOf(r ldRow, base string) map[string]any {
	name := plainText(attrText(r.Facets[ldRole.OrgName]), false)
	if id := singleRef(r.Facets[ldRole.OrgRef]); id != "" {
		var e entryRef
		if callHost(sdk.FnEntitiesGet, map[string]any{"id": id}, &e) == nil && e.ID == id && e.Status == "published" {
			if n := plainText(e.Name, false); n != "" {
				org := map[string]any{"@type": "Organization", "name": n}
				if site := webURL(attrText(e.Attributes[ldRole.OrgSite]), ""); site != "" {
					org["sameAs"] = site
				}
				if logo := webURL(attrText(e.Attributes[ldRole.OrgLogo]), base); logo != "" {
					org["logo"] = logo
				}
				return org
			}
		}
	}
	if name == "" {
		return nil
	}
	return map[string]any{"@type": "Organization", "name": name}
}

// singleRef is the entry id of a reference attribute that holds exactly one.
func singleRef(v any) string {
	switch x := v.(type) {
	case string:
		if entryIDRe.MatchString(x) {
			return x
		}
	case []any:
		if len(x) == 1 {
			return singleRef(x[0])
		}
	}
	return ""
}

// webURL is an absolute http(s) address: raw itself when it is one (https only
// when base is set, as for a logo), else a site path made absolute under base.
func webURL(raw, base string) string {
	if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") && !strings.ContainsAny(raw, " \\\r\n\t") {
		if o := originOf(base); o != "" {
			return o + raw
		}
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || strings.ContainsAny(raw, " \r\n\t") || (u.Scheme != "https" && (base != "" || u.Scheme != "http")) {
		return ""
	}
	return u.String()
}

// textList is the plain text items of a list attribute, empty ones dropped.
func textList(v any) []string {
	list, _ := v.([]any)
	var out []string
	for _, x := range list {
		if t := plainText(attrText(x), false); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// amountOf finds the amount range in the facets by suffix: a prefix P with a
// three-letter P_currency and a numeric P_min and/or P_max. With none such
// prefix, or more than one, there is no amount. P_period, when text, is the
// unit.
func amountOf(facets map[string]any) map[string]any {
	var prefixes []string
	for k, v := range facets {
		P, ok := strings.CutSuffix(k, "_currency")
		if !ok || !currencyCodeRe.MatchString(attrText(v)) {
			continue
		}
		_, lo := facets[P+"_min"].(float64)
		_, hi := facets[P+"_max"].(float64)
		if lo || hi {
			prefixes = append(prefixes, P)
		}
	}
	if len(prefixes) != 1 {
		return nil
	}
	P := prefixes[0]
	value := map[string]any{"@type": "QuantitativeValue"}
	if v, ok := facets[P+"_min"].(float64); ok {
		value["minValue"] = v
	}
	if v, ok := facets[P+"_max"].(float64); ok {
		value["maxValue"] = v
	}
	if unit := plainText(attrText(facets[P+"_period"]), false); unit != "" {
		value["unitText"] = unit
	}
	return map[string]any{"@type": "MonetaryAmount", "currency": strings.ToUpper(attrText(facets[P+"_currency"])), "value": value}
}
