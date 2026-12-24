package main

import (
	"regexp"
	"strings"
	"testing"
)

var outlineNavRe = regexp.MustCompile(`(?s)<nav class="hm-crs hm-crs-outline".*?</nav>`)

func sampleModules() []map[string]any {
	return []map[string]any{
		{"title": "", "lessons": []map[string]any{
			{"n": 1, "title": "Intro", "url": "/courses/c/a", "minutes": "5 min", "state": "Free preview", "class": "hm-crs-outline__item hm-crs-outline__item--preview", "current": false},
		}},
		{"title": "Basics", "lessons": []map[string]any{
			{"n": 2, "title": "<script>x</script>", "url": "/courses/c/b", "minutes": "", "state": "Done", "class": "hm-crs-outline__item hm-crs-outline__item--done hm-crs-outline__item--current", "current": true},
			{"n": 3, "title": "Last", "url": "/courses/c/c", "minutes": "", "state": "Locked", "class": "hm-crs-outline__item hm-crs-outline__item--locked", "current": false},
		}},
	}
}

func playerContent(extra map[string]any) map[string]any {
	c := map[string]any{"modules": sampleModules(), "progress": "1 of 3 lessons done", "position": "2 / 3",
		"lesson": "l-2", "csrf": "tok", "prev": "/courses/c/a", "prev_title": "Intro", "next": "/courses/c/c", "next_title": "Last"}
	for k, v := range extra {
		c[k] = v
	}
	return c
}

func TestCourseOutlineSection(t *testing.T) {
	out := renderSection(t, "members_course_outline", map[string]any{"modules": sampleModules(), "progress": "1 of 3 lessons done"})
	for _, want := range []string{
		`<nav class="hm-crs hm-crs-outline" aria-label="Course outline">`,
		`<li class="hm-crs-outline__item hm-crs-outline__item--preview">`,
		`<li class="hm-crs-outline__item hm-crs-outline__item--done hm-crs-outline__item--current">`,
		`<li class="hm-crs-outline__item hm-crs-outline__item--locked">`,
		`<small>Free preview</small>`, `<small>5 min</small>`, `<small>Locked</small>`, `1 of 3 lessons done`, `<h3>Basics</h3>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	if n := strings.Count(out, "<ol>"); n != 2 {
		t.Errorf("%d lists, want one per module", n)
	}
	if n := strings.Count(out, "<h3>"); n != 1 {
		t.Errorf("%d headings: an untitled module has none", n)
	}
	if n := strings.Count(out, `aria-current="page"`); n != 1 {
		t.Errorf("%d aria-current", n)
	}
	if strings.Contains(out, "<script>x") || !strings.Contains(out, "&lt;script&gt;x&lt;/script&gt;") {
		t.Errorf("title not escaped: %s", out)
	}
}

func TestCoursePlayerSection(t *testing.T) {
	out := renderSection(t, "members_course_player", playerContent(map[string]any{"can_complete": true}))
	for _, want := range []string{
		`<div class="hm-crs-complete"><form method="post" action="/p/members/complete">`,
		`<input type="hidden" name="csrf" value="tok">`, `<input type="hidden" name="lesson" value="l-2">`,
		`Mark complete`, `2 / 3`, `<a href="/courses/c/a" rel="prev">‹ Intro</a>`, `<a href="/courses/c/c" rel="next">Next: Last ›</a>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	if done := renderSection(t, "members_course_player", playerContent(map[string]any{"can_complete": true, "done": true})); !strings.Contains(done, "Completed") || strings.Contains(done, "<form") {
		t.Errorf("done lesson: %s", done)
	}
	if guest := renderSection(t, "members_course_player", playerContent(nil)); strings.Contains(guest, "<form") || strings.Contains(guest, "Completed") {
		t.Errorf("viewer who cannot complete: %s", guest)
	}
	first := playerContent(map[string]any{"prev": "", "next": ""})
	if o := renderSection(t, "members_course_player", first); strings.Contains(o, `rel="prev"`) || strings.Contains(o, `rel="next"`) {
		t.Errorf("empty prev/next links: %s", o)
	}
}

func TestCoursePlayerInlinesTheOutline(t *testing.T) {
	c := playerContent(nil)
	player := outlineNavRe.FindString(renderSection(t, "members_course_player", c))
	outline := outlineNavRe.FindString(renderSection(t, "members_course_outline", c))
	if player == "" || player != outline {
		t.Fatalf("outline copy drifted:\n%s\n%s", player, outline)
	}
}
