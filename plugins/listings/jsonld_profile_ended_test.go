package main

import (
	"hatamoto.dev/sdk"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestJSONLDProfileEndedGivesWebPage(t *testing.T) {
	for name, status := range map[string]string{"closed": "closed", "filled": "filled", "archived": "let"} {
		ldHost(t, profileRow(status, profileFacets))
		got := enrich(t, jobDoc()).Doc
		want := map[string]any{"@context": "https://schema.org", "@type": "WebPage",
			"url": "https://example.test/jobs/senior-designer", "name": "Senior designer"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: doc = %v", name, got)
		}
	}
}

func TestJSONLDProfileEndedKeepsTheContext(t *testing.T) {
	ldHost(t, profileRow("closed", profileFacets))
	doc := jobDoc()
	doc["@context"] = "https://schema.org/"
	if got := enrich(t, doc).Doc; got["@context"] != "https://schema.org/" || got["@type"] != "WebPage" {
		t.Errorf("doc = %v", got)
	}
}

func TestJSONLDProfileArchivedStatusesSetting(t *testing.T) {
	h := ldHost(t, profileRow("expired", profileFacets))
	if got := enrich(t, jobDoc()).Doc; got["@type"] != "JobPosting" {
		t.Fatalf("an unknown status is not ended: %v", got)
	}
	h.settings = `{"archived_statuses":"sold,expired"}`
	if got := enrich(t, jobDoc()).Doc; got["@type"] != "WebPage" {
		t.Errorf("a status of archived_statuses ends the entry: %v", got)
	}
}

func TestJSONLDProfileValidThrough(t *testing.T) {
	ldHost(t, profileRow("open", profileFacets))
	today := now().UTC().Format("2006-01-02")
	yesterday := now().UTC().AddDate(0, 0, -1).Format("2006-01-02")
	for name, tc := range map[string]struct {
		v    string
		last bool
	}{
		"yesterday":        {yesterday, true},
		"today":            {today, false},
		"future":           {now().UTC().AddDate(0, 0, 3).Format("2006-01-02"), false},
		"past timestamp":   {now().Add(-time.Hour).UTC().Format(time.RFC3339), true},
		"future timestamp": {now().Add(time.Hour).UTC().Format(time.RFC3339), false},
		"unreadable":       {"soon", false},
	} {
		doc := jobDoc()
		doc["validThrough"] = tc.v
		got := enrich(t, doc).Doc
		if isPage := got["@type"] == "WebPage"; isPage != tc.last {
			t.Errorf("%s (%s): WebPage = %v, want %v", name, tc.v, isPage, tc.last)
		}
	}
}

func TestJSONLDProfileOrganizationFromRef(t *testing.T) {
	h := ldHost(t, profileRow("open", `{"company_name":"Typed name","company":["c1"]}`))
	h.entities = func(fn string, args map[string]any) (string, error) {
		if args["id"] != "c1" {
			t.Errorf("args = %v", args)
		}
		return `{"id":"c1","name":"Fernwell Studio","status":"published","attributes":{"website":"https://fernwell.example/","logo":"/media/fern.png"}}`, nil
	}
	org := enrich(t, jobDoc()).Doc["hiringOrganization"].(map[string]any)
	want := map[string]any{"@type": "Organization", "name": "Fernwell Studio", "sameAs": "https://fernwell.example/", "logo": "https://example.test/media/fern.png"}
	if !reflect.DeepEqual(org, want) {
		t.Errorf("org = %v", org)
	}
	if len(h.entityCalls) != 1 {
		t.Errorf("%d entity calls, want 1", len(h.entityCalls))
	}
}

func TestJSONLDProfileOrganizationRefFallsBack(t *testing.T) {
	typed := map[string]any{"@type": "Organization", "name": "Typed name"}
	for name, answer := range map[string]func() (string, error){
		"host error":  func() (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"} },
		"unpublished": func() (string, error) { return `{"id":"c1","name":"X","status":"draft"}`, nil },
		"other id":    func() (string, error) { return `{"id":"c2","name":"X","status":"published"}`, nil },
		"no name":     func() (string, error) { return `{"id":"c1","name":"","status":"published"}`, nil },
	} {
		h := ldHost(t, profileRow("open", `{"company_name":"Typed name","company":["c1"]}`))
		h.entities = func(string, map[string]any) (string, error) { return answer() }
		if got := enrich(t, jobDoc()).Doc["hiringOrganization"]; !reflect.DeepEqual(got, typed) {
			t.Errorf("%s: org = %v", name, got)
		}
	}
	// two references or a bad id: no host read at all
	for _, ref := range []string{`["c1","c2"]`, `["bad id"]`, `[]`} {
		h := ldHost(t, profileRow("open", `{"company_name":"Typed name","company":`+ref+`}`))
		h.entities = func(string, map[string]any) (string, error) { t.Error("unexpected read"); return "{}", nil }
		if got := enrich(t, jobDoc()).Doc["hiringOrganization"]; !reflect.DeepEqual(got, typed) {
			t.Errorf("%s: org = %v", ref, got)
		}
	}
}

func TestJSONLDProfileOrganizationUnsafeLinksDropped(t *testing.T) {
	h := ldHost(t, profileRow("open", `{"company":["c1"]}`))
	h.entities = func(string, map[string]any) (string, error) {
		return `{"id":"c1","name":"Fernwell","status":"published","attributes":{"website":"javascript:alert(1)","logo":"http://insecure.example/l.png"}}`, nil
	}
	org := enrich(t, jobDoc()).Doc["hiringOrganization"].(map[string]any)
	if _, ok := org["sameAs"]; ok {
		t.Errorf("sameAs = %v", org["sameAs"])
	}
	if _, ok := org["logo"]; ok {
		t.Errorf("logo = %v", org["logo"])
	}
}

func TestJSONLDRealtySoldStillShowsSoldOut(t *testing.T) {
	ldHost(t, ldRowJSON("42500000", "sold", "null", "null", "null", "null", "area"))
	got := enrich(t, map[string]any{"@type": "RealEstateListing", "name": "x"}).Doc
	offer, _ := got["offers"].(map[string]any)
	if got["@type"] != "RealEstateListing" || offer["availability"] != "https://schema.org/SoldOut" {
		t.Errorf("doc = %v", got)
	}
}

func TestJSONLDProfileHiddenStatusEndsTheEntry(t *testing.T) {
	h := ldHost(t, "")
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "@> to_jsonb(status)") {
			return "", nil // the row query leaves hidden statuses out
		}
		return profileRow("withdrawn", profileFacets), nil
	}
	if got := enrich(t, jobDoc()).Doc; got["@type"] != "WebPage" {
		t.Errorf("a hidden status ends the entry: %v", got)
	}
}
