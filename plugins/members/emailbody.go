package main

import (
	"html"
	"net/url"
	"regexp"
	"strings"
)

// The input is the site's own sanitised post HTML, but it is still treated as
// untrusted: only an allowlist of tags and attributes is written out, every
// address is made absolute, and the stdlib walker below is all the parsing
// the mail needs (the html package of x/net would be a new dependency).

// attr is one attribute with its value unescaped.
type attr struct{ Key, Val string }

// blockHook lets the caller take over an opening tag (embeds, links). attrs
// already carry absolute addresses. It returns the markup to write instead of
// the tag. When the tag is one whose content is dropped (iframe, audio, video,
// ...), the replacement stands for the whole element.
type blockHook func(tag string, attrs []attr) (replacement string, handled bool)

// emailCSS is the fixed stylesheet, applied inline per tag.
var emailCSS = map[string]string{
	"p":          "margin:0 0 16px;font:16px/1.6 Georgia,serif;color:#222",
	"h2":         "margin:24px 0 12px;font:bold 22px/1.3 Georgia,serif;color:#111",
	"h3":         "margin:20px 0 10px;font:bold 18px/1.3 Georgia,serif;color:#111",
	"h4":         "margin:16px 0 8px;font:bold 16px/1.3 Georgia,serif;color:#111",
	"a":          "color:#0b57d0",
	"img":        "max-width:100%;height:auto",
	"blockquote": "margin:0 0 16px;padding:0 0 0 16px;border-left:3px solid #ddd;color:#444",
	"figure":     "margin:0 0 16px",
	"figcaption": "font-size:13px;color:#666",
	"ul":         "margin:0 0 16px;padding:0 0 0 24px;font:16px/1.6 Georgia,serif;color:#222",
	"ol":         "margin:0 0 16px;padding:0 0 0 24px;font:16px/1.6 Georgia,serif;color:#222",
	"li":         "margin:0 0 6px",
	"hr":         "border:0;border-top:1px solid #ddd;margin:24px 0",
	"code":       "font:14px/1.4 Menlo,Consolas,monospace;background:#f4f4f4",
	"pre":        "margin:0 0 16px;padding:12px;overflow:auto;font:14px/1.4 Menlo,Consolas,monospace;background:#f4f4f4",
	"table":      "border-collapse:collapse;margin:0 0 16px",
	"td":         "border:1px solid #ddd;padding:6px 8px",
	"th":         "border:1px solid #ddd;padding:6px 8px;text-align:left",
}

// allowedAttrs are the attributes kept per tag; everything else (style, class,
// on*, data-*) is dropped. id is kept separately for footnote anchors.
var allowedAttrs = map[string][]string{
	"a": {"href", "title"}, "img": {"src", "alt", "title", "width", "height"},
	"td": {"colspan", "rowspan"}, "th": {"colspan", "rowspan"}, "ol": {"start"},
}

var (
	allowedTags = map[string]bool{
		"p": true, "h2": true, "h3": true, "h4": true, "a": true, "img": true, "figure": true,
		"figcaption": true, "blockquote": true, "ul": true, "ol": true, "li": true, "strong": true,
		"em": true, "b": true, "i": true, "code": true, "pre": true, "hr": true, "br": true,
		"sup": true, "sub": true, "table": true, "tr": true, "td": true, "th": true,
	}
	voidTags = map[string]bool{"img": true, "hr": true, "br": true}
	// dropContent are elements removed together with what is inside them.
	dropContent = map[string]bool{
		"script": true, "style": true, "iframe": true, "object": true, "embed": true,
		"audio": true, "video": true, "noscript": true, "template": true, "svg": true, "math": true,
		"head": true, "title": true, "textarea": true, "select": true,
	}
	urlAttrs = map[string]bool{"href": true, "src": true, "poster": true, "data-thumbnail": true, "data-src": true}
	// idRe limits kept ids to footnote anchors.
	idRe = regexp.MustCompile(`^(fn|fnref)-[0-9A-Za-z_-]{1,40}$`)

	tagAt   = regexp.MustCompile(`^<(/?)([a-zA-Z][a-zA-Z0-9]*)((?:"[^"]*"|'[^']*'|[^'">])*)>`)
	attrRe  = regexp.MustCompile(`([a-zA-Z_:][-a-zA-Z0-9_:.]*)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+)))?`)
	hrTag   = regexp.MustCompile(`(?i)<hr\b(?:"[^"]*"|'[^']*'|[^'">])*>`)
	ctlChar = regexp.MustCompile("[\x00-\x20\x7f]+")
)

// parseAttrs reads the attributes of a tag's inner text; names are lower-cased
// and values unescaped.
func parseAttrs(raw string) []attr {
	var out []attr
	for _, m := range attrRe.FindAllStringSubmatch(strings.TrimSuffix(strings.TrimSpace(raw), "/"), -1) {
		val := m[2] + m[3] + m[4]
		out = append(out, attr{strings.ToLower(m[1]), html.UnescapeString(val)})
	}
	return out
}

func attrVal(attrs []attr, key string) string {
	for _, a := range attrs {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// hasCutClass reports whether a tag's attributes put hm-cut among its classes.
func hasCutClass(raw string) bool {
	for _, c := range strings.Fields(attrVal(parseAttrs(raw), "class")) {
		if c == "hm-cut" {
			return true
		}
	}
	return false
}

// splitAtCut splits at the first cut, <hr class="hm-cut">, however its
// attributes are ordered, quoted or closed. teaser is what comes before it;
// full is the whole body with that one cut removed (as core does for a
// granted reader). Without a cut, teaser is empty and full is the input.
func splitAtCut(src string) (teaser, full string, hasCut bool) {
	for _, loc := range hrTag.FindAllStringIndex(src, -1) {
		tag := src[loc[0]:loc[1]]
		inner := strings.TrimSuffix(tag[len("<hr"):len(tag)-1], "/")
		if hasCutClass(inner) {
			return src[:loc[0]], src[:loc[0]] + src[loc[1]:], true
		}
	}
	return "", src, false
}

// teaserFallback is the teaser text of a gated post without a cut, the rule
// of the web teaser: the excerpt when there is one, else the first 55 words of
// the body. Plain text, not escaped.
func teaserFallback(excerpt, src string) string {
	if ex := strings.TrimSpace(excerpt); ex != "" {
		return ex
	}
	words := strings.Fields(plainText(src))
	return strings.Join(words[:min(len(words), 55)], " ")
}

// plainText is the text of some HTML: tags removed, script and style content
// dropped, entities decoded, whitespace collapsed to single spaces.
func plainText(src string) string {
	var b strings.Builder
	walk(src, func(tag string, closing bool, raw string) (skip bool) {
		if dropContent[tag] && !closing {
			return true
		}
		b.WriteByte(' ')
		return false
	}, func(text string) { b.WriteString(html.UnescapeString(text)) })
	return strings.Join(strings.Fields(b.String()), " ")
}

// walk scans src. text gets every run of text (still escaped); tagFn every
// tag, and returning true from an opening tag skips to its matching close.
func walk(src string, tagFn func(tag string, closing bool, raw string) (skip bool), text func(string)) {
	for len(src) > 0 {
		i := strings.IndexByte(src, '<')
		if i < 0 {
			text(src)
			return
		}
		text(src[:i])
		src = src[i:]
		if strings.HasPrefix(src, "<!--") {
			end := strings.Index(src, "-->")
			if end < 0 {
				return
			}
			src = src[end+3:]
			continue
		}
		m := tagAt.FindStringSubmatch(src)
		if m == nil {
			text("<")
			src = src[1:]
			continue
		}
		src = src[len(m[0]):]
		name := strings.ToLower(m[2])
		if tagFn(name, m[1] == "/", m[3]) {
			src = skipElement(src, name, strings.HasSuffix(strings.TrimSpace(m[3]), "/"))
		}
	}
}

// skipElement returns src after the close tag matching an element opened just
// before it; an unclosed element swallows the rest.
func skipElement(src, name string, selfClosed bool) string {
	if selfClosed {
		return src
	}
	depth := 1
	for depth > 0 {
		i := strings.IndexByte(src, '<')
		if i < 0 {
			return ""
		}
		src = src[i:]
		m := tagAt.FindStringSubmatch(src)
		if m == nil {
			src = src[1:]
			continue
		}
		src = src[len(m[0]):]
		if strings.ToLower(m[2]) != name {
			continue
		}
		if m[1] == "/" {
			depth--
		} else if !strings.HasSuffix(strings.TrimSpace(m[3]), "/") {
			depth++
		}
	}
	return src
}

// absURL makes raw absolute against origin. It keeps http, https and (when
// mailOK) mailto, keeps a bare #fragment as it is, makes //host https, and
// refuses every other scheme (javascript:, data:, ...) with ok false.
func absURL(raw, origin string, mailOK bool) (string, bool) {
	raw = ctlChar.ReplaceAllString(strings.TrimSpace(raw), "")
	switch {
	case raw == "":
		return "", false
	case strings.HasPrefix(raw, "#"):
		return raw, true
	case strings.HasPrefix(raw, "//"):
		raw = "https:" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	if u.Scheme != "" {
		switch strings.ToLower(u.Scheme) {
		case "http", "https":
			if u.Host == "" {
				return "", false
			}
			return u.String(), true
		case "mailto":
			return u.String(), mailOK
		}
		return "", false
	}
	base, err := url.Parse(origin + "/")
	if err != nil || base.Host == "" {
		return "", false
	}
	return base.ResolveReference(u).String(), true
}

// openTag writes the opening tag of an allowed element: only its allowlisted
// attributes (escaped), a kept footnote id, and the inline style of the fixed
// stylesheet in place of any style the source had.
func openTag(tag string, attrs []attr) string {
	var b strings.Builder
	b.WriteString("<" + tag)
	keep := allowedAttrs[tag]
	for _, a := range attrs {
		if a.Key == "id" && idRe.MatchString(a.Val) {
			b.WriteString(` id="` + html.EscapeString(a.Val) + `"`)
			continue
		}
		for _, k := range keep {
			if a.Key == k {
				b.WriteString(" " + k + `="` + html.EscapeString(a.Val) + `"`)
				break
			}
		}
	}
	if css := emailCSS[tag]; css != "" {
		b.WriteString(` style="` + css + `"`)
	}
	if voidTags[tag] {
		b.WriteString(" /")
	}
	b.WriteString(">")
	return b.String()
}

// emailHTML turns post HTML into mail HTML. origin is the site origin used to
// make addresses absolute; hook (may be nil) can take over opening tags.
func emailHTML(src, origin string, hook blockHook) string {
	var out strings.Builder
	var stack []string
	closeTo := func(tag string) {
		for i := len(stack) - 1; i >= 0; i-- {
			if stack[i] != tag {
				continue
			}
			for j := len(stack) - 1; j >= i; j-- {
				out.WriteString("</" + stack[j] + ">")
			}
			stack = stack[:i]
			return
		}
	}
	walk(src, func(tag string, closing bool, raw string) bool {
		if closing {
			if allowedTags[tag] && !voidTags[tag] {
				closeTo(tag)
			}
			return false
		}
		attrs := parseAttrs(raw)
		for i, a := range attrs {
			if !urlAttrs[a.Key] {
				continue
			}
			if v, ok := absURL(a.Val, origin, a.Key == "href"); ok {
				attrs[i].Val = v
			} else {
				attrs[i].Val = ""
			}
		}
		if hook != nil {
			if rep, ok := hook(tag, attrs); ok {
				out.WriteString(rep)
				if allowedTags[tag] && !voidTags[tag] {
					stack = append(stack, tag)
				}
				return dropContent[tag]
			}
		}
		if dropContent[tag] {
			return true
		}
		if !allowedTags[tag] {
			return false
		}
		attrs = withoutEmpty(attrs)
		if tag == "img" && attrVal(attrs, "src") == "" {
			return false
		}
		out.WriteString(openTag(tag, attrs))
		if !voidTags[tag] && !strings.HasSuffix(strings.TrimSpace(raw), "/") {
			stack = append(stack, tag)
		} else if !voidTags[tag] {
			out.WriteString("</" + tag + ">")
		}
		return false
	}, func(text string) { out.WriteString(escapeStrayAngles(text)) })
	for len(stack) > 0 {
		closeTo(stack[len(stack)-1])
	}
	return out.String()
}

// withoutEmpty drops an href or src whose value is empty (an address that did
// not pass absURL).
func withoutEmpty(attrs []attr) []attr {
	out := attrs[:0:0]
	for _, a := range attrs {
		if a.Val == "" && (a.Key == "href" || a.Key == "src") {
			continue
		}
		out = append(out, a)
	}
	return out
}

// escapeStrayAngles keeps text safe: a ">" or a lone "<" that was not part of
// a tag is escaped (the walker hands over a "<" that opens no tag).
func escapeStrayAngles(s string) string {
	s = strings.ReplaceAll(s, "<", "&lt;")
	return strings.ReplaceAll(s, ">", "&gt;")
}
