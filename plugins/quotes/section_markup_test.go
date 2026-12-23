package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"text/template/parse"
)

// The host rejects every template of a plugin whose markup breaks its
// structural rule (PLUGIN_API.md, "Template functions, partials and
// sections"), and says nothing at the default log level. This is a copy of
// that rule, written without the HTML tokenizer: each branch of the template
// is scanned on its own, starting in text. A printing action may sit in text
// or wholly inside a quoted attribute value; {{if}}, {{range}}, {{with}} and
// {{template}} only in text; and a branch must end in text.

type markupState int

const (
	inText markupState = iota
	inTagName
	inTag
	inAttrName
	inAfterEq
	inUnquoted
	inQuoted
	inComment
	inRawText
	inEndTag
)

var rawTextTags = map[string]bool{"script": true, "style": true, "textarea": true, "title": true, "xmp": true,
	"iframe": true, "noembed": true, "noframes": true, "noscript": true, "plaintext": true}

// scanBranch reads one branch. Control actions are the byte 0x01, printing
// actions the byte 0x02; both are placed in the text where the action stood.
func scanBranch(src string) (problems []string) {
	st, quote, tag, raw := inText, byte(0), "", ""
	for i := 0; i < len(src); i++ {
		c := src[i]
		if c == 0x01 || c == 0x02 {
			kind := map[byte]string{1: "control action", 2: "printing action"}[c]
			ok := st == inText || (c == 0x02 && st == inQuoted)
			if !ok {
				problems = append(problems, kind+" in a tag, comment or raw-text element near "+nearText(src, i))
			}
			continue
		}
		switch st {
		case inText:
			if c == '<' && i+1 < len(src) {
				switch n := src[i+1]; {
				case n == 0x01 || n == 0x02:
					problems = append(problems, "action in a tag name near "+nearText(src, i))
				case n == '!' && strings.HasPrefix(src[i:], "<!--"):
					st = inComment
					i += 3
				case n == '/':
					st = inEndTag
				case n >= 'a' && n <= 'z' || n >= 'A' && n <= 'Z':
					st, tag = inTagName, ""
				}
			}
		case inEndTag:
			if c == '>' {
				st = inText
			}
		case inComment:
			if strings.HasPrefix(src[i:], "-->") {
				st = inText
				i += 2
			}
		case inRawText:
			if strings.HasPrefix(strings.ToLower(src[i:]), "</"+raw) {
				st = inEndTag
			}
		case inTagName:
			switch {
			case c == '>':
				st = afterTag(tag, &raw)
			case c == ' ' || c == '\n' || c == '\t' || c == '\r' || c == '/':
				st = inTag
			default:
				tag += strings.ToLower(string(c))
			}
		case inTag:
			switch {
			case c == '>':
				st = afterTag(tag, &raw)
			case c != ' ' && c != '\n' && c != '\t' && c != '\r' && c != '/':
				st = inAttrName
			}
		case inAttrName:
			switch {
			case c == '=':
				st = inAfterEq
			case c == '>':
				st = afterTag(tag, &raw)
			case c == ' ' || c == '\n' || c == '\t' || c == '\r':
				st = inTag
			}
		case inAfterEq:
			switch {
			case c == '"' || c == '\'':
				st, quote = inQuoted, c
			case c == '>':
				st = afterTag(tag, &raw)
			case c != ' ' && c != '\n' && c != '\t' && c != '\r':
				st = inUnquoted
			}
		case inUnquoted:
			switch {
			case c == '>':
				st = afterTag(tag, &raw)
			case c == ' ' || c == '\n' || c == '\t' || c == '\r':
				st = inTag
			}
		case inQuoted:
			if c == quote {
				st = inTag
			}
		}
	}
	if st != inText && st != inRawText {
		problems = append(problems, "branch does not end in text")
	}
	if st == inRawText {
		problems = append(problems, "branch ends inside a raw-text element")
	}
	return problems
}

func afterTag(tag string, raw *string) markupState {
	if rawTextTags[tag] {
		*raw = tag
		return inRawText
	}
	return inText
}

func nearText(s string, i int) string {
	lo, hi := max(i-30, 0), min(i+30, len(s))
	return strings.NewReplacer("\x01", "{{ctl}}", "\x02", "{{print}}").Replace(s[lo:hi])
}

// branchSource is the text of a list with actions as placeholders; nested
// branches are returned separately and scanned on their own.
func branchSource(l *parse.ListNode, branches *[]*parse.ListNode) string {
	var sb strings.Builder
	if l == nil {
		return ""
	}
	for _, n := range l.Nodes {
		switch n := n.(type) {
		case *parse.TextNode:
			sb.Write(n.Text)
		case *parse.ActionNode:
			sb.WriteByte(0x02)
		case *parse.IfNode:
			sb.WriteByte(0x01)
			*branches = append(*branches, n.List, n.ElseList)
		case *parse.RangeNode:
			sb.WriteByte(0x01)
			*branches = append(*branches, n.List, n.ElseList)
		case *parse.WithNode:
			sb.WriteByte(0x01)
			*branches = append(*branches, n.List, n.ElseList)
		case *parse.TemplateNode:
			sb.WriteByte(0x01)
		case *parse.BreakNode, *parse.ContinueNode:
			sb.WriteByte(0x01)
		}
	}
	return sb.String()
}

func markupProblems(t *testing.T, name, src string) []string {
	t.Helper()
	trees, err := parse.Parse(name, src, "{{", "}}", map[string]any{})
	if err != nil {
		// Functions are not known here; parse again with the builtins the sections use.
		trees, err = parse.Parse(name, src, "{{", "}}", map[string]any{"eq": 0, "and": 0, "or": 0, "not": 0, "len": 0, "index": 0, "print": 0, "printf": 0})
	}
	if err != nil {
		t.Fatalf("%s does not parse: %v", name, err)
	}
	var out []string
	for tn, tree := range trees {
		queue := []*parse.ListNode{tree.Root}
		for len(queue) > 0 {
			l := queue[0]
			queue = queue[1:]
			if l == nil {
				continue
			}
			for _, p := range scanBranch(branchSource(l, &queue)) {
				out = append(out, tn+": "+p)
			}
		}
	}
	return out
}

func TestSectionActionsStayInText(t *testing.T) {
	files, err := filepath.Glob("sections/*.html")
	if err != nil || len(files) == 0 {
		t.Fatalf("no sections found: %v", err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range markupProblems(t, file, string(raw)) {
			t.Errorf("%s: %s", file, p)
		}
	}
}

// The scanner itself: what the host accepts and refuses.
func TestMarkupScannerMatchesTheHostRule(t *testing.T) {
	ok := []string{
		`<p class="a {{.X}}" title='{{.Y}}'>x</p>`,
		`{{if .X}}<input checked>{{else}}<input>{{end}}`,
		`<ul>{{range .Xs}}<li>{{.}}</li>{{end}}</ul>`,
		`<div>{{template "x" .}}</div>`,
		`<style>.a{color:red}</style>`,
		`<a href="{{.X}}">{{.Y}}</a>`,
	}
	bad := []string{
		`<input{{if .X}} checked{{end}}>`,
		`<input {{if .X}}checked{{end}}>`,
		`<p class="{{if .X}}a{{end}}">`,
		`<p {{.Attr}}>`,
		`<p class={{.X}}>`,
		`<{{.Tag}}>`,
		`<!-- {{.X}} -->`,
		`<style>.a{color:{{.X}}}</style>`,
		`<div class="{{template "x" .}}">`,
		`{{if .X}}<input checked{{end}}`,
	}
	for _, src := range ok {
		if p := markupProblems(t, "ok", src); len(p) > 0 {
			t.Errorf("%s refused: %v", src, p)
		}
	}
	for _, src := range bad {
		if p := markupProblems(t, "bad", src); len(p) == 0 {
			t.Errorf("%s accepted", src)
		}
	}
}
