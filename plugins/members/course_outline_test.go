package main

import (
	"reflect"
	"testing"
)

func lesson(id, parent, module string, order int, at string, attrs map[string]any) listedEntity {
	if attrs == nil {
		attrs = map[string]any{}
	}
	if module != "" {
		attrs["module"] = module
	}
	return listedEntity{ID: id, Slug: id, Name: "Lesson " + id, ParentID: parent, Attributes: attrs,
		Path: "/courses/c/" + id, PublishedAt: at, SortOrder: order}
}

func outlineIDs(o outline) []string {
	var ids []string
	for _, it := range o.Items {
		ids = append(ids, it.ID)
	}
	return ids
}

func TestOutlineOrderGroupingAndNumbers(t *testing.T) {
	ls := []listedEntity{
		lesson("x1", "other", "", 0, "2024-01-01", nil),
		lesson("b", "c1", "Two", 0, "2024-01-03", nil),
		lesson("a", "c1", "One", 0, "2024-01-02", nil),
		lesson("d", "c1", "One", 0, "2024-01-04", nil),
		lesson("e", "c1", "", 0, "2024-01-04", nil),
		lesson("z", "c1", "Two", -1, "2024-02-01", nil),
	}
	o := buildOutline(ls, "c1", viewer{}, "d")
	// sorted: z(-1), a, b, d, e (ties on date by id); modules by first appearance: Two, One, "".
	if want := []string{"z", "b", "a", "d", "e"}; !reflect.DeepEqual(outlineIDs(o), want) {
		t.Fatalf("order %v, want %v", outlineIDs(o), want)
	}
	if len(o.Modules) != 3 || o.Modules[0].Title != "Two" || o.Modules[1].Title != "One" || o.Modules[2].Title != "" {
		t.Fatalf("modules %+v", o.Modules)
	}
	for i, it := range o.Items {
		if it.N != i+1 {
			t.Fatalf("item %s numbered %d", it.ID, it.N)
		}
	}
	if o.Modules[2].Items[0].N != 5 {
		t.Fatal("numbering not continuous across modules")
	}
	if o.Cur != 3 {
		t.Fatalf("cur %d", o.Cur)
	}
	prev, next, okp, okn := o.prevNext()
	if !okp || !okn || prev.ID != "a" || next.ID != "e" {
		t.Fatalf("prev/next %v %v", prev.ID, next.ID)
	}
}

func TestOutlineStates(t *testing.T) {
	gate := map[string]any{"level": "tiers", "tiers": []any{"enrolled"}}
	ls := []listedEntity{
		lesson("p", "c1", "", 0, "1", map[string]any{"preview": true, "duration_minutes": float64(5)}),
		lesson("g", "c1", "", 0, "2", map[string]any{"access": gate}),
		lesson("open", "c1", "", 0, "3", map[string]any{"access": map[string]any{"level": "public"}}),
	}
	anon := buildOutline(ls, "c1", viewer{}, "")
	if !anon.Items[1].Locked || anon.Items[0].Locked || anon.Items[2].Locked {
		t.Fatalf("anon locks %+v", anon.Items)
	}
	if anon.Cur != -1 {
		t.Fatal("no current lesson expected")
	}
	if _, _, a, b := anon.prevNext(); a || b {
		t.Fatal("prevNext without current")
	}
	stu := buildOutline(ls, "c1", viewer{Enrolled: true, Done: map[string]bool{"g": true}}, "p")
	if stu.Items[1].Locked || !stu.Items[1].Done || stu.DoneCount != 1 || !stu.Items[0].Current {
		t.Fatalf("student %+v", stu.Items)
	}
	// Ticks never show for a viewer who is not enrolled.
	if o := buildOutline(ls, "c1", viewer{Done: map[string]bool{"g": true}}, ""); o.DoneCount != 0 {
		t.Fatal("tick for a non-student")
	}
	maps := stu.moduleMaps()[0]["lessons"].([]map[string]any)
	wantClass := []string{
		"hm-crs-outline__item hm-crs-outline__item--current hm-crs-outline__item--preview",
		"hm-crs-outline__item hm-crs-outline__item--done",
		"hm-crs-outline__item",
	}
	for i, w := range wantClass {
		if maps[i]["class"] != w {
			t.Errorf("class %d = %q, want %q", i, maps[i]["class"], w)
		}
	}
	if maps[0]["minutes"] != "5 min" || maps[1]["minutes"] != "" || maps[0]["state"] != "Free preview" || maps[1]["state"] != "Done" {
		t.Fatalf("minutes/state %v", maps)
	}
	if anon.moduleMaps()[0]["lessons"].([]map[string]any)[1]["state"] != "Locked" {
		t.Fatal("locked state text")
	}
}

func TestOutlineSkipsLessonsWithoutPath(t *testing.T) {
	bad := lesson("n", "c1", "", 0, "1", nil)
	bad.Path = ""
	odd := lesson("m", "c1", "", 0, "2", nil)
	odd.Path = "https://elsewhere.example/x"
	ok := lesson("k", "c1", "", 0, "3", nil)
	if got := outlineIDs(buildOutline([]listedEntity{bad, odd, ok}, "c1", viewer{}, "")); !reflect.DeepEqual(got, []string{"k"}) {
		t.Fatalf("got %v", got)
	}
}

func TestCourseLessonsTruncatedIsAnError(t *testing.T) {
	newFakeHost(t)
	inner := callHost
	pages := 0
	callHost = func(fn string, args, out any) error {
		if fn != "entities.list" {
			return inner(fn, args, out)
		}
		pages++
		return jsonInto(mustJSON(map[string]any{"items": []any{}, "next_cursor": "more"}), out)
	}
	t.Cleanup(func() { callHost = inner })
	if _, err := courseLessons(); err == nil {
		t.Fatal("want an error for a cut list")
	}
	if pages != outlinePages {
		t.Fatalf("%d pages", pages)
	}
	callHost = func(fn string, args, out any) error {
		return jsonInto(mustJSON(map[string]any{"items": []any{map[string]any{"id": "l1"}}, "next_cursor": nil}), out)
	}
	ls, err := courseLessons()
	if err != nil || len(ls) != 1 {
		t.Fatalf("%v %v", ls, err)
	}
}

func TestOutlineLockRules(t *testing.T) {
	str := func(s string) map[string]any { return map[string]any{"access": s} }
	lvl := func(s string) map[string]any { return map[string]any{"access": map[string]any{"level": s}} }
	ls := []listedEntity{
		lesson("mem", "c1", "", 0, "1", lvl("members")),
		lesson("smem", "c1", "", 0, "2", str("members")),
		lesson("spaid", "c1", "", 0, "3", str("paid")),
		lesson("odd", "c1", "", 0, "4", str("bogus")),
		lesson("pub", "c1", "", 0, "5", str("public")),
		lesson("none", "c1", "", 0, "6", nil),
	}
	locks := func(v viewer) string {
		s := ""
		for _, it := range buildOutline(ls, "c1", v, "").Items {
			if it.Locked {
				s += "L"
			} else {
				s += "-"
			}
		}
		return s
	}
	for name, c := range map[string]struct {
		v    viewer
		want string
	}{
		"signed out": {viewer{}, "LLLL--"},
		"member":     {viewer{Active: true}, "--LL--"},
		"student":    {viewer{Active: true, Enrolled: true}, "------"},
	} {
		if got := locks(c.v); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}
