package main

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

type completeFixture struct {
	h       *fakeHost
	m       *model
	cookies map[string]string
	inserts [][]any
	n       int64 // rows the insert reports
	enrol   func(a []any) (string, error)
}

func newComplete(t *testing.T) *completeFixture {
	t.Helper()
	h, m := site(t)
	h.settings = `{"courses_enabled":"on"}`
	m.members = append(m.members, &memberRow{ID: 1, Email: "ada@example.com", Status: "active", Created: t0, LastActive: t0})
	f := &completeFixture{h: h, m: m, n: 1, enrol: yes}
	h.db[sqlCourseEnrolled] = func(a []any) (string, int64, error) { s, err := f.enrol(a); return s, 0, err }
	h.db[sqlProgressInsert] = func(a []any) (string, int64, error) {
		f.inserts = append(f.inserts, a)
		return "", f.n, nil
	}
	h.entities = append(h.entities,
		map[string]any{"id": "l1", "schema_slug": "lesson", "status": "published", "parent_id": "c1", "path": "/courses/a/a-one", "url": "https://site.example/courses/a/a-one"},
		map[string]any{"id": "l2", "schema_slug": "lesson", "status": "published", "parent_id": "c2", "path": "/courses/b/b-one"},
		map[string]any{"id": "d1", "schema_slug": "lesson", "status": "draft", "parent_id": "c1", "path": "/courses/a/d"},
		map[string]any{"id": "p1", "schema_slug": "post", "status": "published", "path": "/posts/p"},
		map[string]any{"id": "o1", "schema_slug": "lesson", "status": "published", "path": "/courses/a/o"})
	raw, _, err := createSession(1)
	if err != nil {
		t.Fatal(err)
	}
	f.cookies = map[string]string{"s": raw}
	return f
}

func (f *completeFixture) complete(lesson string, mod func(*sdk.HTTPRequest, url.Values)) sdk.HTTPResponse {
	vals := url.Values{"lesson": {lesson}, "csrf": {f.m.sessions[0].CSRF}}
	r := formReq("/complete", vals, f.cookies)
	r.Headers["origin"] = "https://site.example"
	if mod != nil {
		mod(&r, vals)
		r.Body = vals.Encode()
	}
	return do(r)
}

func (f *completeFixture) execs() int { return len(f.h.callsOf(sdk.FnDBExec)) }

func TestCompleteTicksOnceAndLogsOneEvent(t *testing.T) {
	f := newComplete(t)
	res := f.complete("l1", nil)
	if res.Status != 303 || loc(res) != "/courses/a/a-one" {
		t.Fatalf("%d %q", res.Status, loc(res))
	}
	if len(f.inserts) != 1 || f.inserts[0][0] != float64(1) || f.inserts[0][1] != "l1" || f.inserts[0][2] != "c1" {
		t.Fatalf("inserts %v", f.inserts)
	}
	if len(f.m.events) != 1 || f.m.events[0].Kind != "complete" || f.m.events[0].Ref != "l1" {
		t.Fatalf("events %+v", f.m.events)
	}
	// The second tick changes no row: no event, same answer.
	f.n = 0
	res = f.complete("l1", nil)
	if res.Status != 303 || loc(res) != "/courses/a/a-one" || len(f.m.events) != 1 {
		t.Fatalf("second tick: %d %q events %d", res.Status, loc(res), len(f.m.events))
	}
	assertNoSecrets(t, f.h.logs, f.cookies["s"], f.m.sessions[0].CSRF)
}

func TestCompleteRefusals(t *testing.T) {
	cases := []struct {
		name   string
		lesson string
		mod    func(*sdk.HTTPRequest, url.Values)
		enrol  func(a []any) (string, error)
		want   int
	}{
		{"signed out", "l1", func(r *sdk.HTTPRequest, _ url.Values) { r.Cookies = nil }, nil, 403},
		{"missing csrf", "l1", func(_ *sdk.HTTPRequest, v url.Values) { v.Del("csrf") }, nil, 403},
		{"wrong csrf", "l1", func(_ *sdk.HTTPRequest, v url.Values) { v.Set("csrf", "nope") }, nil, 403},
		{"other origin", "l1", func(r *sdk.HTTPRequest, _ url.Values) { r.Headers["origin"] = "https://evil.example" }, nil, 403},
		{"other referer", "l1", func(r *sdk.HTTPRequest, _ url.Values) {
			delete(r.Headers, "origin")
			r.Headers["referer"] = "https://evil.example/x"
		}, nil, 403},
		{"not enrolled", "l1", nil, no, 403},
		{"course of another enrolment", "l2", nil, func(a []any) (string, error) {
			return map[bool]string{true: "true", false: "false"}[a[1] == "c1"], nil
		}, 403},
		{"not a lesson", "p1", nil, nil, 404},
		{"draft", "d1", nil, nil, 404},
		{"no parent", "o1", nil, nil, 404},
		{"unknown", "zzz", nil, nil, 404},
		{"bad id", "x/../y", nil, nil, 400},
	}
	for _, c := range cases {
		f := newComplete(t)
		if c.enrol != nil {
			f.enrol = c.enrol
		}
		before := f.execs()
		if res := f.complete(c.lesson, c.mod); res.Status != c.want {
			t.Errorf("%s: status %d, want %d", c.name, res.Status, c.want)
		}
		if f.execs() != before || len(f.inserts) != 0 {
			t.Errorf("%s: wrote", c.name)
		}
	}
}

func TestCompleteSameSiteIsLenientWhereItCannotRun(t *testing.T) {
	f := newComplete(t)
	noHeaders := func(r *sdk.HTTPRequest, _ url.Values) { delete(r.Headers, "origin") }
	if res := f.complete("l1", noHeaders); res.Status != 303 {
		t.Fatalf("no origin: %d", res.Status)
	}
	// A bare-path entity url (core knows no public origin) skips the host check.
	other := func(r *sdk.HTTPRequest, _ url.Values) { r.Headers["origin"] = "https://elsewhere.example" }
	if res := f.complete("l2", other); res.Status != 303 {
		t.Fatalf("bare path: %d", res.Status)
	}
	// www and port do not matter.
	www := func(r *sdk.HTTPRequest, _ url.Values) { r.Headers["origin"] = "https://www.site.example:8443" }
	if res := f.complete("l1", www); res.Status != 303 {
		t.Fatalf("www: %d", res.Status)
	}
}

func TestCompleteCoursesOffAnd503(t *testing.T) {
	f := newComplete(t)
	f.h.settings = `{"courses_enabled":"off"}`
	f.h.calls = nil
	if res := f.complete("l1", nil); res.Status != 404 {
		t.Fatalf("off: %d", res.Status)
	}
	if len(f.h.dbCalls()) != 0 || len(f.h.callsOf(sdk.FnEntitiesGet)) != 0 {
		t.Fatalf("calls while off: %v", callNames(f.h))
	}
	f.h.settings = `{"courses_enabled":"on"}`
	f.h.hostErr[sdk.FnSettingsGet] = errors.New("down")
	if res := f.complete("l1", nil); res.Status != 503 {
		t.Fatalf("settings error: %d", res.Status)
	}
	delete(f.h.hostErr, sdk.FnSettingsGet)
	f.enrol = func([]any) (string, error) { return "", errors.New("down") }
	if res := f.complete("l1", nil); res.Status != 503 || len(f.inserts) != 0 {
		t.Fatalf("enrolment error: %d", res.Status)
	}
}

func TestProgressInsertGuardWords(t *testing.T) {
	assertGuardWords(t, sqlProgressInsert)
}

// A tick keeps the course of the first tick, so the reads must not filter
// ticks by course: a lesson moved to another course stays ticked.
func TestProgressReadsIgnoreCourse(t *testing.T) {
	for name, q := range map[string]string{"viewer": sqlCourseViewer, "account": sqlMyCourses} {
		if strings.Contains(q, "p.course_id") {
			t.Errorf("%s query filters ticks by course", name)
		}
	}
}
