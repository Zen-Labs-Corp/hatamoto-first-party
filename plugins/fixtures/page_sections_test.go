package main

import (
	"bytes"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"text/template/parse"
	"time"
)

// The host reads each branch of a plugin template with an HTML tokenizer and
// refuses the whole plugin's templates when an action sits where core does not
// allow one (docs/PLUGIN_API.md, "Template functions, partials and sections").
// This is a small re-implementation of that structural rule, so a section the
// host would drop fails here instead of rendering nothing on a live site:
//   - a printing action ({{.X}}) only in text or inside a quoted attribute value;
//   - {{if}}, {{range}}, {{with}}, {{template}}, {{break}}, {{continue}} only in
//     text, never inside a tag, a quoted value, a comment or a raw-text element;
//   - every branch starts and ends in text (for the control actions).

type htmlMode int

const (
	modeText htmlMode = iota
	modeTag
	modeDouble
	modeSingle
	modeComment
	modeRaw
)

func (m htmlMode) String() string {
	return [...]string{"text", "a tag", "a double-quoted value", "a single-quoted value", "a comment", "a raw-text element"}[m]
}

// rawTextTags hold no markup the host will let an action into.
var rawTextTags = map[string]bool{"style": true, "textarea": true, "title": true, "xmp": true, "iframe": true,
	"noembed": true, "noframes": true, "noscript": true, "plaintext": true, "script": true}

type htmlState struct {
	mode    htmlMode
	tag     string // name of the tag being read
	closing bool   // the tag being read is an end tag
	raw     string // the raw-text element we are inside
}

// feed advances the state over literal template text.
func (s *htmlState) feed(text string) {
	lower := strings.ToLower(text)
	for i := 0; i < len(text); i++ {
		switch s.mode {
		case modeText:
			if text[i] != '<' {
				continue
			}
			rest := lower[i+1:]
			switch {
			case rest == "": // "<" then an action: the action would name the tag
				s.mode, s.tag = modeTag, ""

			case strings.HasPrefix(text[i:], "<!--"):
				s.mode = modeComment
				i += 3
			case rest != "" && (rest[0] >= 'a' && rest[0] <= 'z' || rest[0] == '/' || rest[0] == '!' || rest[0] == '?'):
				s.mode, s.closing = modeTag, rest[0] == '/'
				name := strings.TrimLeft(rest, "/")
				end := strings.IndexAny(name, " \t\r\n/>")
				if end < 0 {
					end = len(name)
				}
				s.tag = name[:end]
			}
		case modeTag:
			switch text[i] {
			case '"':
				s.mode = modeDouble
			case '\'':
				s.mode = modeSingle
			case '>':
				s.mode = modeText
				if !s.closing && rawTextTags[s.tag] {
					s.mode, s.raw = modeRaw, s.tag
				}
			}
		case modeDouble:
			if text[i] == '"' {
				s.mode = modeTag
			}
		case modeSingle:
			if text[i] == '\'' {
				s.mode = modeTag
			}
		case modeComment:
			if strings.HasPrefix(text[i:], "-->") {
				s.mode = modeText
				i += 2
			}
		case modeRaw:
			if strings.HasPrefix(lower[i:], "</"+s.raw) {
				s.mode, s.closing, s.tag = modeTag, true, s.raw
				i += 1 + len(s.raw)
			}
		}
	}
}

// checkStructure returns the structural violations of one template source.
func checkStructure(name, src string) []string {
	root := parse.New(name)
	root.Mode = parse.SkipFuncCheck
	trees := map[string]*parse.Tree{}
	if _, err := root.Parse(src, "", "", trees, map[string]any{}); err != nil {
		return []string{fmt.Sprintf("%s: %v", name, err)}
	}
	var problems []string
	var walk func(n parse.Node, st *htmlState)
	walkList := func(l *parse.ListNode, st htmlState) htmlState {
		if l != nil {
			for _, n := range l.Nodes {
				walk(n, &st)
			}
		}
		return st
	}
	control := func(kind string, n parse.Node, st *htmlState, branches ...*parse.ListNode) {
		if st.mode != modeText {
			problems = append(problems, fmt.Sprintf("%s: {{%s}} inside %s (%s)", name, kind, st.mode, n.String()))
			return
		}
		for _, b := range branches {
			if end := walkList(b, *st); end.mode != modeText {
				problems = append(problems, fmt.Sprintf("%s: a {{%s}} branch ends inside %s", name, kind, end.mode))
			}
		}
	}
	walk = func(n parse.Node, st *htmlState) {
		switch n := n.(type) {
		case *parse.TextNode:
			st.feed(string(n.Text))
		case *parse.ActionNode:
			if len(n.Pipe.Decl) > 0 {
				return // a declaration prints nothing
			}
			if st.mode != modeText && st.mode != modeDouble && st.mode != modeSingle {
				problems = append(problems, fmt.Sprintf("%s: printing action %s inside %s", name, n.String(), st.mode))
			}
		case *parse.IfNode:
			control("if", n, st, n.List, n.ElseList)
		case *parse.RangeNode:
			control("range", n, st, n.List, n.ElseList)
		case *parse.WithNode:
			control("with", n, st, n.List, n.ElseList)
		case *parse.TemplateNode:
			control("template", n, st)
		case *parse.BreakNode:
			control("break", n, st)
		case *parse.ContinueNode:
			control("continue", n, st)
		}
	}
	for _, t := range trees {
		walkList(t.Root, htmlState{})
	}
	return problems
}

// bannedMarkup is what a plugin template may never carry (the structural rule
// of the host and the plugin's own: no script, no inline handler).
var bannedMarkup = regexp.MustCompile(`(?i)<\s*(script|iframe|svg|dialog|template|noscript)\b|\bon[a-z]+\s*=`)

// Every section of the plugin obeys the host's structural rules.
func TestSectionsObeyHostStructure(t *testing.T) {
	files, err := filepath.Glob("sections/*.html")
	if err != nil || len(files) == 0 {
		t.Fatalf("no sections found: %v", err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range checkStructure(file, string(raw)) {
			t.Error(p)
		}
		if bannedMarkup.Match(raw) {
			t.Errorf("%s carries a script, svg, dialog, template, iframe or handler", file)
		}
	}
}

func renderSection(t *testing.T, name string, content map[string]any) string {
	t.Helper()
	raw, err := os.ReadFile("sections/" + name + ".html")
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := template.New(name).Parse(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := tpl.ExecuteTemplate(&buf, "section-"+name, map[string]any{"Content": content}); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func sampleRows(t *testing.T) (fixtures, results []pubMatch) {
	t.Helper()
	ours := pubSide{Name: "Home FC", TeamSlug: "first-team"}
	other := pubSide{Name: "Away Town"}
	k := time.Date(2026, 12, 13, 14, 0, 0, 0, time.UTC)
	fixtures = []pubMatch{
		{Slug: "home-fc-v-away-town", Kickoff: k, State: "scheduled", Home: ours, Away: other, VenueText: "Millfield", Competition: "County League 2"},
		{Slug: "away-town-v-home-fc", Kickoff: k.AddDate(0, 0, 7), State: "postponed", Home: other, Away: ours},
	}
	results = []pubMatch{
		{Slug: "a", Kickoff: k, State: "played", Home: ours, Away: other, HomeScore: ip(3), AwayScore: ip(1)},
		{Slug: "b", Kickoff: k.AddDate(0, 0, -7), State: "played", Home: other, Away: ours, ScoreText: "245/7 v 198 all out"},
		{Slug: "c", Kickoff: k.AddDate(0, 0, -14), State: "played", Home: other, Away: ours, HomeScore: ip(2), AwayScore: ip(0)},
	}
	return fixtures, results
}

func TestFixturesListRenders(t *testing.T) {
	rows, _ := sampleRows(t)
	c := listContent("/fixtures", listPages["/fixtures"], matchFilter{Page: 2}, rows, true, time.UTC,
		filterOptions{Teams: []namedSlug{{"first-team", "First team"}}})
	c["title"] = "Fixtures"
	out := renderSection(t, "fixtures_list", c)
	for _, want := range []string{
		`<table class="fx-table">`, `<th scope="col">Date</th>`, `<th scope="col">Match</th>`,
		`<time datetime="2026-12-13T14:00:00Z">Sun 13 Dec 14:00</time>`,
		`<a href="/matches/home-fc-v-away-town">Home FC v Away Town</a>`,
		`class="fx-row is-home"`, `class="fx-row is-away is-off"`, `Postponed`,
		`<a href="/fixtures?team=first-team">First team</a>`, `aria-current="page"`,
		`rel="prev"`, `rel="next"`, `<h2>Fixtures</h2>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	empty := renderSection(t, "fixtures_list", listContent("/fixtures", listPages["/fixtures"], matchFilter{}, nil, false, time.UTC, filterOptions{}))
	if strings.Contains(empty, "<table") || !strings.Contains(empty, "No fixtures in the next 14 days.") {
		t.Errorf("empty state: %s", empty)
	}
	if renderSection(t, "fixtures_list", nil) != "" {
		t.Error("a section without content prints nothing")
	}
}

func TestResultsListRenders(t *testing.T) {
	_, rows := sampleRows(t)
	out := renderSection(t, "results_list", listContent("/results", listPages["/results"], matchFilter{}, rows, false, time.UTC, filterOptions{}))
	for _, want := range []string{
		`<table class="fx-table">`, `<th scope="col">Result</th>`,
		`<span class="fx-score">3-1</span>`, `<td class="fx-outcome is-win">W</td>`,
		`<span class="fx-score">245/7 v 198 all out</span>`, `<td class="fx-outcome ">`,
		`<td class="fx-outcome is-loss">L</td>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "rel=") {
		t.Error("a single page has no paging links")
	}
}

func TestSectionsDoNotEchoMarkup(t *testing.T) {
	rows, _ := sampleRows(t)
	rows[0].Home.Name = `<script>alert("x")</script>`
	out := renderSection(t, "fixtures_list", listContent("/fixtures", listPages["/fixtures"], matchFilter{}, rows, false, time.UTC, filterOptions{}))
	if strings.Contains(out, "<script") {
		t.Fatalf("unescaped name: %s", out)
	}
}
