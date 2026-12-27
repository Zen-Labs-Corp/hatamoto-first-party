package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func TestResultPageContentScreens(t *testing.T) {
	h, tok := newLinkHost(t)
	c := resultFormContent(map[string]string{"t": tok})
	if c["screen"] != "form" || c["action"] != "/p/fixtures/r/"+tok || c["ft"] != formToken(h.key, tok) ||
		c["manager"] != "Sam" || c["side"] != "Home FC" || c["opponent"] != "Away Town" || c["message"] != "" {
		t.Fatalf("form content %v", c)
	}
	if c := resultFormContent(map[string]string{"t": tok, "step": "sent"}); c["screen"] != "sent" {
		t.Fatalf("sent content %v", c)
	}
	for name, bad := range map[string]string{
		"expired": signResult(h.key, 5, 10, time.Now().Add(-time.Hour)),
		"unknown": signResult(h.key, 6, 10, time.Now().Add(time.Hour)),
		"garbage": "nope",
	} {
		c := resultFormContent(map[string]string{"t": bad})
		if c["screen"] != "refused" || c["message"] != linkRefused || c["action"] != nil {
			t.Errorf("%s: %v", name, c)
		}
	}
	h.taken = true
	if c := resultFormContent(map[string]string{"t": tok}); c["screen"] != "done" || c["score"] != "3-1" {
		t.Fatalf("done content %v", c)
	}
	if len(h.writes) != 0 {
		t.Fatalf("writes %v", h.writes)
	}
}

func TestResultPageStepMessagesOnlyFromTable(t *testing.T) {
	_, tok := newLinkHost(t)
	for step, want := range stepMessages {
		if c := resultFormContent(map[string]string{"t": tok, "step": step}); c["message"] != want {
			t.Errorf("step %s: %v", step, c["message"])
		}
	}
	for _, step := range []string{"<script>alert(1)</script>", "", "SENT2", "constructor"} {
		c := resultFormContent(map[string]string{"t": tok, "step": step})
		if c["screen"] != "form" || c["message"] != "" {
			t.Errorf("step %q: %v", step, c)
		}
	}
}

func TestResultPageFilterReplacesBlockKeepingID(t *testing.T) {
	_, tok := newLinkHost(t)
	in := sdk.PageContext{Path: "/results", Query: map[string]string{"t": tok}, Blocks: []sdk.Block{
		{ID: "intro", Type: "text"}, {ID: "list-1", Type: "results_list", Title: "Results"}, {ID: "list-2", Type: "results_list"},
	}}
	out, err := pageFilter(in)
	if err != nil || len(out.Blocks) != 3 {
		t.Fatalf("%+v, %v", out.Blocks, err)
	}
	if b := out.Blocks[1]; b.ID != "list-1" || b.Type != "result_form" || b.Title != "Results" || b.Content["screen"] != "form" {
		t.Fatalf("block %+v", b)
	}
	if out.Blocks[0].Type != "text" || out.Blocks[2].Type != "results_list" || in.Blocks[1].Type != "results_list" {
		t.Fatalf("other blocks changed: %+v / %+v", out.Blocks, in.Blocks)
	}
}

func TestResultPageFilterAppendsWhenNoBlock(t *testing.T) {
	_, tok := newLinkHost(t)
	out, _ := pageFilter(sdk.PageContext{Path: "/results", Query: map[string]string{"t": tok}, Blocks: []sdk.Block{{ID: "intro", Type: "text"}}})
	if len(out.Blocks) != 2 || out.Blocks[1].ID != mainBlockID || out.Blocks[1].Type != "result_form" {
		t.Fatalf("%+v", out.Blocks)
	}
}

func TestResultPageFilterRunsNoListQueries(t *testing.T) {
	_, tok := newLinkHost(t)
	var queried bool
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if m, ok := args.(map[string]any); ok {
			if s, _ := m["sql"].(string); strings.Contains(s, "FROM fx_matches m") || strings.Contains(s, "fx_competitions") {
				queried = true
			}
		}
		return inner(fn, args, out)
	}
	pageFilter(sdk.PageContext{Path: "/results", Query: map[string]string{"t": tok}})
	if queried {
		t.Error("list queries ran with a token set")
	}
}

func TestResultPageFilterFailsOpen(t *testing.T) {
	old := cachedKey
	cachedKey = nil
	t.Cleanup(func() { cachedKey = old })
	fakeHost(func(fn, sql string, out any) error { return &sdk.HostError{Code: sdk.ErrUnavailable} })
	in := sdk.PageContext{Path: "/results", Query: map[string]string{"t": "x"}, Blocks: []sdk.Block{{ID: "l", Type: "results_list"}}}
	out, err := pageFilter(in)
	if err != nil || len(out.Blocks) != 1 || out.Blocks[0].Type != "results_list" {
		t.Fatalf("%+v, %v", out.Blocks, err)
	}
}

func TestResultPageSectionRenders(t *testing.T) {
	_, tok := newLinkHost(t)
	out := renderSection(t, "result_form", resultFormContent(map[string]string{"t": tok, "step": "score"}))
	for _, want := range []string{`<form method="post" action="/p/fixtures/r/` + tok + `">`, `name="ft"`, `name="home"`, `name="away"`,
		`min="0" max="999"`, `value="ours"`, `name="reason"`, "Hi Sam", "Scores go from 0 to 999.", "Send result"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "checked") || strings.Contains(out, "<textarea") {
		t.Error("no kept values, no textarea")
	}
	for _, screen := range []map[string]any{{"screen": "sent"}, {"screen": "done", "home": "A", "away": "B", "score": "1-0", "message": "m"},
		{"screen": "closed", "message": "m"}, {"screen": "refused", "message": linkRefused}} {
		if strings.Contains(renderSection(t, "result_form", screen), "<form") {
			t.Errorf("%v shows a form", screen)
		}
	}
	if renderSection(t, "result_form", nil) != "" {
		t.Error("no content prints nothing")
	}
}
