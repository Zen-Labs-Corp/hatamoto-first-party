package main

import (
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var learnGate = map[string]any{"level": "tiers", "tiers": []any{"enrolled"}}

// learnLessons: course c1 has a1 (preview), a2 and a3 (locked) in two modules,
// course c2 has b1.
func learnLessons() []map[string]any {
	l := func(id, parent, module, at string, attrs map[string]any) map[string]any {
		attrs["module"] = module
		return map[string]any{"id": id, "slug": id, "name": "Lesson " + id, "parent_id": parent, "attributes": attrs,
			"path": "/courses/" + parent + "/" + id, "published_at": at}
	}
	return []map[string]any{
		l("b1", "c2", "X", "2024-01-01", map[string]any{"access": learnGate}),
		l("a3", "c1", "Two", "2024-01-03", map[string]any{"access": learnGate}),
		l("a1", "c1", "One", "2024-01-01", map[string]any{"preview": true}),
		l("a2", "c1", "One", "2024-01-02", map[string]any{"access": learnGate}),
	}
}

// learnHost serves the lesson list and, when viewer is set, the viewer query.
func learnHost(t *testing.T, viewerCell string) (*fakeHost, map[string]string) {
	t.Helper()
	h, m := site(t)
	m.members = append(m.members, &memberRow{ID: 1, Email: "ada@example.com", Status: "active", Created: t0, LastActive: t0})
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnEntitiesList {
			return inner(fn, args, out)
		}
		return jsonInto(mustJSON(map[string]any{"items": learnLessons(), "next_cursor": nil}), out)
	}
	t.Cleanup(func() { callHost = inner })
	h.db[sqlCourseViewer] = func([]any) (string, int64, error) { return viewerCell, 0, nil }
	raw, _, err := createSession(1)
	if err != nil {
		t.Fatal(err)
	}
	return h, map[string]string{"s": raw}
}

func learnMember(t *testing.T, cookies map[string]string) *session {
	t.Helper()
	sess, err := lookupSession(cookies["s"])
	if err != nil || sess == nil {
		t.Fatalf("session %v %v", sess, err)
	}
	return sess
}

func itemsOf(c map[string]any) []map[string]any {
	var out []map[string]any
	for _, m := range c["modules"].([]map[string]any) {
		out = append(out, m["lessons"].([]map[string]any)...)
	}
	return out
}

func TestCoursePageSignedOut(t *testing.T) {
	h, _ := learnHost(t, "{}")
	before := len(h.dbCalls())
	typ, c, ok := coursePage(sdk.PageContext{Entity: &sdk.EntitySummary{ID: "c1", SchemaSlug: "course"}}, nil)
	if !ok || typ != outlineType {
		t.Fatalf("%q %v", typ, ok)
	}
	if len(h.dbCalls()) != before {
		t.Fatal("signed out visitor costs a query")
	}
	items := itemsOf(c)
	if len(items) != 3 {
		t.Fatalf("lessons of another course leaked: %v", items)
	}
	if items[0]["state"] != "Free preview" || items[1]["state"] != "Locked" || items[2]["state"] != "Locked" {
		t.Fatalf("states %v", items)
	}
	if _, has := c["progress"]; has {
		t.Fatal("progress for a visitor")
	}
	if len(c["modules"].([]map[string]any)) != 2 {
		t.Fatalf("modules %v", c["modules"])
	}
}

func TestCoursePageEnrolledAndElsewhere(t *testing.T) {
	_, cookies := learnHost(t, `{"enrolled":true,"done":["a1","gone"]}`)
	sess := learnMember(t, cookies)
	_, c, ok := coursePage(sdk.PageContext{Entity: &sdk.EntitySummary{ID: "c1", SchemaSlug: "course"}}, sess)
	if !ok || c["progress"] != "1 of 3 lessons done" {
		t.Fatalf("%v %v", ok, c)
	}
	if items := itemsOf(c); items[0]["state"] != "Done" || items[1]["state"] != "" || items[2]["state"] != "" {
		t.Fatalf("states %v", items)
	}

	_, cookies = learnHost(t, `{"enrolled":false,"done":["a1"]}`)
	_, c, ok = coursePage(sdk.PageContext{Entity: &sdk.EntitySummary{ID: "c1", SchemaSlug: "course"}}, learnMember(t, cookies))
	if !ok {
		t.Fatal("not ok")
	}
	if _, has := c["progress"]; has {
		t.Fatal("progress for a member who is not enrolled")
	}
	if items := itemsOf(c); items[0]["state"] != "Free preview" || items[1]["state"] != "Locked" {
		t.Fatalf("states %v", items)
	}
}

func TestLessonPagePlayer(t *testing.T) {
	_, cookies := learnHost(t, `{"enrolled":true,"done":["a1"]}`)
	sess := learnMember(t, cookies)
	typ, c, ok := coursePage(sdk.PageContext{Entity: &sdk.EntitySummary{ID: "a2", SchemaSlug: "lesson"}}, sess)
	if !ok || typ != playerType {
		t.Fatalf("%q %v", typ, ok)
	}
	want := map[string]any{"position": "2 / 3", "lesson": "a2", "can_complete": true, "done": false, "csrf": sess.CSRF,
		"prev": "/courses/c1/a1", "prev_title": "Lesson a1", "next": "/courses/c1/a3", "next_title": "Lesson a3",
		"progress": "1 of 3 lessons done"}
	for k, w := range want {
		if c[k] != w {
			t.Errorf("%s = %v, want %v", k, c[k], w)
		}
	}
	// First lesson: no prev; done.
	_, c, _ = coursePage(sdk.PageContext{Entity: &sdk.EntitySummary{ID: "a1", SchemaSlug: "lesson"}}, sess)
	if _, has := c["prev"]; has || c["done"] != true || c["next"] != "/courses/c1/a2" {
		t.Fatalf("first lesson %v", c)
	}
	// Not enrolled: outline and links, no form fields.
	_, cookies = learnHost(t, `{"enrolled":false,"done":[]}`)
	_, c, ok = coursePage(sdk.PageContext{Entity: &sdk.EntitySummary{ID: "a1", SchemaSlug: "lesson"}}, learnMember(t, cookies))
	if !ok || c["can_complete"] != false || c["csrf"] != nil || c["done"] != nil {
		t.Fatalf("visitor player %v", c)
	}
	// A lesson the list does not know leaves the page alone.
	if _, _, ok := coursePage(sdk.PageContext{Entity: &sdk.EntitySummary{ID: "nope", SchemaSlug: "lesson"}}, nil); ok {
		t.Fatal("unknown lesson")
	}
}

func TestCoursePageOtherEntriesMakeNoCall(t *testing.T) {
	h, _ := learnHost(t, "{}")
	n := len(h.calls)
	for _, e := range []*sdk.EntitySummary{nil, {ID: "p", SchemaSlug: "post"}} {
		if _, _, ok := coursePage(sdk.PageContext{Entity: e}, nil); ok {
			t.Fatal("block for a post")
		}
	}
	if len(h.calls) != n {
		t.Fatal("host call for another schema")
	}
}

func TestCourseViewerGuardWords(t *testing.T) {
	assertGuardWords(t, sqlCourseViewer)
}

func TestPlaceCourseBlock(t *testing.T) {
	content := map[string]any{"k": 1}
	enrol := sdk.Block{ID: "e", Type: enrolType, Content: map[string]any{"price": "x"}}
	ids := func(p sdk.PageContext) string {
		var s []string
		for _, b := range p.Blocks {
			s = append(s, b.ID+":"+b.Type)
		}
		return strings.Join(s, ",")
	}
	in := sdk.PageContext{Blocks: []sdk.Block{{ID: "h", Type: "hero"}, {ID: "o", Type: outlineType, Title: "T"}, enrol}}
	snapshot := append([]sdk.Block(nil), in.Blocks...)
	if out := placeCourseBlock(in, outlineType, content); ids(out) != "h:hero,o:members_course_outline,e:members_course_enrol" || out.Blocks[1].Title != "T" || out.Blocks[1].Content["k"] != 1 {
		t.Fatalf("own type: %s", ids(out))
	}
	if !reflect.DeepEqual(in.Blocks, snapshot) {
		t.Fatal("input changed")
	}
	in = sdk.PageContext{Blocks: []sdk.Block{{ID: "h", Type: "hero"}, enrol, {ID: "f", Type: "footer"}}}
	out := placeCourseBlock(in, playerType, content)
	if ids(out) != "h:hero,members-course:members_course_player,e:members_course_enrol,f:footer" || !reflect.DeepEqual(out.Blocks[2], enrol) {
		t.Fatalf("before enrol: %s", ids(out))
	}
	in = sdk.PageContext{Blocks: []sdk.Block{{ID: "h", Type: "hero"}, {ID: "a", Type: "slot", Fields: map[string]any{"anchor": "members"}}}}
	if out := placeCourseBlock(in, outlineType, content); ids(out) != "h:hero,a:members_course_outline" {
		t.Fatalf("anchor: %s", ids(out))
	}
	in = sdk.PageContext{Blocks: []sdk.Block{{ID: "h", Type: "hero"}}}
	if out := placeCourseBlock(in, outlineType, content); ids(out) != "h:hero,members-course:members_course_outline" || len(in.Blocks) != 1 {
		t.Fatalf("append: %s", ids(out))
	}
}
