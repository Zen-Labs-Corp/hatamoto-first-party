package main

import (
	"errors"
	"testing"

	"hatamoto.dev/sdk"
)

func TestIsoDuration(t *testing.T) {
	for min, want := range map[int]string{220: "PT3H40M", 45: "PT45M", 60: "PT1H", 61: "PT1H1M", 5: "PT5M"} {
		if got := isoDuration(min); got != want {
			t.Errorf("%d: %q, want %q", min, got, want)
		}
	}
}

func jsonldFixture(t *testing.T, offer string, open bool) *courseFixture {
	t.Helper()
	f := newCourseFixture(t)
	f.h.settings = `{}`
	f.h.kv[coursesOnKey] = "1"
	f.h.db[sqlCoursePrice] = func([]any) (string, int64, error) {
		o := "null"
		if offer != "" {
			o = offer
		}
		return `{"id":4,"entity_id":"c1","key":"basics","title":"Basics","open":` + map[bool]string{true: "true", false: "false"}[open] + `,"offer":` + o + `}`, 0, nil
	}
	f.lists["lesson"] = []map[string]any{
		{"id": "l1", "slug": "a", "name": "A", "parent_id": "c1", "path": "/courses/basics/a", "attributes": map[string]any{"duration_minutes": 100.0}},
		{"id": "l2", "slug": "b", "name": "B", "parent_id": "c1", "path": "/courses/basics/b", "attributes": map[string]any{"duration_minutes": 120.0}},
	}
	return f
}

func courseDoc() sdk.JSONLDDoc {
	return sdk.JSONLDDoc{
		Entity: sdk.EntityRef{ID: "c1", SchemaSlug: "course"}, BaseURL: "https://example.com",
		Doc: map[string]any{"@type": "Course", "name": "Basics"},
	}
}

func TestCourseJSONLDPaidOffer(t *testing.T) {
	jsonldFixture(t, `{"id":1,"kind":"course","courses":[4],"amount":8950,"currency":"eur","open":true}`, true)
	in := courseDoc()
	out, err := courseJSONLD(in)
	if err != nil {
		t.Fatal(err)
	}
	offers := out.Doc["offers"].(map[string]any)
	if offers["price"] != "89.50" || offers["priceCurrency"] != "EUR" || offers["availability"] != "https://schema.org/InStock" || offers["category"] != "Paid" {
		t.Fatalf("offers %v", offers)
	}
	inst := out.Doc["hasCourseInstance"].([]any)[0].(map[string]any)
	if inst["courseMode"] != "online" || inst["courseWorkload"] != "PT3H40M" || out.Doc["name"] != "Basics" {
		t.Fatalf("doc %v", out.Doc)
	}
	if _, has := in.Doc["offers"]; has || out.Entity != in.Entity || out.BaseURL != in.BaseURL {
		t.Fatal("the input document was changed")
	}
}

func TestCourseJSONLDFreeAndClosed(t *testing.T) {
	jsonldFixture(t, `{"id":1,"kind":"course","courses":[4],"amount":0,"currency":"EUR","open":true}`, false)
	out, _ := courseJSONLD(courseDoc())
	offers := out.Doc["offers"].(map[string]any)
	if offers["price"] != "0.00" || offers["category"] != "Free" || offers["availability"] != "https://schema.org/SoldOut" {
		t.Fatalf("offers %v", offers)
	}
}

func TestCourseJSONLDNoOfferNoWorkload(t *testing.T) {
	f := jsonldFixture(t, "", true)
	f.lists["lesson"] = nil
	out, _ := courseJSONLD(courseDoc())
	inst := out.Doc["hasCourseInstance"].([]any)[0].(map[string]any)
	if _, has := out.Doc["offers"]; has {
		t.Fatal("offers without an offer")
	}
	if _, has := inst["courseWorkload"]; has || inst["courseMode"] != "online" {
		t.Fatalf("instance %v", inst)
	}
}

func TestCourseJSONLDLessonErrorKeepsOffer(t *testing.T) {
	f := jsonldFixture(t, `{"id":1,"kind":"course","courses":[4],"amount":100,"currency":"EUR","open":true}`, true)
	f.listErr = errors.New("host down")
	out, err := courseJSONLD(courseDoc())
	inst := out.Doc["hasCourseInstance"].([]any)[0].(map[string]any)
	if _, has := inst["courseWorkload"]; err != nil || has || out.Doc["offers"] == nil {
		t.Fatalf("%v %v", err, out.Doc)
	}
}

func TestCourseJSONLDLeavesOthersAlone(t *testing.T) {
	f := jsonldFixture(t, "", true)
	for name, d := range map[string]sdk.JSONLDDoc{
		"other entity": {Entity: sdk.EntityRef{ID: "p1", SchemaSlug: "post"}, Doc: map[string]any{"@type": "Course"}},
		"other type":   {Entity: sdk.EntityRef{ID: "c1", SchemaSlug: "course"}, Doc: map[string]any{"@type": "Article"}},
	} {
		f.h.calls = nil
		out, err := courseJSONLD(d)
		if err != nil || len(out.Doc) != 1 || len(f.h.calls) != 0 {
			t.Errorf("%s: %v %v, %d host calls", name, err, out.Doc, len(f.h.calls))
		}
	}
}

func TestCourseJSONLDCoursesOffUntouched(t *testing.T) {
	f := jsonldFixture(t, "", true)
	f.h.settings = `{"courses_enabled":"off"}`
	out, err := courseJSONLD(courseDoc())
	if err != nil || len(out.Doc) != 2 || priceRead(f) {
		t.Fatalf("%v %v", err, out.Doc)
	}
}

func TestCourseJSONLDPriceErrorUntouched(t *testing.T) {
	f := jsonldFixture(t, "", true)
	f.h.db[sqlCoursePrice] = func([]any) (string, int64, error) { return "", 0, &sdk.HostError{Code: sdk.ErrUnavailable} }
	out, err := courseJSONLD(courseDoc())
	if err != nil || len(out.Doc) != 2 {
		t.Fatalf("%v %v", err, out.Doc)
	}
}

func priceRead(f *courseFixture) bool {
	for _, c := range f.h.calls {
		if c.sql == sqlCoursePrice {
			return true
		}
	}
	return false
}
