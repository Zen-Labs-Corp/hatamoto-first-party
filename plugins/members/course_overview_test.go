package main

import (
	"errors"
	"strings"
	"testing"
)

func newOverview(t *testing.T) (*courseAdmin, *[]any) {
	t.Helper()
	a := newCourseAdmin(t, `{}`, true)
	a.lists["lesson"] = []map[string]any{
		{"id": "l1", "slug": "one", "name": "One", "parent_id": "c1", "path": "/courses/basics/one"},
		{"id": "l2", "slug": "two", "name": "Two", "parent_id": "c1", "path": "/courses/basics/two", "published_at": "2026-01-02T00:00:00Z"},
	}
	a.h.db[sqlOverviewCourses] = func([]any) (string, int64, error) {
		return `[{"id":4,"title":"Basics","entity_id":"c1"},{"id":5,"title":"More","entity_id":"c2"}]`, 0, nil
	}
	var totalsArgs []any
	a.h.db[sqlOverviewTotals] = func(x []any) (string, int64, error) {
		totalsArgs = x
		return `{"enrolled_30d":6,"enrolments":8,"finished":2,"revenue":[{"currency":"EUR","amount":17800}]}`, 0, nil
	}
	a.h.db[sqlOverviewLessons] = func([]any) (string, int64, error) {
		return `[{"n":1,"students":3},{"n":2,"students":2}]`, 0, nil
	}
	return a, &totalsArgs
}

var overviewQuery = map[string][]string{"view": {"overview"}}

func TestCourseOverviewOwner(t *testing.T) {
	_, args := newOverview(t)
	code, out := callCourse(t, "GET", "/admin/courses", asOwner, overviewQuery, "")
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	c := out["course"].(map[string]any)
	if c["title"] != "Basics" || c["enrolled_30d"] != float64(6) || c["finished_pct"] != float64(25) {
		t.Fatalf("course %v", c)
	}
	rev := c["revenue"].([]any)[0].(map[string]any)
	if rev["currency"] != "EUR" || rev["amount"] != float64(17800) {
		t.Fatalf("revenue %v", rev)
	}
	ls := c["lessons"].([]any)
	if len(ls) != 2 || ls[0].(map[string]any)["students"] != float64(3) || ls[1].(map[string]any)["title"] != "Two" {
		t.Fatalf("lessons %v", ls)
	}
	if len(out["courses"].([]any)) != 2 || (*args)[0] != float64(4) || !strings.HasPrefix((*args)[1].(string), "2026-12-02") {
		t.Fatalf("courses %v args %v", out["courses"], *args)
	}
	code, out = callCourse(t, "GET", "/admin/courses", asOwner, map[string][]string{"view": {"overview"}, "course": {"5"}}, "")
	if c := out["course"].(map[string]any); code != 200 || c["title"] != "More" {
		t.Fatalf("pick %d %v", code, out)
	}
	if code, _ := callCourse(t, "GET", "/admin/courses", asOwner, map[string][]string{"view": {"overview"}, "course": {"9"}}, ""); code != 404 {
		t.Fatalf("unknown course %d", code)
	}
	if code, _ := callCourse(t, "GET", "/admin/courses", asOwner, map[string][]string{"view": {"overview"}, "course": {"x"}}, ""); code != 400 {
		t.Fatalf("bad course %d", code)
	}
}

func TestCourseOverviewEditorRefused(t *testing.T) {
	a, _ := newOverview(t)
	if code, _ := callCourse(t, "GET", "/admin/courses", asEditor, overviewQuery, ""); code != 403 {
		t.Fatalf("editor %d", code)
	}
	if a.sqlSeen(sqlOverviewTotals) || a.sqlSeen(sqlOverviewCourses) {
		t.Fatal("a refused request reached the database")
	}
	if code, _ := callCourse(t, "GET", "/admin/courses", asEditor, nil, ""); code != 200 {
		t.Fatalf("plain list as editor %d", code)
	}
}

func TestCourseOverviewNoCourses(t *testing.T) {
	a, _ := newOverview(t)
	a.h.db[sqlOverviewCourses] = func([]any) (string, int64, error) { return `[]`, 0, nil }
	code, out := callCourse(t, "GET", "/admin/courses", asOwner, overviewQuery, "")
	if _, has := out["course"]; code != 200 || has || len(out["courses"].([]any)) != 0 {
		t.Fatalf("%d %v", code, out)
	}
}

func TestCourseOverviewLessonErrorLeavesLessonsOut(t *testing.T) {
	a, _ := newOverview(t)
	a.listErr = errors.New("host down")
	code, out := callCourse(t, "GET", "/admin/courses", asOwner, overviewQuery, "")
	c := out["course"].(map[string]any)
	if _, has := c["lessons"]; code != 200 || has || c["enrolled_30d"] != float64(6) {
		t.Fatalf("%d %v", code, out)
	}
}
