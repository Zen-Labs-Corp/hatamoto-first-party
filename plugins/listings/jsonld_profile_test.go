package main

import (
	"reflect"
	"strings"
	"testing"
)

// profileRow is an index row of an entry with the role attributes in facets.
func profileRow(status, facets string) string {
	return `{"price_minor":null,"currency":"GBP","status":"` + status + `","listed_at":"2026-12-01T10:00:00+00:00",
"latitude":null,"longitude":null,"precision":"area","period":null,"qualifier":null,"rating_avg":4.5,"rating_count":3,
"facets":` + facets + `}`
}

const profileFacets = `{"company_name":"Fernwell Studio","location":"Leeds","country":"GB","workplace":"on_site",
"salary_min":55000,"salary_max":68000,"salary_currency":"gbp","salary_period":"YEAR","apply_mode":"on_site"}`

func jobDoc() map[string]any {
	return map[string]any{"@type": "JobPosting", "name": "Senior designer", "url": "https://example.test/jobs/senior-designer",
		"employmentType": "FULL_TIME"}
}

func TestJSONLDProfileAddsTheJobParts(t *testing.T) {
	ldHost(t, profileRow("open", profileFacets))
	got := enrich(t, jobDoc()).Doc
	want := map[string]any{
		"@type": "JobPosting", "name": "Senior designer", "url": "https://example.test/jobs/senior-designer", "employmentType": "FULL_TIME",
		"title": "Senior designer", "datePosted": "2026-12-01T10:00:00+00:00", "directApply": true,
		"hiringOrganization": map[string]any{"@type": "Organization", "name": "Fernwell Studio"},
		"baseSalary": map[string]any{"@type": "MonetaryAmount", "currency": "GBP", "value": map[string]any{
			"@type": "QuantitativeValue", "minValue": 55000.0, "maxValue": 68000.0, "unitText": "YEAR"}},
		"jobLocation": map[string]any{"@type": "Place", "address": map[string]any{
			"@type": "PostalAddress", "addressLocality": "Leeds", "addressCountry": "GB"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("doc =\n%v\nwant\n%v", got, want)
	}
	for _, k := range []string{"offers", "aggregateRating", "review", "openingHoursSpecification", "contentLocation"} {
		if _, ok := got[k]; ok {
			t.Errorf("a profile must not add %s", k)
		}
	}
}

func TestJSONLDProfileRemote(t *testing.T) {
	ldHost(t, profileRow("open", `{"workplace":"remote","remote_regions":["UK","Ireland"],"country":"GB","location":"Leeds","apply_mode":"link"}`))
	got := enrich(t, jobDoc()).Doc
	if got["jobLocationType"] != "TELECOMMUTE" || got["jobLocation"] != nil {
		t.Errorf("remote doc = %v", got)
	}
	regions, _ := got["applicantLocationRequirements"].([]any)
	if len(regions) != 2 || !reflect.DeepEqual(regions[1], map[string]any{"@type": "Country", "name": "Ireland"}) {
		t.Errorf("regions = %v", regions)
	}
	if _, ok := got["directApply"]; ok {
		t.Error("a link apply is not directApply")
	}
	// no regions: the country stands in
	ldHost(t, profileRow("open", `{"workplace":"remote","country":"GB"}`))
	regions, _ = enrich(t, jobDoc()).Doc["applicantLocationRequirements"].([]any)
	if len(regions) != 1 || !reflect.DeepEqual(regions[0], map[string]any{"@type": "Country", "name": "GB"}) {
		t.Errorf("country fallback = %v", regions)
	}
}

func TestJSONLDProfileAmountNeedsExactlyOnePrefix(t *testing.T) {
	for name, facets := range map[string]string{
		"two prefixes": `{"a_min":1,"a_currency":"GBP","b_max":2,"b_currency":"EUR"}`,
		"no currency":  `{"salary_min":1}`,
		"long code":    `{"salary_min":1,"salary_currency":"POUNDS"}`,
		"no numbers":   `{"salary_min":"x","salary_currency":"GBP"}`,
	} {
		ldHost(t, profileRow("open", facets))
		if _, ok := enrich(t, jobDoc()).Doc["baseSalary"]; ok {
			t.Errorf("%s: an amount was added", name)
		}
	}
	ldHost(t, profileRow("open", `{"pay_max":900,"pay_currency":"EUR"}`))
	v := enrich(t, jobDoc()).Doc["baseSalary"].(map[string]any)["value"].(map[string]any)
	if _, ok := v["minValue"]; ok || v["maxValue"] != 900.0 || v["unitText"] != nil {
		t.Errorf("max only = %v", v)
	}
}

func TestJSONLDProfileKeepsOwnKeys(t *testing.T) {
	ldHost(t, profileRow("open", profileFacets))
	doc := jobDoc()
	doc["title"], doc["baseSalary"], doc["hiringOrganization"], doc["directApply"] = "mine", "mine", "mine", false
	got := enrich(t, doc).Doc
	for _, k := range []string{"title", "baseSalary", "hiringOrganization"} {
		if got[k] != "mine" {
			t.Errorf("%s replaced: %v", k, got[k])
		}
	}
	if got["directApply"] != false {
		t.Error("directApply replaced")
	}
}

func TestJSONLDProfileLeavesOtherTypesAlone(t *testing.T) {
	// a type with no profile keeps the realty path; the facets read changes nothing
	ldHost(t, profileRow("open", profileFacets))
	got := enrich(t, map[string]any{"@type": "WebPage", "name": "x"}).Doc
	if got["@type"] != "RealEstateListing" || got["title"] != nil || got["baseSalary"] != nil {
		t.Errorf("doc = %v", got)
	}
	if !strings.Contains(got["datePosted"].(string), "2026") {
		t.Errorf("doc = %v", got)
	}
}
