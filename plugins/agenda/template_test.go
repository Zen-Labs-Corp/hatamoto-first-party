package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"text/template/parse"
	"time"

	"hatamoto.dev/sdk"
)

// templateFuncs stubs the funcs the host defines. Plugin templates may call
// only the plugin's own funcs, "t" and the template builtins (see
// TestTemplatesUseAllowedFuncs), so a stub for a core func is not wanted here.
var templateFuncs = template.FuncMap{
	"plugin_agenda_cfp_open":         func() string { return "open" },
	"plugin_agenda_session_when":     func(id string) string { return sampleFunc["when"] },
	"plugin_agenda_session_info":     func(id string) string { return sampleFunc["info"] },
	"plugin_agenda_session_speakers": func(id string) string { return sampleFunc["speakers"] },
	"plugin_agenda_session_ics":      func(id string) string { return sampleFunc["ics"] },
	"plugin_agenda_speaker_sessions": func(id string, n int) string { return sampleItem("sessions", n) },
	"plugin_agenda_speaker_session_url": func(id string, n int) string {
		return sampleItem("urls", n)
	},
}

// sampleFunc is what the stubbed plugin funcs answer; "sessions" and "urls"
// hold one entry per line.
var sampleFunc = map[string]string{}

// sampleItem is the n-th line of sampleFunc[key], "" past the last.
func sampleItem(key string, n int) string {
	if sampleFunc[key] == "" {
		return ""
	}
	lines := strings.Split(sampleFunc[key], "\n")
	if n >= len(lines) {
		return ""
	}
	return lines[n]
}

func templateFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, dir := range []string{"sections", "partials"} {
		f, err := filepath.Glob(dir + "/*.html")
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f...)
	}
	if len(files) == 0 {
		t.Fatal("no templates found")
	}
	return files
}

// parseAll parses every section and partial into one set, as the host does.
func parseAll(t *testing.T) *template.Template {
	t.Helper()
	tpl, err := template.New("agenda").Funcs(templateFuncs).ParseFiles(templateFiles(t)...)
	if err != nil {
		t.Fatalf("templates do not parse: %v", err)
	}
	return tpl
}

func TestTemplatesParse(t *testing.T) {
	parseAll(t)
}

// renderSection renders section-<name> with the content sent through JSON
// first, as it is on the way to the host.
func renderSection(t *testing.T, name string, content map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(content)
	if err != nil {
		t.Fatal(err)
	}
	var viaJSON map[string]any
	if err := json.Unmarshal(raw, &viaJSON); err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	if err := parseAll(t).ExecuteTemplate(&sb, "section-"+name, map[string]any{"Content": viaJSON}); err != nil {
		t.Fatal(err)
	}
	return sb.String()
}

// The host refuses a whole plugin template pack that breaks its markup rules,
// so every section is checked against the banned list here.
func TestSectionsAvoidBannedMarkup(t *testing.T) {
	files, _ := filepath.Glob("sections/*.html")
	if len(files) == 0 {
		t.Fatal("no sections found")
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)
		for _, bad := range []string{"<textarea", "<script", "<style", "<meta", "<iframe", "<svg", "<link", "<object", "<embed", "<base", "<noscript",
			"<dialog", "<template", "<title", "<math", "formaction", "http-equiv", "srcdoc", "xlink:href", "javascript:", "data:", "vbscript:"} {
			if strings.Contains(strings.ToLower(src), bad) {
				t.Errorf("%s contains %q", file, bad)
			}
		}
		if regexp.MustCompile(`(?i)\son\w+\s*=`).MatchString(src) {
			t.Errorf("%s has an on* attribute", file)
		}
		define := "section-" + strings.TrimSuffix(filepath.Base(file), ".html")
		if !strings.Contains(src, `{{define "`+define+`"}}`) {
			t.Errorf("%s does not define %s", file, define)
		}
	}
}

func TestAgendaGridRender(t *testing.T) {
	out := renderSection(t, "agenda_grid", buildGrid(append(mockupRows(), gsess(idA, "Lab", "Data", 675, 720)), gridSettings(), "2026-06-03", ""))
	for _, want := range []string{
		"<caption>Agenda for Wed 3 June</caption>", `colspan="3"`, `rowspan="2"`, `aria-current="page"`, `<th scope="row">10:30</th>`,
		`href="/p/agenda/agenda.ics"`, `<ol class="agenda-list"`, "max-width:719.98px", "--agenda-track:#0a0a0a",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s\n%s", want, out)
		}
	}
	if n := strings.Count(out, `scope="col"`); n != 4 { // Time + three rooms
		t.Errorf("column headers = %d", n)
	}
	for _, bad := range []string{"<script", "ZgotmplZ", "data-agenda-mine"} {
		if strings.Contains(out, bad) {
			t.Errorf("unexpected %q", bad)
		}
	}
	// One star button per grid cell and list item of a session with a 32-hex id.
	if n := strings.Count(out, `data-agenda-star="`+idA+`"`); n != 2 {
		t.Errorf("star buttons for the first session = %d, want 2 (cell and list item)", n)
	}
	if !strings.Contains(out, `aria-pressed="false" aria-label="Star T `+idA+`" hidden>`) {
		t.Errorf("star button attributes missing\n%s", out)
	}
	if regexp.MustCompile(`[\w.]+@[\w.]+`).MatchString(out) {
		t.Error("email-like text in the output")
	}
	empty := renderSection(t, "agenda_grid", buildGrid(nil, gridSettings(), "", ""))
	if !strings.Contains(empty, "No sessions are scheduled yet.") || strings.Contains(empty, "<table") {
		t.Errorf("empty state:\n%s", empty)
	}
	if got := strings.TrimSpace(renderSection(t, "agenda_grid", nil)); strings.Contains(got, "<section") {
		t.Errorf("nil content printed a section: %q", got)
	}
}

func TestAgendaGridMineRender(t *testing.T) {
	rows := []publicRow{mrow(idA, "2026-06-03", 570, 630, "Main", "session", "en"), mrow(idB, "2026-06-04", 600, 660, "", "session", "en")}
	out := renderSection(t, "agenda_grid", buildMine(rows, false))
	for _, want := range []string{
		"data-agenda-mine", `data-agenda-complete="true"`, "data-agenda-nojs", `data-start="570"`, `data-end="630"`, `data-day="2026-06-03"`,
		`href="/p/agenda/mine.ics"`, "data-agenda-ics", "data-agenda-mine-list", "data-agenda-mine-empty", "data-agenda-clash",
		`data-agenda-item="` + idA + `"`, `data-agenda-star="` + idB + `"`, "Wed 3 June", "09:30-10:30 · Main",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s\n%s", want, out)
		}
	}
	if !strings.Contains(out, "sends the starred session ids to this site") || strings.Contains(out, "nothing sent") {
		t.Errorf("privacy copy must say the calendar link sends the ids:\n%s", out)
	}
	for _, bad := range []string{"<table", "<script", "ZgotmplZ", "Only the first sessions"} {
		if strings.Contains(out, bad) {
			t.Errorf("unexpected %q", bad)
		}
	}
	if capped := renderSection(t, "agenda_grid", buildMine(rows, true)); !strings.Contains(capped, `data-agenda-complete="false"`) || !strings.Contains(capped, "Only the first sessions") {
		t.Errorf("capped view:\n%s", capped)
	}
}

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

func TestStructureCheckerRules(t *testing.T) {
	bad := map[string]string{
		"if in a quoted value":     `{{define "a"}}<p role="{{if .X}}alert{{else}}status{{end}}">x</p>{{end}}`,
		"if in a single quote":     `{{define "a"}}<p title='{{if .X}}a{{end}}'>x</p>{{end}}`,
		"if between attributes":    `{{define "a"}}<input {{if .X}}checked{{end}}>{{end}}`,
		"print between attributes": `{{define "a"}}<p {{.Attr}}>x</p>{{end}}`,
		"print in a tag name":      `{{define "a"}}<{{.Tag}}>x{{end}}`,
		"print unquoted value":     `{{define "a"}}<p class={{.X}}>x</p>{{end}}`,
		"print in a comment":       `{{define "a"}}<!-- {{.X}} -->{{end}}`,
		"print in style":           `{{define "a"}}<style>.a{color:{{.X}}}</style>{{end}}`,
		"template in a value":      `{{define "a"}}<div class="{{template "x" .}}">y</div>{{end}}`,
		"range in a tag":           `{{define "a"}}<ul {{range .X}}a{{end}}>{{end}}`,
		"branch ends in a tag":     `{{define "a"}}{{if .X}}<p class="a{{end}}">{{end}}`,
	}
	for name, src := range bad {
		if len(checkStructure("a", src)) == 0 {
			t.Errorf("%s: not refused: %s", name, src)
		}
	}
	good := []string{
		`{{define "a"}}<p class="a {{.X}}" title='{{.Y}}'>{{.Z}}</p>{{end}}`,
		`{{define "a"}}{{if .X}}<input checked>{{else}}<input>{{end}}{{end}}`,
		`{{define "a"}}<ul>{{range .Xs}}<li>{{.}}</li>{{end}}</ul>{{end}}`,
		`{{define "a"}}<div>{{template "plugin/me/card" .}}</div><style>.a{color:red}</style>{{end}}`,
		`{{define "a"}}{{$c := .Content}}{{with $c.m}}<p role="{{$c.r}}">{{.}}</p>{{end}}{{end}}`,
	}
	for _, src := range good {
		if p := checkStructure("a", src); len(p) != 0 {
			t.Errorf("refused %s: %v", src, p)
		}
	}
}

// Every section and partial of the plugin obeys the host's structural rules.
func TestTemplateStructure(t *testing.T) {
	for _, file := range templateFiles(t) {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range checkStructure(file, string(raw)) {
			t.Error(p)
		}
	}
}

func renderPartial(t *testing.T, name string, funcs map[string]string) string {
	t.Helper()
	sampleFunc = funcs
	defer func() { sampleFunc = map[string]string{} }()
	var sb strings.Builder
	if err := parseAll(t).ExecuteTemplate(&sb, "plugin/agenda/"+name, map[string]any{"entry": "e1"}); err != nil {
		t.Fatal(err)
	}
	return sb.String()
}

func TestSessionMetaRender(t *testing.T) {
	out := renderPartial(t, "session_meta", map[string]string{
		"when":     "Thu 4 June, 10:30-11:00",
		"info":     "Studio · Web",
		"speakers": "Ann, Bo",
		"ics":      "/p/agenda/session/talk.ics",
	})
	for _, want := range []string{"Thu 4 June, 10:30-11:00 · Studio · Web · Ann, Bo", `href="/p/agenda/session/talk.ics"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	if strings.Contains(out, "ZgotmplZ") {
		t.Errorf("unexpected content: %s", out)
	}
	for _, want := range []string{`data-agenda-star="e1"`, `aria-label="Star this session"`, `aria-pressed="false"`, " hidden>"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	for _, want := range []string{`class="agenda agenda-meta"`, ".agenda [hidden]{display:none!important}", ".agenda-star{"} {
		if !strings.Contains(out, want) {
			t.Errorf("the star button needs the hide rule and its style: missing %q", want)
		}
	}
	only := renderPartial(t, "session_meta", map[string]string{"when": "Thu 4 June, 10:30-11:00"})
	if !strings.Contains(only, "<p>Thu 4 June, 10:30-11:00</p>") || strings.Contains(only, "calendar") {
		t.Errorf("a session with only a time: %s", only)
	}
	if out := renderPartial(t, "session_meta", nil); strings.Contains(out, "<p>") || strings.Contains(out, "data-agenda-star") {
		t.Errorf("an unscheduled session printed details: %s", out)
	}
}

func TestSpeakerSessionsRender(t *testing.T) {
	out := renderPartial(t, "speaker_sessions", map[string]string{
		"sessions": "Talk, Thu 4 June, 10:30-11:00, Main\nWorkshop, Fri 5 June, 09:00-10:00",
		"urls":     "/s/talk\n/s/workshop",
	})
	for _, want := range []string{`<li><a href="/s/talk">Talk, Thu 4 June, 10:30-11:00, Main</a></li>`, `<li><a href="/s/workshop">Workshop, Fri 5 June, 09:00-10:00</a></li>`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	if n := strings.Count(out, "<li>"); n != 2 {
		t.Errorf("%d items, want 2: %s", n, out)
	}
	if out := renderPartial(t, "speaker_sessions", nil); strings.Contains(out, "<section") {
		t.Errorf("empty list printed a section: %s", out)
	}
}

// The theme sets the page background, so the style partial must not fix a
// text, outline or background colour that only suits a light theme.
func TestStyleHasNoFixedTextColours(t *testing.T) {
	src, err := os.ReadFile("partials/style.html")
	if err != nil {
		t.Fatal(err)
	}
	fixed := regexp.MustCompile(`(?:^|[;{\s])(?:color|background(?:-color)?|outline(?:-color)?)\s*:[^;}]*#[0-9a-fA-F]{3,8}\b|outline:[^;}]*#[0-9a-fA-F]{3,8}\b`)
	for _, m := range fixed.FindAllString(string(src), -1) {
		t.Errorf("fixed colour in style partial: %q", strings.TrimSpace(m))
	}
}

// A track that has no session on the chosen day says so instead of printing a
// table with headers and no rows.
func TestAgendaGridDayEmptyMessage(t *testing.T) {
	thu, fri := gsess("a", "Main", "Frontend", 570, 630), gsess("b", "Main", "Data", 570, 630)
	fri.Day = "2026-06-04"
	rows := []publicRow{thu, fri}
	out := renderSection(t, "agenda_grid", buildGrid(rows, gridSettings(), "2026-06-03", "Data"))
	if !strings.Contains(out, "No sessions in this selection.") || strings.Contains(out, "<table") || strings.Contains(out, "<ol") {
		t.Errorf("empty day:\n%s", out)
	}
	out = renderSection(t, "agenda_grid", buildGrid(rows, gridSettings(), "2026-06-03", "Frontend"))
	if strings.Contains(out, "No sessions in this selection.") || !strings.Contains(out, "<table") {
		t.Errorf("day with sessions:\n%s", out)
	}
}

func TestAgendaGridUnavailable(t *testing.T) {
	out := renderSection(t, "agenda_grid", map[string]any{"unavailable": true})
	if !strings.Contains(out, `role="alert"`) || !strings.Contains(out, "The agenda is temporarily unavailable.") || strings.Contains(out, "<table") {
		t.Errorf("unavailable:\n%s", out)
	}
	if out := renderSection(t, "agenda_grid", map[string]any{}); strings.Contains(out, "<section") {
		t.Errorf("empty content renders a section:\n%s", out)
	}
}

// allowedTemplateFuncs is the func set core gives a plugin template when it
// vets it (backend/internal/render/pluginreg.go, snapshotGen): the plugin's own
// manifest funcs as plugin_agenda_<func>, plus "t". Nothing else is defined
// there (not dict, not fromJSON, not a theme func); the text/template builtins
// (index, len, printf, and so on) are always available. An unknown func rejects
// all of the plugin's templates at load, so this test parses each file with
// exactly this set and no stubs.
func allowedTemplateFuncs(t *testing.T) template.FuncMap {
	t.Helper()
	raw, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Funcs []string `json:"funcs"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	fm := template.FuncMap{"t": func(...any) string { return "" }}
	for _, f := range m.Funcs {
		fm["plugin_agenda_"+f] = func(...any) string { return "" }
	}
	return fm
}

func TestTemplatesUseAllowedFuncs(t *testing.T) {
	fm := allowedTemplateFuncs(t)
	for _, file := range templateFiles(t) {
		if _, err := template.New(filepath.Base(file)).Funcs(fm).ParseFiles(file); err != nil {
			t.Errorf("%s: %v", file, err)
		}
	}
	// The check itself: a core-only func is refused.
	if _, err := template.New("x").Funcs(fm).Parse(`{{fromJSON "[]"}}`); err == nil {
		t.Error("fromJSON was accepted")
	}
}

// cfpContent is the content render.page gives a block of the call pages.
func cfpContent(t *testing.T, path string, q map[string]string, at time.Time, id string) map[string]any {
	t.Helper()
	(&cfpPageHost{settings: pageSettings, editable: `{"id":7,"title":"Old \"title\"","abstract":"A","format":"Talk","level":"","track":"","notes":"","email":"ada@example.org","name":"Ada Example","bio":"","links":["https://example.org/a"]}`}).install(t)
	fixedClock(t, at)
	return content(t, fill(t, cfpPage(path, q)), id)
}

var cfpOpenAt = time.Date(2027, 2, 10, 6, 30, 0, 0, time.UTC)

func TestCFPFormRender(t *testing.T) {
	(&cfpPageHost{settings: pageSettings}).install(t)
	fixedClock(t, cfpOpenAt)
	only := sdk.PageContext{Path: "/call-for-proposals", Query: map[string]string{"cfp": "invalid"}, Blocks: []sdk.Block{{ID: "f", Type: "cfp_form"}}} // no status block: the form says the outcome
	out := renderSection(t, "cfp_form", content(t, fill(t, only), "f"))
	for _, want := range []string{`action="/p/agenda/cfp"`, `method="post"`, `name="ft"`, `type="email"`, `name="consent"`, "I agree.",
		`<div class="cfp-hp" hidden>`, `<option value="Talk">`, `role="alert"`, `maxlength="150"`, "Send proposal"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s\n%s", want, out)
		}
	}
	for _, bad := range []string{"name=\"token\"", "Withdraw", "ZgotmplZ", "<no value>", "Email:"} {
		if strings.Contains(out, bad) {
			t.Errorf("unexpected %q", bad)
		}
	}
}

func TestCFPFormEditRender(t *testing.T) {
	out := renderSection(t, "cfp_form", cfpContent(t, "/cfp-edit", map[string]string{"token": routeToken}, cfpOpenAt, "f"))
	for _, want := range []string{`name="token" value="` + routeToken + `"`, `value="Old &#34;title&#34;"`, `<option value="Talk" selected>`, "Email: ada@example.org",
		`value="https://example.org/a"`, `action="/p/agenda/cfp/edit"`, `action="/p/agenda/cfp/withdraw"`, "You can edit until 14 March.", "Save changes", "Withdraw this proposal"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s\n%s", want, out)
		}
	}
	for _, bad := range []string{`name="email"`, `name="consent"`, "<no value>"} {
		if strings.Contains(out, bad) {
			t.Errorf("unexpected %q", bad)
		}
	}
}

func TestCFPFormGoneSoonClosedAndEmpty(t *testing.T) {
	gone := renderSection(t, "cfp_form", cfpContent(t, "/cfp-edit", map[string]string{"token": "x"}, cfpOpenAt, "f"))
	if !strings.Contains(gone, `<p role="alert">This link has expired`) || strings.Contains(gone, "<form") {
		t.Errorf("gone:\n%s", gone)
	}
	for _, at := range []time.Time{time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)} {
		if out := renderSection(t, "cfp_form", cfpContent(t, "/call-for-proposals", nil, at, "f")); strings.Contains(out, "<form") {
			t.Errorf("form printed outside the window:\n%s", out)
		}
	}
	if out := renderSection(t, "cfp_form", nil); strings.Contains(out, "<form") || strings.Contains(out, "<p") {
		t.Errorf("nil content printed markup:\n%s", out)
	}
	if out := renderSection(t, "cfp_status", nil); strings.Contains(out, "<section") {
		t.Errorf("nil status printed markup:\n%s", out)
	}
}

func TestCFPFormErrorState(t *testing.T) {
	q := map[string]string{"cfp": "invalid", "f": "title,email,consent,<script>,x"}
	out := renderSection(t, "cfp_form", cfpContent(t, "/call-for-proposals", q, cfpOpenAt, "f"))
	if n := strings.Count(out, `aria-invalid="true"`); n != 3 {
		t.Errorf("%d invalid fields, want 3\n%s", n, out)
	}
	for _, f := range regexp.MustCompile(`<(?:input|select)\b[^>]*>`).FindAllString(out, -1) {
		bad := strings.Contains(f, `aria-invalid="true"`)
		want := strings.Contains(f, `id="cfp-title"`) || strings.Contains(f, `id="cfp-email"`) || strings.Contains(f, `id="cfp-consent"`)
		if bad != want {
			t.Errorf("aria-invalid on the wrong field: %s", f)
		}
	}
	// every id an aria-describedby names exists
	for _, m := range regexp.MustCompile(`aria-describedby="([^"]*)"`).FindAllStringSubmatch(out, -1) {
		for _, id := range strings.Fields(m[1]) {
			if !strings.Contains(out, `id="`+id+`"`) {
				t.Errorf("aria-describedby names missing id %q", id)
			}
		}
	}
	alert := strings.Index(out, `id="cfp-alert"`)
	if alert < 0 || alert > strings.Index(out, "<form") || !strings.Contains(out, `id="cfp-alert" class="cfp-alert" tabindex="-1"`) {
		t.Errorf("alert missing or not above the form:\n%s", out)
	}
	if n := strings.Count(out, `role="alert"`); n != 1 {
		t.Errorf("%d alerts", n)
	}
	for _, want := range []string{`href="#cfp-title"`, `href="#cfp-email"`, `href="#cfp-consent"`, `id="cfp-title-err"`, `id="cfp-consent-err"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(out, "script") || strings.Contains(out, "ZgotmplZ") || strings.Contains(out, "<no value>") {
		t.Errorf("junk in f reached the page:\n%s", out)
	}
	clean := renderSection(t, "cfp_form", cfpContent(t, "/call-for-proposals", nil, cfpOpenAt, "f"))
	if strings.Contains(clean, `aria-invalid="true"`) || strings.Contains(clean, `class="cfp-err"`) || strings.Contains(clean, `id="cfp-alert"`) {
		t.Errorf("error state without an error:\n%s", clean)
	}
}

func TestCFPStatusRender(t *testing.T) {
	out := renderSection(t, "cfp_status", cfpContent(t, "/call-for-proposals", map[string]string{"cfp": "sent"}, cfpOpenAt, "s"))
	if !strings.Contains(out, `<section class="cfp-status"`) || !strings.Contains(out, `<p role="status">Thank you.`) || strings.Contains(out, `role="alert"`) {
		t.Errorf("status:\n%s", out)
	}
	out = renderSection(t, "cfp_status", cfpContent(t, "/call-for-proposals", map[string]string{"cfp": "closed"}, time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC), "s"))
	if !strings.Contains(out, `<p role="alert">The call for proposals is closed.`) {
		t.Errorf("alert status:\n%s", out)
	}
}

// Every field of the form has exactly one label that points at it, required
// fields say so, the honeypot is hidden and nothing needs a textarea.
func TestCFPFormLabels(t *testing.T) {
	for _, path := range []string{"/call-for-proposals", "/cfp-edit"} {
		out := renderSection(t, "cfp_form", cfpContent(t, path, map[string]string{"token": routeToken}, cfpOpenAt, "f"))
		if strings.Contains(out, "<textarea") {
			t.Error("textarea in the form: the host allows no changing text inside it")
		}
		// the long texts are one-line inputs the page script turns into text areas
		for _, name := range []string{"abstract", "notes", "bio"} {
			if !regexp.MustCompile(`<input id="cfp-` + name + `" name="` + name + `" data-rows="\d+"`).MatchString(out) {
				t.Errorf("%s: %s is not marked for a text area", path, name)
			}
		}
		fields := regexp.MustCompile(`<(?:input|select)\b[^>]*>`).FindAllString(out, -1)
		seen := 0
		for _, f := range fields {
			if strings.Contains(f, `type="hidden"`) {
				continue
			}
			m := regexp.MustCompile(`\bid="([^"]+)"`).FindStringSubmatch(f)
			if m == nil {
				t.Errorf("%s: field without id: %s", path, f)
				continue
			}
			seen++
			if n := strings.Count(out, `<label for="`+m[1]+`"`); n != 1 {
				t.Errorf("%s: %s has %d labels", path, m[1], n)
			}
			if strings.Contains(f, `name="website"`) {
				continue
			}
			for _, name := range []string{"title", "abstract", "name", "email", "format", "consent"} {
				if strings.Contains(f, `name="`+name+`"`) && !strings.Contains(f, "required") {
					t.Errorf("%s: %s is not required", path, name)
				}
			}
		}
		if seen < 8 {
			t.Errorf("%s: only %d fields", path, seen)
		}
		if !strings.Contains(out, `<div class="cfp-hp" hidden><label for="cfp-website">`) {
			t.Errorf("%s: honeypot is not hidden", path)
		}
	}
}

func answerContent(t *testing.T, q map[string]string, row string) map[string]any {
	t.Helper()
	(&cfpPageHost{settings: pageSettings, editable: row}).install(t)
	fixedClock(t, time.Date(2027, 3, 1, 6, 30, 0, 0, time.UTC))
	return content(t, fill(t, answerPage(q)), "a")
}

func TestRenderCFPAnswerOpen(t *testing.T) {
	out := renderSection(t, "cfp_answer", answerContent(t, map[string]string{"token": routeToken}, answerRow))
	for _, want := range []string{"Accepted: Fast pages", "Talk, 30 minutes, Web track", "Please answer by 20 March.", `action="/p/agenda/cfp/answer"`, `method="post"`,
		`name="token" value="` + routeToken + `"`, `name="action" value="confirm"`, `name="action" value="decline"`, `name="ft"`,
		`<div class="cfp-hp" hidden>`, "Yes, I will speak", "I can no longer come"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s\n%s", want, out)
		}
	}
	body := out[strings.Index(out, "</style>"):] // the shared style partial has media rules
	for _, bad := range []string{"ZgotmplZ", "<no value>", "@", "style=", "<script"} {
		if strings.Contains(body, bad) {
			t.Errorf("unexpected %q\n%s", bad, body)
		}
	}
	if n := strings.Count(out, "<form"); n != 2 {
		t.Errorf("forms = %d", n)
	}
	for _, id := range regexp.MustCompile(`\bid="([^"]+)"`).FindAllStringSubmatch(out, -1) {
		if strings.Count(out, `<label for="`+id[1]+`"`) != 1 {
			t.Errorf("%s has no single label", id[1])
		}
	}
}

func TestRenderCFPAnswerGone(t *testing.T) {
	out := renderSection(t, "cfp_answer", answerContent(t, map[string]string{"token": routeToken}, `null`))
	if strings.Contains(out, "<form") || !strings.Contains(out, `<p role="alert">This form or link has expired`) {
		t.Errorf("gone:\n%s", out)
	}
	out = renderSection(t, "cfp_answer", answerContent(t, map[string]string{"token": routeToken, "cfp": "confirmed"}, `null`))
	if strings.Contains(out, "<form") || !strings.Contains(out, `<p role="status">Thank you. You are on the agenda`) {
		t.Errorf("confirmed:\n%s", out)
	}
	if out := renderSection(t, "cfp_answer", nil); strings.Contains(out, "<section") || strings.Contains(out, "<form") {
		t.Errorf("nil content printed markup:\n%s", out)
	}
}

// A stored line break must not be joined away by the one-line input: the input
// shows a space and data-value carries the real text for the page script.
func TestCFPFormKeepsLineBreaks(t *testing.T) {
	(&cfpPageHost{settings: pageSettings, editable: `{"id":7,"title":"T","abstract":"First.\nSecond.","format":"Talk","level":"","track":"","notes":"a\r\nb","email":"ada@example.org","name":"Ada","bio":"x\ny","links":[]}`}).install(t)
	fixedClock(t, cfpOpenAt)
	out := renderSection(t, "cfp_form", content(t, fill(t, cfpPage("/cfp-edit", map[string]string{"token": routeToken})), "f"))
	for _, want := range []string{"value=\"First. Second.\" data-value=\"First.\nSecond.\"", `value="x y" data-value="x` + "\ny\""} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n%s", want, out)
		}
	}
	if regexp.MustCompile(`<input[^>]*name="abstract"[^>]*\svalue="[^"]*\n`).MatchString(out) {
		t.Error("a line break is left in the input value")
	}
}
