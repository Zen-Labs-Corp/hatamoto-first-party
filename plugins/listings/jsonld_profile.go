package main

import (
	"regexp"
	"strings"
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

// profileDoc applies a profile to doc, which is a copy the caller owns. Only
// keys the document lacks are added; no offers, hours or rating are.
func profileDoc(p ldProfile, r ldRow, doc map[string]any) {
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
	if company := plainText(attrText(r.Facets[ldRole.OrgName]), false); company != "" {
		add(p.Org, map[string]any{"@type": "Organization", "name": company})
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
