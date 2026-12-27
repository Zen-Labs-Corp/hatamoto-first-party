package main

import (
	"bytes"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	textparse "text/template/parse"
)

// sectionFiles lists every section and partial template of the plugin.
func sectionFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, glob := range []string{"sections/*.html", "partials/*.html"} {
		f, err := filepath.Glob(glob)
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

// renderSection renders the section type with the given content, through
// html/template as the host's section renderer does.
func renderSection(t *testing.T, typ string, content map[string]any) string {
	t.Helper()
	tpl, err := template.ParseFiles(append([]string{"sections/" + typ + ".html"}, partialFiles(t)...)...)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := tpl.ExecuteTemplate(&b, "section-"+typ, map[string]any{"Content": content, "Page": map[string]any{"Path": "/posts/a"}}); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// The host refuses a whole plugin template pack that breaks its markup rules,
// so every section and partial is checked against the same banned list here.
func TestSectionsAvoidBannedMarkup(t *testing.T) {
	routes := map[string]bool{}
	for _, r := range loadManifest(t).Routes {
		if r.Public && r.Method == "POST" {
			routes["/p/members"+r.Path] = true
		}
	}
	for _, file := range sectionFiles(t) {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)
		lower := strings.ToLower(src)
		for _, bad := range []string{"<textarea", "<script", "<meta", "<iframe", "<svg", "<link", "<object", "<embed", "<base", "<noscript",
			"<dialog", "<template", "<title", "<math", "formaction", "http-equiv", "srcdoc", "xlink:href", "javascript:", "data:", "vbscript:"} {
			if strings.Contains(lower, bad) {
				t.Errorf("%s contains %q", file, bad)
			}
		}
		if regexp.MustCompile(`(?i)\son\w+\s*=`).MatchString(src) {
			t.Errorf("%s has an on* attribute", file)
		}
		if strings.HasPrefix(file, "sections/") {
			base := strings.TrimSuffix(filepath.Base(file), ".html")
			if strings.Contains(base, "-") || !strings.Contains(src, `{{define "section-`+base+`"}}`) {
				t.Errorf("%s does not define section-%s", file, base)
			}
		}
		if regexp.MustCompile(`<input\s*\{\{`).MatchString(src) {
			t.Errorf("%s switches an attribute with an action inside a tag", file)
		}
		// Printing actions sit in text or quoted attribute values only: no
		// action directly inside a tag outside quotes.
		if regexp.MustCompile(`<[a-z][^>"']*\{\{`).MatchString(src) {
			t.Errorf("%s has an action inside a tag outside quotes", file)
		}
		for _, f := range regexp.MustCompile(`(?s)<form[^>]*>`).FindAllString(src, -1) {
			if f == `<form method="get" action="/directory">` && file == "sections/members_directory.html" {
				continue
			}
			m := regexp.MustCompile(`^<form method="post" action="([^"]+)"( data-hm-attr)?>$`).FindStringSubmatch(f)
			if m == nil || !routes[m[1]] {
				t.Errorf("%s: form is not a POST to a declared public route: %s", file, f)
			}
		}
	}
}

// The consent record names the page the form sits on, whatever the owner put
// in the section's source content.
func TestSignupSectionPostsPagePath(t *testing.T) {
	for _, content := range []map[string]any{{}, {"source": "newsletter"}} {
		out := renderSection(t, "members_signup", content)
		if !strings.Contains(out, `name="page" value="/posts/a"`) {
			t.Errorf("content %v: page not the page path: %s", content, out)
		}
	}
	if out := renderSection(t, "members_signup", map[string]any{}); !strings.Contains(out, `data-hm-attr`) {
		t.Errorf("the form does not ask core for the arrival touch: %s", out)
	}
	if out := renderSection(t, "members_signup", map[string]any{}); !strings.Contains(out, `name="source" value="/posts/a"`) {
		t.Errorf("source does not default to the page path: %s", out)
	}
	if out := renderSection(t, "members_signup", map[string]any{"source": "newsletter"}); !strings.Contains(out, `name="source" value="newsletter"`) {
		t.Errorf("owner source lost: %s", out)
	}
}

func TestSignupPlaceholder(t *testing.T) {
	if out := renderSection(t, "members_signup", map[string]any{}); !strings.Contains(out, `autocomplete="email" placeholder="Your email"`) || !strings.Contains(out, "<label>Email<input") {
		t.Errorf("signup input: %s", out)
	}
}

func TestSectionEmailAutocomplete(t *testing.T) {
	re := regexp.MustCompile(`<input[^>]*type="email"[^>]*>`)
	for typ, content := range map[string]map[string]any{
		"members_signin":  {},
		"members_signup":  {},
		"members_pricing": pricingSample(true),
	} {
		inputs := re.FindAllString(renderSection(t, typ, content), -1)
		if len(inputs) == 0 {
			t.Errorf("%s renders no email input", typ)
		}
		for _, in := range inputs {
			if !strings.Contains(in, `autocomplete="email"`) {
				t.Errorf("%s: %s lacks autocomplete", typ, in)
			}
		}
	}
}

// The host refuses a plugin section or partial, without a word in the page
// beyond "unknown section type", when an action stands where its markup rule
// forbids one. This is a port of the host's structural check for plugin
// templates (checkPluginActions in the render package), without its HTML
// tokenizer: a printing action may stand in text or entirely inside a quoted
// attribute value; if/range/with and {{template}} may stand in text only; each
// branch starts and ends in text; no action forms the scheme of a URL value.
func TestSectionsPassHostActionRule(t *testing.T) {
	for _, file := range sectionFiles(t) {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		trees, err := textparse.Parse(file, string(raw), "{{", "}}", ruleFuncs)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		for name, tr := range trees {
			if err := checkActions(tr.Root); err != nil {
				t.Errorf("%s (%s): %v", file, name, err)
			}
		}
	}
}

func TestHostActionRuleRefusesActionsInTags(t *testing.T) {
	bad := []string{
		`<a href="/x{{if .a}}?a=1{{end}}">x</a>`,
		`<input{{if .a}} checked{{end}}>`,
		`<p {{.a}}>x</p>`,
		`<p class={{.a}}>x</p>`,
		`<a href="{{.a}}:x">x</a>`,
		`<!-- {{.a}} -->`,
		`{{if .a}}<p class="{{end}}x">`,
	}
	for _, src := range bad {
		trees, err := textparse.Parse("t", src, "{{", "}}", map[string]any{})
		if err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		if checkActions(trees["t"].Root) == nil {
			t.Errorf("%q passes the rule", src)
		}
	}
	for _, src := range []string{`<a href="{{.a}}">{{.b}}</a>`, `{{if .a}}<input value="{{.v}}" checked>{{else}}<input>{{end}}`, `<a href="/x?a={{.a}}">x</a>`} {
		trees, err := textparse.Parse("t", src, "{{", "}}", map[string]any{})
		if err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		if err := checkActions(trees["t"].Root); err != nil {
			t.Errorf("%q: %v", src, err)
		}
	}
}

// ruleFuncs declares the template functions the sections call, for the parser.
var ruleFuncs = map[string]any{"eq": strings.EqualFold, "not": strings.EqualFold, "and": strings.EqualFold, "or": strings.EqualFold, "len": strings.EqualFold, "index": strings.EqualFold, "printf": strings.EqualFold, "print": strings.EqualFold, "html": strings.EqualFold, "urlquery": strings.EqualFold, "ne": strings.EqualFold, "lt": strings.EqualFold, "le": strings.EqualFold, "gt": strings.EqualFold, "ge": strings.EqualFold, "slice": strings.EqualFold, "println": strings.EqualFold, "call": strings.EqualFold, "js": strings.EqualFold}

type ruleKind int

const (
	rulePrint ruleKind = iota
	ruleControl
)

// checkActions judges a branch, then each if/range/with body in it on its own.
// Each action is replaced by an inert token and the text is scanned for tags.
func checkActions(l *textparse.ListNode) error {
	if l == nil {
		return nil
	}
	var b strings.Builder
	var kinds []ruleKind
	var bodies []*textparse.ListNode
	token := func(k ruleKind) {
		b.WriteString("hmact" + strconv.Itoa(len(kinds)) + "x")
		kinds = append(kinds, k)
	}
	for _, n := range l.Nodes {
		switch x := n.(type) {
		case *textparse.TextNode:
			b.Write(x.Text)
		case *textparse.ActionNode:
			token(rulePrint)
		case *textparse.IfNode:
			token(ruleControl)
			bodies = append(bodies, x.List, x.ElseList)
		case *textparse.RangeNode:
			token(ruleControl)
			bodies = append(bodies, x.List, x.ElseList)
		case *textparse.WithNode:
			token(ruleControl)
			bodies = append(bodies, x.List, x.ElseList)
		default: // template call, break, continue
			token(ruleControl)
		}
	}
	if err := ruleScan(b.String(), kinds); err != nil {
		return err
	}
	for _, body := range bodies {
		if err := checkActions(body); err != nil {
			return err
		}
	}
	return nil
}

var ruleToken = regexp.MustCompile(`hmact(\d+)x`)

// has reports the tokens in s.
func ruleTokens(s string) [][]int { return ruleToken.FindAllStringSubmatchIndex(s, -1) }

func ruleScan(src string, kinds []ruleKind) error {
	i := 0
	for i < len(src) {
		switch {
		case strings.HasPrefix(src[i:], "<!--"):
			end := strings.Index(src[i:], "-->")
			if end < 0 {
				return ruleError("a branch ends inside a comment")
			}
			if len(ruleTokens(src[i:i+end])) > 0 {
				return ruleError("an action inside a comment")
			}
			i += end + 3
		case strings.HasPrefix(src[i:], "</") && i+2 < len(src) && ruleLetter(src[i+2]):
			end := strings.IndexByte(src[i:], '>')
			if end < 0 {
				return ruleError("a branch ends inside a tag")
			}
			if len(ruleTokens(src[i:i+end])) > 0 {
				return ruleError("an action inside an end tag")
			}
			i += end + 1
		case src[i] == '<' && i+1 < len(src) && ruleLetter(src[i+1]):
			end, spans, err := ruleReadTag(src, i)
			if err != nil {
				return err
			}
			tag := src[i:end]
			for _, m := range ruleTokens(tag) {
				if kinds[ruleAtoi(tag[m[2]:m[3]])] != rulePrint {
					return ruleError("a control action or template call inside a tag")
				}
				in := false
				for _, sp := range spans {
					in = in || (m[0] >= sp.start && m[1] <= sp.end)
				}
				if !in {
					return ruleError("an action in a tag name, an attribute name or an unquoted value")
				}
			}
			for _, sp := range spans {
				if ruleURLAttrs[sp.name] && !ruleURLOK(tag[sp.start:sp.end]) {
					return ruleError(sp.name + " value: an action forms part of the URL scheme")
				}
			}
			name := strings.ToLower(ruleTagName(tag))
			i = end
			if ruleRawTextTags[name] {
				close := strings.Index(strings.ToLower(src[i:]), "</"+name)
				if close < 0 {
					return ruleError("a branch ends inside a raw-text element")
				}
				if len(ruleTokens(src[i:i+close])) > 0 {
					return ruleError("an action inside a raw-text element")
				}
				i += close
			}
		default:
			i++
		}
	}
	return nil
}

type ruleError string

func (e ruleError) Error() string { return string(e) }

func ruleAtoi(s string) int { n, _ := strconv.Atoi(s); return n }

func ruleLetter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

func ruleSpace(c byte) bool { return c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == '\f' }

func ruleTagName(tag string) string {
	i := 1
	for i < len(tag) && !ruleSpace(tag[i]) && tag[i] != '/' && tag[i] != '>' {
		i++
	}
	return tag[1:i]
}

var ruleRawTextTags = map[string]bool{
	"script": true, "style": true, "textarea": true, "title": true, "xmp": true,
	"iframe": true, "noembed": true, "noframes": true, "noscript": true, "plaintext": true,
}

var ruleURLAttrs = map[string]bool{
	"href": true, "src": true, "action": true, "formaction": true, "poster": true,
	"cite": true, "data": true, "background": true, "xlink:href": true,
}

type ruleQuoted struct {
	name       string
	start, end int
}

// ruleReadTag reads the start tag at src[i] the way the HTML tokenizer does and
// returns where it ends and its quoted attribute values (offsets within the tag).
func ruleReadTag(src string, from int) (int, []ruleQuoted, error) {
	s := src[from:]
	n := len(s)
	i := 1
	skip := func() {
		for i < n && ruleSpace(s[i]) {
			i++
		}
	}
	for i < n && !ruleSpace(s[i]) && s[i] != '/' && s[i] != '>' {
		i++
	}
	var spans []ruleQuoted
	skip()
	for i < n && s[i] != '>' {
		start := i
		for i < n {
			c := s[i]
			if c == '=' && i == start {
				i++
				continue
			}
			if c == '=' || ruleSpace(c) || c == '/' || c == '>' {
				break
			}
			i++
		}
		name := strings.ToLower(s[start:i])
		skip()
		switch {
		case i < n && s[i] == '/':
			i++
		case i < n && s[i] == '=':
			i++
			skip()
			switch {
			case i >= n || s[i] == '>':
			case s[i] == '"' || s[i] == '\'':
				j := strings.IndexByte(s[i+1:], s[i])
				if j < 0 {
					return 0, nil, ruleError("a branch ends inside a tag")
				}
				spans = append(spans, ruleQuoted{name, i + 1, i + 1 + j})
				i += j + 2
			default:
				for i < n && !ruleSpace(s[i]) && s[i] != '>' {
					i++
				}
			}
		}
		skip()
	}
	if i >= n {
		return 0, nil, ruleError("a branch ends inside a tag")
	}
	return from + i + 1, spans, nil
}

// ruleURLOK: an action may not contribute to the scheme, the part of the
// value before its first '/', '?' or '#'. Fine: no action there; one action at
// the very start followed by text with no ':' or '&'; or literal text before
// the first action that starts with http:, https:, mailto: or tel:.
func ruleURLOK(val string) bool {
	head := val
	if i := strings.IndexAny(val, "/?#"); i >= 0 {
		head = val[:i]
	}
	occ := ruleTokens(head)
	if len(occ) == 0 {
		return true
	}
	if occ[0][0] == 0 {
		return len(occ) == 1 && !strings.ContainsAny(head[occ[0][1]:], ":&")
	}
	lit := strings.ToLower(head[:occ[0][0]])
	for _, p := range []string{"http:", "https:", "mailto:", "tel:"} {
		if strings.HasPrefix(lit, p) {
			return true
		}
	}
	return false
}

// TestTemplateDefinesAreNamesCoreAccepts mirrors core's pluginreg vet(): a
// section may define only section-<type> and plugin/members/<name>, a partial
// only plugin/members/<name>. Any other define makes core reject every
// template of the plugin, which html/template alone does not notice.
func TestTemplateDefinesAreNamesCoreAccepts(t *testing.T) {
	define := regexp.MustCompile(`\{\{-?\s*define\s+"([^"]*)"`)
	own := regexp.MustCompile(`^plugin/members/[A-Za-z][A-Za-z0-9_]*$`)
	for _, file := range sectionFiles(t) {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		base := strings.TrimSuffix(filepath.Base(file), ".html")
		for _, m := range define.FindAllStringSubmatch(string(raw), -1) {
			name := m[1]
			if strings.HasPrefix(file, "sections/") && name == "section-"+base {
				continue
			}
			if !own.MatchString(name) {
				t.Errorf("%s defines %q: core accepts only section-%s and plugin/members/<name>", file, name, base)
			}
		}
	}
}

// partialFiles lists every partial template, as the host loads them with a section.
func partialFiles(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("partials/*.html")
	if err != nil || len(files) == 0 {
		t.Fatal("no partials found")
	}
	return files
}
