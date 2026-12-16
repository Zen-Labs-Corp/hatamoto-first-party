package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"text/template/parse"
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
func TestSectionsObeyHostStructure(t *testing.T) {
	files, err := filepath.Glob("sections/*.html")
	if err != nil || len(files) == 0 {
		t.Fatalf("no sections found: %v", err)
	}
	partials, err := filepath.Glob("partials/*.html")
	if err != nil || len(partials) == 0 {
		t.Fatalf("no partials found: %v", err)
	}
	for _, file := range append(files, partials...) {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range checkStructure(file, string(raw)) {
			t.Error(p)
		}
	}
}
