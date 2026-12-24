package main

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

type courseAdmin struct {
	*courseFixture
	enrols  [][]any
	revoked map[string]bool
	events  [][]any
}

func newCourseAdmin(t *testing.T, cfg string, flag bool) *courseAdmin {
	t.Helper()
	f := newCourseFixture(t)
	a := &courseAdmin{courseFixture: f, revoked: map[string]bool{}}
	m := f.h.useModel()
	m.members = append(m.members, &memberRow{ID: 1, Email: "ada@example.com", Status: "active"})
	useClock(t, t0)
	f.h.settings = cfg
	if flag {
		f.h.kv[coursesOnKey] = "1"
	}
	f.lists["course"] = []map[string]any{{"id": "c1", "slug": "basics", "name": "Basics"}}
	f.h.db[sqlAdminCourses] = func([]any) (string, int64, error) {
		return `[{"id":4,"key":"basics","title":"Basics","slug":"basics","open":true,"lessons":3,"previews":1,"students":2}]`, 0, nil
	}
	f.h.db[sqlCourseOpen] = func(a []any) (string, int64, error) {
		if argInt(a, 0) != 4 {
			return "", 0, nil
		}
		return "", 1, nil
	}
	f.h.db[sqlStudents] = func(a []any) (string, int64, error) { return `[]`, 0, nil }
	f.h.db[sqlEnrol] = func(args []any) (string, int64, error) {
		a.enrols = append(a.enrols, args)
		if argInt(args, 1) != 4 {
			return `[]`, 0, nil
		}
		return `["basics"]`, 0, nil
	}
	f.h.db[sqlRevoke] = func(args []any) (string, int64, error) {
		k := fmt.Sprint(argInt(args, 0))
		if a.revoked[k] || k != "9" {
			return "", 0, nil
		}
		a.revoked[k] = true
		return "", 1, nil
	}
	f.h.db[sqlInsertEvent] = func(args []any) (string, int64, error) {
		a.events = append(a.events, args)
		return "", 1, nil
	}
	return a
}

func (a *courseAdmin) sqlSeen(sql string) bool {
	for _, c := range a.h.calls {
		if c.sql == sql {
			return true
		}
	}
	return false
}

var courseRoutes = []struct{ method, pattern, body string }{
	{"GET", "/admin/courses", ""},
	{"POST", "/admin/courses/{id}", `{"open":false}`},
	{"GET", "/admin/courses/students", ""},
	{"POST", "/admin/courses/enrol", `{"email":"ada@example.com","course_id":4}`},
	{"POST", "/admin/courses/enrolments/{id}/revoke", ""},
}

func callCourse(t *testing.T, method, pattern string, user *sdk.HTTPUser, query map[string][]string, body string) (int, map[string]any) {
	t.Helper()
	return adminCall(t, method, pattern, map[string]string{"id": "4"}, user, query, body)
}

func TestCourseAdminRoles(t *testing.T) {
	for _, u := range []*sdk.HTTPUser{nil, {ID: "u", Role: "member"}} {
		a := newCourseAdmin(t, `{}`, true)
		for _, r := range courseRoutes {
			if code, _ := callCourse(t, r.method, r.pattern, u, nil, r.body); code != 403 {
				t.Errorf("%s %s as %v: %d", r.method, r.pattern, u, code)
			}
		}
		if a.sqlSeen(sqlAdminCourses) || len(a.enrols) != 0 {
			t.Error("a refused request reached the database")
		}
	}
	newCourseAdmin(t, `{}`, true)
	for _, r := range courseRoutes {
		if code, _ := callCourse(t, r.method, r.pattern, asEditor, nil, r.body); code == 403 {
			t.Errorf("%s %s as editor: %d", r.method, r.pattern, code)
		}
	}
}

func TestCourseAdminOffAnswersNotFound(t *testing.T) {
	a := newCourseAdmin(t, `{"courses_enabled":"off"}`, true)
	for _, r := range courseRoutes {
		if code, _ := callCourse(t, r.method, r.pattern, asOwner, nil, r.body); code != 404 {
			t.Errorf("%s %s: %d", r.method, r.pattern, code)
		}
	}
	if len(a.listed) != 0 || a.sqlSeen(sqlAdminCourses) || a.sqlSeen(sqlEnrol) || a.sqlSeen(sqlRevoke) || a.sqlSeen(sqlCourseOpen) || a.sqlSeen(sqlStudents) {
		t.Fatal("course code ran while off")
	}
}

func TestCourseAdminAutoSyncsOnFirstOpen(t *testing.T) {
	a := newCourseAdmin(t, `{}`, false)
	code, out := callCourse(t, "GET", "/admin/courses", asOwner, nil, "")
	if code != 200 || len(a.listed) == 0 || a.h.kv[coursesOnKey] != "1" || out["enabled"] != true || out["mode"] != "auto" {
		t.Fatalf("%d %v listed %v kv %v", code, out, a.listed, a.h.kv)
	}
	if cs, _ := out["courses"].([]any); len(cs) != 1 || out["mail"] != "site" || out["sender_set"] != false || out["stripe_ready"] != false {
		t.Fatalf("reply %v", out)
	}
	// With the flag set the next open does not list entries again, ?refresh=1 does.
	a.listed = nil
	callCourse(t, "GET", "/admin/courses", asOwner, nil, "")
	for _, schema := range a.listed { // only the lesson check reads entries
		if schema != lessonSchema {
			t.Fatalf("synced again: %v", a.listed)
		}
	}
	a.listed = nil
	callCourse(t, "GET", "/admin/courses", asOwner, map[string][]string{"refresh": {"1"}}, "")
	if len(a.listed) <= 1 {
		t.Fatal("refresh did not sync")
	}
}

func TestCourseAdminAutoWithoutCoursesIsNotFound(t *testing.T) {
	a := newCourseAdmin(t, `{}`, false)
	a.lists["course"] = nil
	if code, _ := callCourse(t, "GET", "/admin/courses", asOwner, nil, ""); code != 404 || len(a.listed) == 0 {
		t.Fatalf("%d listed %v", code, a.listed)
	}
}

func TestCourseAdminAutoWithoutCoursesSyncsOnce(t *testing.T) {
	a := newCourseAdmin(t, `{}`, false)
	a.lists["course"] = nil
	callCourse(t, "GET", "/admin/courses", asOwner, nil, "")
	a.listed = nil
	a.h.calls = nil
	if code, _ := callCourse(t, "GET", "/admin/courses", asOwner, nil, ""); code != 404 || len(a.listed) != 0 {
		t.Fatalf("%d listed %v", code, a.listed)
	}
	for _, c := range a.h.calls {
		if c.sql != "" {
			t.Fatalf("second open ran SQL %q", c.sql)
		}
	}
}

func TestCourseAdminOpenToggle(t *testing.T) {
	newCourseAdmin(t, `{}`, true)
	if code, _ := callCourse(t, "POST", "/admin/courses/{id}", asEditor, nil, `{"open":false}`); code != 200 {
		t.Fatalf("open: %d", code)
	}
	if code, _ := adminPost(t, "/admin/courses/{id}", map[string]string{"id": "5"}, asEditor, `{"open":true}`); code != 404 {
		t.Fatalf("unknown: %d", code)
	}
	for _, body := range []string{`{}`, `{"open":"yes"}`, `{"open":true,"x":1}`} {
		if code, _ := callCourse(t, "POST", "/admin/courses/{id}", asEditor, nil, body); code != 400 {
			t.Errorf("%s: %d", body, code)
		}
	}
}

func TestCourseAdminStudentsEscapesSearch(t *testing.T) {
	a := newCourseAdmin(t, `{}`, true)
	var args []any
	a.h.db[sqlStudents] = func(x []any) (string, int64, error) { args = x; return `[{"id":1,"active":true}]`, 0, nil }
	code, out := callCourse(t, "GET", "/admin/courses/students", asEditor, map[string][]string{"q": {"50%_off"}, "course": {"4"}}, "")
	if code != 200 || args[0] != `%50\%\_off%` || args[1] != float64(4) || len(out["students"].([]any)) != 1 {
		t.Fatalf("%d %v args %v", code, out, args)
	}
	if code, _ := callCourse(t, "GET", "/admin/courses/students", asEditor, map[string][]string{"course": {"x"}}, ""); code != 400 {
		t.Fatalf("bad course: %d", code)
	}
	if code, _ := callCourse(t, "GET", "/admin/courses/students", asEditor, map[string][]string{"q": {strings.Repeat("a", 101)}}, ""); code != 400 {
		t.Fatalf("long q: %d", code)
	}
}

func TestCourseAdminEnrol(t *testing.T) {
	a := newCourseAdmin(t, `{}`, true)
	code, out := callCourse(t, "POST", "/admin/courses/enrol", asEditor, nil, `{"email":"nobody@example.com","course_id":4}`)
	if code != 404 || out["error"] != "No member with that address. Add them under Members first." || len(a.enrols) != 0 {
		t.Fatalf("unknown member: %d %v", code, out)
	}
	if code, _ := callCourse(t, "POST", "/admin/courses/enrol", asEditor, nil, `{"email":"ada@example.com","course_id":4,"until":"2027-02-30"}`); code != 400 {
		t.Fatalf("bad until: %d", code)
	}
	for _, body := range []string{`{"email":"ada@example.com","course_id":4,"until":"2020-01-01"}`, `{"email":"ada@example.com","course_id":4,"x":1}`, `{"email":"nope","course_id":4}`, `{"email":"ada@example.com"}`} {
		if code, _ := callCourse(t, "POST", "/admin/courses/enrol", asEditor, nil, body); code != 400 {
			t.Errorf("%s: %d", body, code)
		}
	}
	if len(a.enrols) != 0 {
		t.Fatal("a refused enrolment was inserted")
	}
	if code, _ := callCourse(t, "POST", "/admin/courses/enrol", asEditor, nil, `{"email":" Ada@Example.com ","course_id":9}`); code != 404 || len(a.events) != 0 {
		t.Fatalf("unknown course: %d, %d events", code, len(a.events))
	}
	a.enrols = nil
	if code, _ := callCourse(t, "POST", "/admin/courses/enrol", asEditor, nil, `{"email":" Ada@Example.com ","course_id":4,"until":"2027-03-05"}`); code != 200 {
		t.Fatalf("enrol: %d", code)
	}
	if len(a.enrols) != 1 || a.enrols[0][0] != float64(1) || a.enrols[0][1] != float64(4) || a.enrols[0][3] != "2027-03-05T23:59:59Z" {
		t.Fatalf("insert args %v", a.enrols)
	}
	if len(a.events) != 1 || a.events[0][1] != "enrol" || a.events[0][2] != "basics" {
		t.Fatalf("events %v", a.events)
	}
	a.enrols = nil
	callCourse(t, "POST", "/admin/courses/enrol", asEditor, nil, `{"email":"ada@example.com","course_id":4}`)
	if a.enrols[0][3] != nil {
		t.Fatalf("no date must mean no end: %v", a.enrols[0][3])
	}
}

func TestCourseAdminRevoke(t *testing.T) {
	newCourseAdmin(t, `{}`, true)
	pv := map[string]string{"id": "9"}
	if code, _ := adminPost(t, "/admin/courses/enrolments/{id}/revoke", pv, asEditor, ""); code != 200 {
		t.Fatalf("first: %d", code)
	}
	if code, _ := adminPost(t, "/admin/courses/enrolments/{id}/revoke", pv, asEditor, ""); code != 404 {
		t.Fatalf("second: %d", code)
	}
	if code, _ := adminPost(t, "/admin/courses/enrolments/{id}/revoke", map[string]string{"id": "x"}, asEditor, ""); code != 400 {
		t.Fatalf("bad id: %d", code)
	}
}

func TestCourseAdminDatabaseErrorHidesSQL(t *testing.T) {
	a := newCourseAdmin(t, `{}`, true)
	boom := func([]any) (string, int64, error) {
		return "", 0, &sdk.HostError{Code: sdk.ErrInternal, Message: "relation course_map secret"}
	}
	for _, s := range []string{sqlAdminCourses, sqlCourseOpen, sqlStudents, sqlEnrol, sqlRevoke} {
		a.h.db[s] = boom
	}
	for _, r := range courseRoutes {
		res, _ := serve(sdk.HTTPRequest{Method: r.method, Pattern: r.pattern, PathValues: map[string]string{"id": "4"}, User: asEditor, Body: r.body,
			Headers: map[string]string{"content-type": "application/json"}})
		if res.Status != http.StatusServiceUnavailable || strings.Contains(res.Body, "secret") || strings.Contains(res.Body, "course_map") {
			t.Errorf("%s %s: %d %s", r.method, r.pattern, res.Status, res.Body)
		}
	}
	assertNoSecrets(t, a.h.logs)
}

func TestCourseAdminSyncErrorStillServes(t *testing.T) {
	a := newCourseAdmin(t, `{"courses_enabled":"on"}`, false)
	a.listErr = errors.New("down")
	if code, _ := callCourse(t, "GET", "/admin/courses", asOwner, nil, ""); code != 200 {
		t.Fatalf("%d", code)
	}
}

func lessonWith(id string, attrs map[string]any) map[string]any {
	return map[string]any{"id": id, "slug": id, "name": id, "parent_id": "c1", "path": "/courses/basics/" + id, "attributes": attrs}
}

func TestCourseAdminLessonCheck(t *testing.T) {
	a := newCourseAdmin(t, `{}`, true)
	a.h.db[sqlAdminCourses] = func([]any) (string, int64, error) {
		return `[{"id":4,"key":"basics","title":"Basics","entity_id":"c1","price":{"amount":8900,"currency":"EUR"}}]`, 0, nil
	}
	a.lists["lesson"] = []map[string]any{
		lessonWith("open", map[string]any{}),                       // public, not a preview: counted
		lessonWith("null", map[string]any{"access": nil}),          // public: counted
		lessonWith("preview", map[string]any{"preview": true}),     // preview: not counted
		lessonWith("members", map[string]any{"access": "members"}), // gated: not counted
		{"id": "x", "slug": "x", "name": "x", "parent_id": "other", "path": "/courses/o/x", "attributes": map[string]any{}},
	}
	_, out := callCourse(t, "GET", "/admin/courses", asEditor, nil, "")
	row := out["courses"].([]any)[0].(map[string]any)
	if row["public_lessons"] != float64(2) || row["price"].(map[string]any)["amount"] != float64(8900) {
		t.Fatalf("row %v", row)
	}
}

func TestCourseAdminLessonCheckHostErrorLeavesFieldOut(t *testing.T) {
	a := newCourseAdmin(t, `{}`, true)
	a.h.db[sqlAdminCourses] = func([]any) (string, int64, error) { return `[{"id":4,"entity_id":"c1"}]`, 0, nil }
	a.listErr = errors.New("host down")
	code, out := callCourse(t, "GET", "/admin/courses", asEditor, nil, "")
	row := out["courses"].([]any)[0].(map[string]any)
	if _, has := row["public_lessons"]; code != 200 || has {
		t.Fatalf("%d %v", code, row)
	}
}
