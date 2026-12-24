package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// myCoursesBlock is what 0.1.8 added to members_account.html. Cutting it out
// gives the 0.1.7 template.
const myCoursesBlock = `{{if $c.courses}}<section class="hm-crs hm-crs-account">
<h3>My courses</h3>
{{range $c.courses}}<div>
<p><strong>{{.title}}</strong></p>
<p class="hm-crs-progress"><progress max="{{.total}}" value="{{.done}}">{{.done}} of {{.total}}</progress> <small>{{.done}} of {{.total}} lessons</small></p>
{{if .finished}}<p>Finished · <a class="hm-crs-continue" href="{{.continue_url}}">Review the course</a></p>
{{else}}<p><a class="hm-crs-continue" href="{{.continue_url}}">Continue: {{.continue_title}}</a></p>
{{end}}{{if .certificate_url}}<p><a href="{{.certificate_url}}">View certificate</a></p>
{{end}}</div>
{{end}}<form method="post" action="/p/members/prefs"><input type="hidden" name="csrf" value="{{$c.csrf}}"><input type="hidden" name="return_to" value="/account">
<label for="hm-cert-name">Name on your certificates</label>
<input id="hm-cert-name" type="text" name="name" maxlength="120" value="{{$c.name}}" autocomplete="name">
<p><button type="submit">Save</button></p></form>
</section>
{{end}}`

func TestAccountSectionWithoutCoursesIsUnchanged(t *testing.T) {
	_, _, cookies := accountSetup(t)
	out, _ := pageFilter(pageAt("/account", nil, cookies))
	content := blockOf(t, out, "members_account").Content
	if _, has := content["courses"]; has {
		t.Fatal("courses key without enrolments")
	}
	raw, err := os.ReadFile("sections/members_account.html")
	if err != nil || !strings.Contains(string(raw), myCoursesBlock) {
		t.Fatalf("block not found: %v", err)
	}
	old := filepath.Join(t.TempDir(), "members_account.html")
	if err := os.WriteFile(old, []byte(strings.Replace(string(raw), myCoursesBlock, "", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	data := map[string]any{"Content": content, "Page": map[string]any{"Path": "/account"}}
	if got, want := renderSection(t, "members_account", content), renderTemplate(t, old, "section-members_account", data); got != want {
		t.Fatalf("markup changed without courses:\n%s\n---\n%s", got, want)
	}
}

// learnAccount is a member whose enrolments the fake answers with rows.
func learnAccount(t *testing.T, rows string) *fakeHost {
	t.Helper()
	h, _ := learnHost(t, "{}")
	h.settings = `{"courses_enabled":"on"}`
	h.db[sqlMyCourses] = func([]any) (string, int64, error) { return rows, 0, nil }
	return h
}

func TestCourseAccountList(t *testing.T) {
	got := func(rows string) []map[string]any {
		learnAccount(t, rows)
		return courseAccountList(1)
	}
	two := `[{"entity_id":"c1","title":"Course one","done":["a1","gone"]},{"entity_id":"c2","title":"Course two","done":["b1"]}]`
	list := got(two)
	if len(list) != 2 {
		t.Fatalf("%v", list)
	}
	c1 := list[0]
	if c1["done"] != 1 || c1["total"] != 3 || c1["finished"] != false || c1["continue_url"] != "/courses/c1/a2" || c1["continue_title"] != "Lesson a2" {
		t.Fatalf("course one %v", c1)
	}
	c2 := list[1]
	if c2["done"] != 1 || c2["total"] != 1 || c2["finished"] != true || c2["continue_url"] != "/courses/c2/b1" || c2["continue_title"] != "Review" {
		t.Fatalf("course two %v", c2)
	}
	// A certificate shows only for the course that has one, and a malformed code is dropped.
	cert := got(`[{"entity_id":"c1","title":"One","name":"Ada","certificate":"7KQ29MXD","done":[]},{"entity_id":"c2","title":"Two","name":"Ada","certificate":"bad","done":[]}]`)
	if len(cert) != 2 || cert[0]["certificate_url"] != "/p/members/verify?c=7KQ2-9MXD" || cert[0]["member_name"] != "Ada" {
		t.Fatalf("certificate %v", cert)
	}
	if _, has := cert[1]["certificate_url"]; has {
		t.Fatalf("bad code linked: %v", cert[1])
	}
	if got(`[{"entity_id":"c9","title":"Empty","done":[]}]`) != nil {
		t.Fatal("a course without lessons is listed")
	}
	if got(`[]`) != nil {
		t.Fatal("no enrolment, still a list")
	}
}

func TestCourseAccountListCosts(t *testing.T) {
	h := learnAccount(t, `[]`)
	h.calls = nil
	courseAccountList(1)
	if len(h.callsOf(sdk.FnEntitiesList)) != 0 {
		t.Fatal("lesson list read without an enrolment")
	}
	h.settings = `{"courses_enabled":"off"}`
	h.calls = nil
	if courseAccountList(1) != nil || len(h.dbCalls()) != 0 {
		t.Fatalf("courses off: %v", callNames(h))
	}
	h.settings = `{}`
	h.calls = nil
	if courseAccountList(1) != nil || len(h.dbCalls()) != 0 {
		t.Fatalf("auto without flag: %v", callNames(h))
	}
	h.settings = `{"courses_enabled":"on"}`
	h.db[sqlMyCourses] = func([]any) (string, int64, error) { return "", 0, errors.New("down") }
	if courseAccountList(1) != nil {
		t.Fatal("error not failed open")
	}
}

func TestAccountPageShowsMyCourses(t *testing.T) {
	h, _, cookies := accountSetup(t)
	h.settings = `{"courses_enabled":"on"}`
	h.db[sqlMyCourses] = func([]any) (string, int64, error) {
		return `[{"entity_id":"c1","title":"Course one","done":["a1"]}]`, 0, nil
	}
	h.db[sqlWithdrawable] = func([]any) (string, int64, error) { return `[]`, 0, nil }
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnEntitiesList {
			return inner(fn, args, out)
		}
		return jsonInto(mustJSON(map[string]any{"items": learnLessons(), "next_cursor": nil}), out)
	}
	t.Cleanup(func() { callHost = inner })
	out, _ := pageFilter(pageAt("/account", nil, cookies))
	html := renderSection(t, "members_account", blockOf(t, out, "members_account").Content)
	for _, want := range []string{
		`<h3>My courses</h3>`, `<progress max="3" value="1">`, `<a class="hm-crs-continue" href="/courses/c1/a2">Continue: Lesson a2</a>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q in %s", want, html)
		}
	}
	if strings.Index(html, "My courses") > strings.Index(html, "<h3>Emails</h3>") {
		t.Error("My courses sits below Emails")
	}
}

func TestAccountPageCertificateLinkAndNameForm(t *testing.T) {
	h, m, cookies := accountSetup(t)
	h.settings = `{"courses_enabled":"on"}`
	h.db[sqlMyCourses] = func([]any) (string, int64, error) {
		return `[{"entity_id":"c2","title":"Course two","name":"Ada <b>","certificate":"7KQ29MXD","done":["b1"]},{"entity_id":"c1","title":"Course one","name":"Ada <b>","done":[]}]`, 0, nil
	}
	h.db[sqlWithdrawable] = func([]any) (string, int64, error) { return `[]`, 0, nil }
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnEntitiesList {
			return inner(fn, args, out)
		}
		return jsonInto(mustJSON(map[string]any{"items": learnLessons(), "next_cursor": nil}), out)
	}
	t.Cleanup(func() { callHost = inner })
	out, _ := pageFilter(pageAt("/account", nil, cookies))
	html := renderSection(t, "members_account", blockOf(t, out, "members_account").Content)
	if n := strings.Count(html, "View certificate"); n != 1 || !strings.Contains(html, `<a href="/p/members/verify?c=7KQ2-9MXD">View certificate</a>`) {
		t.Errorf("%d certificate links in %s", n, html)
	}
	for _, want := range []string{
		`<form method="post" action="/p/members/prefs"><input type="hidden" name="csrf" value="` + m.sessions[0].CSRF + `"><input type="hidden" name="return_to" value="/account">`,
		`maxlength="120" value="Ada &lt;b&gt;"`, `Name on your certificates`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q in %s", want, html)
		}
	}
}

func TestAccountPageWithoutCoursesHasNoNameForm(t *testing.T) {
	_, _, cookies := accountSetup(t)
	out, _ := pageFilter(pageAt("/account", nil, cookies))
	content := blockOf(t, out, "members_account").Content
	if _, has := content["name"]; has {
		t.Fatal("name in content without courses")
	}
	if html := renderSection(t, "members_account", content); strings.Contains(html, "hm-cert-name") {
		t.Fatal("name form without courses")
	}
}

func TestMyCoursesGuardWords(t *testing.T) {
	assertGuardWords(t, sqlMyCourses)
}
