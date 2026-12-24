package main

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func catalogueCourses() []map[string]any {
	c := func(id, slug, name string, attrs map[string]any) map[string]any {
		return map[string]any{"id": id, "slug": slug, "name": name, "attributes": attrs, "path": "/courses/" + slug}
	}
	return []map[string]any{
		c("c1", "alpha", "Alpha", map[string]any{"level": "Beginner", "length_text": "3 hours", "cover": "/media/a.jpg", "order": float64(2)}),
		c("c2", "bravo", "Bravo", map[string]any{"cover": "javascript:x", "order": float64(1)}),
		c("c3", "charlie", "Charlie", map[string]any{"cover": "https://cdn.example/c.jpg"}),
		c("c4", "delta", "Delta", map[string]any{}), // not in course_map
	}
}

const catalogueRows = `[{"entity_id":"c1","key":"alpha","lessons":4,"offer":{"amount":8900,"currency":"EUR"}},` +
	`{"entity_id":"c2","key":"bravo-key","lessons":0,"offer":{"amount":0,"currency":"EUR"}},` +
	`{"entity_id":"c3","key":"charlie","lessons":9,"offer":null}]`

func catalogueHost(t *testing.T, settings string) *fakeHost {
	t.Helper()
	h, _ := site(t)
	h.settings = settings
	h.db[sqlCatalogue] = func([]any) (string, int64, error) { return catalogueRows, 0, nil }
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnEntitiesList {
			return inner(fn, args, out)
		}
		return jsonInto(mustJSON(map[string]any{"items": catalogueCourses(), "next_cursor": nil}), out)
	}
	t.Cleanup(func() { callHost = inner })
	return h
}

func catalogueTitles(items []sdk.BuilderDataItem) string {
	var s []string
	for _, it := range items {
		s = append(s, it.Title)
	}
	return strings.Join(s, ",")
}

func TestCoursesSourceOffMakesNoCall(t *testing.T) {
	for name, settings := range map[string]string{"off": `{"courses_enabled":"off"}`, "auto without flag": `{}`} {
		h := catalogueHost(t, settings)
		h.calls = nil
		res := optionsFor(t, sdk.BuilderDataQuery{ID: "c", Source: "ext.members.courses"})["c"]
		if res.Error != "" || len(res.Items) != 0 {
			t.Errorf("%s: %+v", name, res)
		}
		if len(h.dbCalls()) != 0 || len(h.callsOf(sdk.FnEntitiesList)) != 0 {
			t.Errorf("%s: calls %v", name, callNames(h))
		}
	}
	h := catalogueHost(t, `{}`)
	h.hostErr[sdk.FnSettingsGet] = errors.New("down")
	h.calls = nil
	if res := optionsFor(t, sdk.BuilderDataQuery{ID: "c", Source: "ext.members.courses"})["c"]; res.Error != "" || len(res.Items) != 0 {
		t.Fatalf("settings error: %+v", res)
	}
}

func TestCoursesSourceItems(t *testing.T) {
	catalogueHost(t, `{"courses_enabled":"on"}`)
	res := optionsFor(t, sdk.BuilderDataQuery{ID: "c", Source: "ext.members.courses", Limit: 100})["c"]
	if got := catalogueTitles(res.Items); got != "Bravo,Alpha,Charlie" {
		t.Fatalf("order/filter: %s", got)
	}
	a := res.Items[1].Attrs
	want := map[string]string{"title": "Alpha", "url": "/courses/alpha", "cover": "/media/a.jpg", "level": "Beginner", "length": "3 hours", "lessons": "4", "price": "EUR 89"}
	if len(a) != len(want) {
		t.Fatalf("attrs %v", a)
	}
	for k, v := range want {
		if a[k] != v {
			t.Errorf("%s = %q, want %q", k, a[k], v)
		}
	}
	if res.Items[0].Attrs["cover"] != "" {
		t.Errorf("unsafe cover kept: %q", res.Items[0].Attrs["cover"])
	}
	if res.Items[0].Attrs["price"] != "Free" || res.Items[2].Attrs["price"] != "" {
		t.Errorf("prices: free %q, no offer %q", res.Items[0].Attrs["price"], res.Items[2].Attrs["price"])
	}
	if res.Items[2].Attrs["cover"] != "https://cdn.example/c.jpg" || res.Items[2].Attrs["lessons"] != "9" {
		t.Errorf("third %v", res.Items[2].Attrs)
	}
}

func TestCoursesSourceLimitAndParam(t *testing.T) {
	catalogueHost(t, `{"courses_enabled":"on"}`)
	one := optionsFor(t, sdk.BuilderDataQuery{ID: "c", Source: "ext.members.courses", Limit: 1})["c"]
	if catalogueTitles(one.Items) != "Bravo" {
		t.Fatalf("limit: %s", catalogueTitles(one.Items))
	}
	for _, p := range []string{"alpha", "bravo-key", " charlie "} {
		res := optionsFor(t, sdk.BuilderDataQuery{ID: "c", Source: "ext.members.courses", Params: map[string]any{"course": p}})["c"]
		if len(res.Items) != 1 {
			t.Errorf("param %q: %s", p, catalogueTitles(res.Items))
		}
	}
	// The slug also matches when the stored key differs.
	if res := optionsFor(t, sdk.BuilderDataQuery{ID: "c", Source: "ext.members.courses", Params: map[string]any{"course": "bravo"}})["c"]; catalogueTitles(res.Items) != "Bravo" {
		t.Errorf("slug: %s", catalogueTitles(res.Items))
	}
	if res := optionsFor(t, sdk.BuilderDataQuery{ID: "c", Source: "ext.members.courses", Params: map[string]any{"course": "delta"}})["c"]; len(res.Items) != 0 {
		t.Errorf("unmapped course listed: %s", catalogueTitles(res.Items))
	}
}

func TestCoursesSourceErrorFailsOnlyItsRequest(t *testing.T) {
	h := catalogueHost(t, `{"courses_enabled":"on"}`)
	h.db[sqlCatalogue] = func([]any) (string, int64, error) { return "", 0, errors.New("down") }
	useTierList(h, []tier{{Slug: "pro", Name: "Pro"}})
	h.db[sqlCourseOptions] = func([]any) (string, int64, error) { return `[]`, 0, nil }
	got := optionsFor(t,
		sdk.BuilderDataQuery{ID: "c", Source: "ext.members.courses"},
		sdk.BuilderDataQuery{ID: "a", Source: "ext.members.access_options", Limit: 10})
	if got["c"].Error != "unavailable" || len(got["c"].Items) != 0 {
		t.Fatalf("courses: %+v", got["c"])
	}
	if got["a"].Error != "" || len(got["a"].Items) < 2 {
		t.Fatalf("access_options: %+v", got["a"])
	}
}

func TestCourseCatalogueSection(t *testing.T) {
	items := []map[string]any{
		{"title": "<b>Alpha</b>", "url": "/courses/alpha", "cover": "/media/a.jpg", "level": "Beginner", "length": "3 hours", "lessons": "4", "price": ""},
		{"title": "Bravo", "url": "/courses/bravo", "cover": "", "level": "", "length": "", "lessons": "0", "price": "Free"},
	}
	out := renderSection(t, "members_course_catalogue", map[string]any{"items": items})
	for _, want := range []string{
		`<img src="/media/a.jpg" alt="">`, `<a href="/courses/alpha">&lt;b&gt;Alpha&lt;/b&gt;</a>`, `4 lessons · 3 hours`, `<p>Beginner</p>`,
		`<span class="hm-crs-price__amount">Free</span>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	if strings.Count(out, "<img") != 1 || strings.Count(out, "hm-crs-price__amount") != 1 {
		t.Errorf("empty cover or price rendered: %s", out)
	}
}

func TestCatalogueGuardWords(t *testing.T) {
	assertGuardWords(t, sqlCatalogue)
}
