package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func readUI(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("ui/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The admin page runs under a strict CSP: no inline script or style, no HTML
// from strings, no navigation, no network.
func TestUIHasNoInlineCodeOrMarkupInjection(t *testing.T) {
	banned := []string{
		"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function",
		" style=", `setAttribute("style"`, `setAttribute('style'`, ".style.", ".style[", "cssText",
		"onclick=", "onload=", "onchange=", "<style", "<a ", "javascript:", "fetch(", "XMLHttpRequest",
	}
	for _, name := range []string{"index.html", "app.js", "app.css"} {
		src := readUI(t, name)
		for _, b := range banned {
			if strings.Contains(src, b) {
				t.Errorf("ui/%s contains %q", name, b)
			}
		}
	}
	for _, name := range []string{"index.html", "app.css"} {
		if m := regexp.MustCompile(`https?://[^"')\s]*`).FindString(readUI(t, name)); m != "" {
			t.Errorf("ui/%s loads or links %q", name, m)
		}
	}
}

func TestUIIndexLoadsOnlyBridgeAndApp(t *testing.T) {
	html := readUI(t, "index.html")
	var srcs []string
	for _, m := range regexp.MustCompile(`<script[^>]*>`).FindAllString(html, -1) {
		s := regexp.MustCompile(`src="([^"]*)"`).FindStringSubmatch(m)
		if s == nil {
			t.Fatalf("inline script %q", m)
		}
		srcs = append(srcs, s[1])
	}
	if len(srcs) != 2 || srcs[0] != "/plugin-ui/_sdk/bridge.js" || srcs[1] != "app.js" {
		t.Fatalf("scripts %v", srcs)
	}
}

// The page ships one stylesheet of its own: the frame cannot reach the admin
// tokens, so app.css carries them.
func TestUIHasOneOwnStylesheet(t *testing.T) {
	links := regexp.MustCompile(`<link[^>]*>`).FindAllString(readUI(t, "index.html"), -1)
	if len(links) != 1 || !strings.Contains(links[0], `href="app.css"`) {
		t.Fatalf("links %v", links)
	}
}

func TestUIAgendaScreen(t *testing.T) {
	html, js := readUI(t, "index.html"), readUI(t, "app.js")
	if !strings.Contains(html, "Editing stays in Content") {
		t.Error("index.html lacks the help sentence")
	}
	tabs := regexp.MustCompile(`(?s)<nav id="tabs".*?</nav>`).FindString(html)
	if strings.Count(tabs, "<button") != 2 || !strings.Contains(tabs, ">Agenda</button>") || !strings.Contains(tabs, ">Proposals</button>") {
		t.Error("the tab bar must show only Agenda and Proposals")
	}
	for _, want := range []string{"Anonymous review on", "Download CSV", "Only the first 1,000 proposals are shown.", "Your review", "Comment for the team (speakers never see it)", "Save and next", "Show speaker"} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html lacks %q", want)
		}
	}
	for _, want := range []string{">Accept<", ">Waitlist<", ">Decline<", "Step 1: create the speaker pages", "Step 2: create the session drafts"} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html lacks %q", want)
		}
	}
	if !strings.Contains(js, "Set it in Settings > Time zone") {
		t.Error("app.js lacks the time zone warning")
	}
	allowed := map[string]bool{
		"GET /admin/overview": true, "GET /admin/clashes": true, "GET /admin/proposals": true, "GET /admin/proposal/": true,
		"POST /admin/score": true, "POST /admin/comment": true, "POST /admin/reveal": true,
		"POST /admin/decision": true, "GET /admin/drafts": true,
	}
	for _, m := range regexp.MustCompile(`api\("([A-Z]+)", "([^"]*)"`).FindAllStringSubmatch(js, -1) {
		if !allowed[m[1]+" "+m[2]] {
			t.Errorf("app.js calls %s %q", m[1], m[2])
		}
	}
	for _, want := range []string{"No clashes", "(continues)", "not in Settings > Rooms", "no day or time yet", "Only the first 2,000 sessions are shown", "No sessions yet", "No proposals yet.", "speaker hidden", "Score every criterion."} {
		if !strings.Contains(html+js, want) {
			t.Errorf("ui lacks %q", want)
		}
	}
}

// The page starts the run by its name, once, and only from the click handler.
func TestUINamesRunOnce(t *testing.T) {
	js := readUI(t, "app.js")
	if n := strings.Count(js, `"create_session_pages"`); n != 1 {
		t.Errorf("app.js names the run %d times", n)
	}
	if !strings.Contains(js, "hatamoto.runInputs(RUN, inputs)") {
		t.Error("app.js does not start the run by name")
	}
	if strings.Contains(js, "await hatamoto.runInputs(RUN") {
		t.Error("the run must start straight from the click")
	}
}

func TestUIHasNoVerticalWords(t *testing.T) {
	re := regexp.MustCompile(`(?i)confer` + `ence|meet` + `up|sum` + `mit`)
	for _, name := range []string{"index.html", "app.js", "app.css"} {
		if m := re.FindString(readUI(t, name)); m != "" {
			t.Errorf("ui/%s contains %q", name, m)
		}
	}
}

// The admin page is sandboxed without allow-forms: a form never submits, so
// every action is a type=button with a click listener.
func TestUIHasNoFormSubmit(t *testing.T) {
	html, js := readUI(t, "index.html"), readUI(t, "app.js")
	if strings.Contains(html, "<form") || strings.Contains(html, `type="submit"`) {
		t.Error("ui/index.html has a form or a submit button")
	}
	if !regexp.MustCompile(`<button id="r-save" type="button">`).MatchString(html) {
		t.Error("#r-save is not a type=button")
	}
	if strings.Contains(js, `"submit"`) || strings.Contains(js, "requestSubmit") {
		t.Error("ui/app.js listens to a form submit")
	}
	if !strings.Contains(js, `$("#r-save").addEventListener("click", saveReview)`) {
		t.Error("Save and next is not bound to its click")
	}
}
