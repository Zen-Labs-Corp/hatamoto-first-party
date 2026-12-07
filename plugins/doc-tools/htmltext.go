package main

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// toMarkdown renders a doc as Markdown: the title, the description and the
// body converted from the sanitised HTML the editor stores. Markup the format
// cannot say is reduced to its text; nothing but code fences keeps HTML.
func toMarkdown(title, description, bodyHTML string) string {
	parts := []string{"# " + collapse(title)}
	if d := collapse(description); d != "" {
		parts = append(parts, escapeLine(d))
	}
	if body := blocks(parseBody(bodyHTML)); len(body) > 0 {
		parts = append(parts, body...)
	}
	return strings.Join(parts, "\n\n") + "\n"
}

// plainText reduces HTML to its text with single spaces, cut to at most max
// runes on a word boundary.
func plainText(bodyHTML string, max int) string {
	var sb strings.Builder
	gatherText(parseBody(bodyHTML), &sb)
	s := strings.Join(strings.Fields(sb.String()), " ")
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	cut := []rune(s)[:max+1]
	if cut[max] != ' ' {
		if i := lastSpace(cut[:max]); i > 0 {
			return string(cut[:i])
		}
	}
	return strings.TrimSpace(string(cut[:max]))
}

func lastSpace(r []rune) int {
	for i := len(r) - 1; i >= 0; i-- {
		if r[i] == ' ' {
			return i
		}
	}
	return -1
}

func parseBody(s string) *html.Node {
	ctx := &html.Node{Type: html.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := html.ParseFragment(strings.NewReader(s), ctx)
	root := &html.Node{Type: html.ElementNode, DataAtom: atom.Div, Data: "div"}
	if err != nil {
		return root
	}
	for _, n := range nodes {
		root.AppendChild(n)
	}
	return root
}

// dropped elements carry no readable text.
var dropped = map[string]bool{"script": true, "style": true, "template": true, "iframe": true, "head": true, "noscript": true}

var blockTags = map[string]bool{
	"address": true, "article": true, "aside": true, "blockquote": true, "details": true, "dd": true,
	"div": true, "dl": true, "dt": true, "fieldset": true, "figcaption": true, "figure": true,
	"footer": true, "form": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true,
	"h6": true, "header": true, "hr": true, "li": true, "main": true, "nav": true, "ol": true,
	"p": true, "pre": true, "section": true, "summary": true, "table": true, "ul": true,
}

func gatherText(n *html.Node, sb *strings.Builder) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch {
		case c.Type == html.TextNode:
			sb.WriteString(c.Data)
		case c.Type != html.ElementNode || dropped[c.Data]:
		default:
			gatherText(c, sb)
			if blockTags[c.Data] || c.Data == "br" || c.Data == "tr" || c.Data == "td" || c.Data == "th" {
				sb.WriteByte(' ')
			}
		}
	}
}

func hasClass(n *html.Node, class string) bool {
	for _, a := range n.Attr {
		if a.Key == "class" {
			for _, c := range strings.Fields(a.Val) {
				if c == class {
					return true
				}
			}
		}
	}
	return false
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// calloutKinds maps the hm-callout modifier to the alert marker.
var calloutKinds = map[string]string{"note": "NOTE", "tip": "TIP", "warning": "WARNING", "danger": "CAUTION"}

func calloutKind(n *html.Node) string {
	for kind, marker := range calloutKinds {
		if hasClass(n, "hm-callout--"+kind) {
			return marker
		}
	}
	return ""
}

// blocks converts the children of n to Markdown blocks. Inline children that
// sit directly between blocks form a paragraph of their own.
func blocks(n *html.Node) []string {
	var out []string
	var run strings.Builder
	flush := func() {
		if s := strings.TrimSpace(run.String()); s != "" {
			out = append(out, escapeLines(s))
		}
		run.Reset()
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && blockTags[c.Data] || c.Type == html.ElementNode && c.Data == "table" {
			flush()
			out = append(out, block(c)...)
			continue
		}
		run.WriteString(inline(c))
	}
	flush()
	return out
}

func block(n *html.Node) []string {
	if dropped[n.Data] {
		return nil
	}
	switch n.Data {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		if s := strings.TrimSpace(inlineChildren(n)); s != "" {
			return []string{strings.Repeat("#", int(n.Data[1]-'0')) + " " + s}
		}
		return nil
	case "p":
		if s := strings.TrimSpace(inlineChildren(n)); s != "" {
			return []string{escapeLines(s)}
		}
		return nil
	case "hr":
		return []string{"---"}
	case "ul", "ol":
		if s := list(n); s != "" {
			return []string{s}
		}
		return nil
	case "blockquote":
		return quote(blocks(n))
	case "table":
		if s := table(n); s != "" {
			return []string{s}
		}
		return nil
	case "pre":
		return []string{fence(n, "")}
	case "figure":
		if hasClass(n, "hm-code") {
			if s := titledCode(n); s != "" {
				return []string{s}
			}
		}
	case "div", "aside":
		if marker := calloutKind(n); marker != "" {
			return callout(n, marker)
		}
	}
	return blocks(n)
}

func quote(inner []string) []string {
	if len(inner) == 0 {
		return nil
	}
	return []string{prefixLines(strings.Join(inner, "\n\n"), "> ", ">")}
}

// prefixLines puts prefix before every line; an empty line gets blank.
func prefixLines(s, prefix, blank string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if l == "" {
			lines[i] = blank
		} else {
			lines[i] = prefix + l
		}
	}
	return strings.Join(lines, "\n")
}

func callout(n *html.Node, marker string) []string {
	title := ""
	body := &html.Node{Type: html.ElementNode, Data: "div"}
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode && hasClass(c, "hm-callout__title") && title == "" {
			title = collapse(inlineChildren(c))
		} else {
			n.RemoveChild(c)
			body.AppendChild(c)
		}
		c = next
	}
	lines := []string{"[!" + marker + "]"}
	if title != "" {
		lines = append(lines, "**"+title+"**")
	}
	text := strings.Join(lines, "\n")
	if inner := blocks(body); len(inner) > 0 {
		text += "\n\n" + strings.Join(inner, "\n\n")
	}
	return []string{prefixLines(text, "> ", ">")}
}

func titledCode(fig *html.Node) string {
	var caption string
	var pre *html.Node
	var find func(*html.Node)
	find = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			switch {
			case c.Type != html.ElementNode:
			case c.Data == "figcaption" && caption == "":
				caption = collapse(textOf(c))
			case c.Data == "pre" && pre == nil:
				pre = c
			default:
				find(c)
			}
		}
	}
	find(fig)
	if pre == nil {
		return ""
	}
	title := ""
	if caption != "" {
		title = ` title="` + strings.ReplaceAll(caption, `"`, `'`) + `"`
	}
	return fence(pre, title)
}

// fence renders a pre element as a fenced block; extra follows the language.
func fence(pre *html.Node, extra string) string {
	lang := ""
	var code *html.Node
	for c := pre.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == "code" {
			code = c
			break
		}
	}
	src := pre
	if code != nil {
		src = code
		for _, cl := range strings.Fields(attr(code, "class")) {
			if l, ok := strings.CutPrefix(cl, "language-"); ok {
				lang = l
				break
			}
		}
	}
	text := strings.TrimRight(textOf(src), "\n")
	mark := "```"
	for strings.Contains(text, mark) {
		mark += "`"
	}
	info := lang + extra
	if lang == "" && extra != "" {
		info = strings.TrimPrefix(extra, " ")
	}
	return mark + info + "\n" + text + "\n" + mark
}

// textOf is the text of n with its line breaks kept (code blocks).
func textOf(n *html.Node) string {
	var sb strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			switch {
			case c.Type == html.TextNode:
				sb.WriteString(c.Data)
			case c.Type == html.ElementNode && c.Data == "br":
				sb.WriteByte('\n')
			case c.Type == html.ElementNode && !dropped[c.Data]:
				walk(c)
			}
		}
	}
	walk(n)
	return sb.String()
}

func list(n *html.Node) string {
	var items []string
	num := 1
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode || c.Data != "li" {
			continue
		}
		marker := "- "
		if n.Data == "ol" {
			marker = fmt.Sprintf("%d. ", num)
			num++
		}
		body := strings.Join(blocks(c), "\n")
		if body == "" {
			continue
		}
		pad := strings.Repeat(" ", len(marker))
		lines := strings.Split(body, "\n")
		for i, l := range lines {
			switch {
			case i == 0:
				lines[i] = marker + l
			case l != "":
				lines[i] = pad + l
			}
		}
		items = append(items, strings.Join(lines, "\n"))
	}
	return strings.Join(items, "\n")
}

func table(n *html.Node) string {
	var rows [][]string
	var header bool
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			if c.Data != "tr" {
				walk(c)
				continue
			}
			var cells []string
			for d := c.FirstChild; d != nil; d = d.NextSibling {
				if d.Type == html.ElementNode && (d.Data == "td" || d.Data == "th") {
					cell := strings.ReplaceAll(collapse(inlineChildren(d)), "|", `\|`)
					cells = append(cells, cell)
					if len(rows) == 0 && d.Data == "th" {
						header = true
					}
				}
			}
			if len(cells) > 0 {
				rows = append(rows, cells)
			}
		}
	}
	walk(n)
	if len(rows) == 0 {
		return ""
	}
	width := 0
	for _, r := range rows {
		width = max(width, len(r))
	}
	line := func(cells []string) string {
		for len(cells) < width {
			cells = append(cells, "")
		}
		return "| " + strings.Join(cells, " | ") + " |"
	}
	sep := make([]string, width)
	for i := range sep {
		sep[i] = "---"
	}
	var out []string
	if header {
		out = append(out, line(rows[0]), line(sep))
		rows = rows[1:]
	} else {
		out = append(out, line(make([]string, width)), line(sep))
	}
	for _, r := range rows {
		out = append(out, line(r))
	}
	return strings.Join(out, "\n")
}

func inlineChildren(n *html.Node) string {
	var sb strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		sb.WriteString(inline(c))
	}
	return sb.String()
}

var spaceRun = regexp.MustCompile(`[ \t\r\n\f]+`)

// collapse folds every whitespace run, newlines included, to one space.
func collapse(s string) string { return strings.TrimSpace(spaceRun.ReplaceAllString(s, " ")) }

func inline(n *html.Node) string {
	switch {
	case n.Type == html.TextNode:
		return spaceRun.ReplaceAllString(n.Data, " ")
	case n.Type != html.ElementNode || dropped[n.Data]:
		return ""
	}
	switch n.Data {
	case "br":
		return "\n"
	case "code":
		text := collapse(textOf(n))
		if text == "" {
			return ""
		}
		mark := "`"
		for strings.Contains(text, mark) {
			mark += "`"
		}
		return mark + text + mark
	case "strong", "b":
		return wrap("**", inlineChildren(n))
	case "em", "i":
		return wrap("_", inlineChildren(n))
	case "a":
		text := strings.TrimSpace(inlineChildren(n))
		href := attr(n, "href")
		if href == "" {
			return text
		}
		href = strings.NewReplacer(" ", "%20", "(", "%28", ")", "%29").Replace(href)
		if text == "" {
			text = href
		}
		return "[" + text + "](" + href + ")"
	case "img":
		src := attr(n, "src")
		if src == "" {
			return ""
		}
		src = strings.NewReplacer(" ", "%20", "(", "%28", ")", "%29").Replace(src)
		return "![" + collapse(attr(n, "alt")) + "](" + src + ")"
	}
	return inlineChildren(n)
}

// wrap puts mark around s, outside its edge spaces, and drops it for an empty s.
func wrap(mark, s string) string {
	core := strings.TrimSpace(s)
	if core == "" {
		return s
	}
	lead := s[:len(s)-len(strings.TrimLeftFunc(s, unicode.IsSpace))]
	trail := s[len(strings.TrimRightFunc(s, unicode.IsSpace)):]
	return lead + mark + core + mark + trail
}

var leadingMarkup = regexp.MustCompile(`^(#{1,6}\s|>|[-+*]\s|\d+[.)]\s|` + "```" + `|---)`)

// escapeLines keeps a plain line from being read as a heading, quote or list.
func escapeLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = escapeLine(strings.TrimSpace(l))
	}
	return strings.Join(lines, "\n")
}

func escapeLine(l string) string {
	if leadingMarkup.MatchString(l) {
		return `\` + l
	}
	return l
}
