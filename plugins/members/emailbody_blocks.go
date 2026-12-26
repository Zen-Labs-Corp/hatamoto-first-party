package main

import (
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// linkPrefix starts the placeholder href of a same-site link: "hm-link:3" is
// link 3 of the issue. The composer swaps it per recipient for a tracked
// address, or for the plain address when tracking is off.
const linkPrefix = "hm-link:"

// maxLinks bounds the same-site links one issue records.
const maxLinks = 200

// linkSet collects the same-site targets of one issue: path, query and
// fragment only, no scheme or host, in first-seen order, without duplicates.
type linkSet struct{ paths []string }

// add returns the index of path, recording it; -1 when the set is full.
func (l *linkSet) add(path string) int {
	for i, p := range l.paths {
		if p == path {
			return i
		}
	}
	if len(l.paths) >= maxLinks {
		return -1
	}
	l.paths = append(l.paths, path)
	return len(l.paths) - 1
}

// safePath reports whether p is a path the click redirect may send a reader
// to: one slash first, no second slash or backslash, no control characters.
func safePath(p string) bool {
	if len(p) == 0 || len(p) > 2000 || p[0] != '/' || strings.HasPrefix(p, "//") || strings.HasPrefix(p, `/\`) {
		return false
	}
	for i := 0; i < len(p); i++ {
		if p[i] < 0x21 || p[i] == 0x7f {
			return false
		}
	}
	return true
}

var linkRe = regexp.MustCompile(regexp.QuoteMeta(linkPrefix) + `(\d+)`)

// fillLinks replaces every link placeholder in s with href(index).
func fillLinks(s string, href func(i int) string) string {
	return linkRe.ReplaceAllStringFunc(s, func(m string) string {
		i, err := strconv.Atoi(m[len(linkPrefix):])
		if err != nil {
			return m
		}
		return href(i)
	})
}

// sameSitePath returns the path, query and fragment of abs when it is on the
// origin's host and a path the redirect accepts.
func sameSitePath(abs, origin string) (string, bool) {
	u, err := url.Parse(abs)
	o, err2 := url.Parse(origin)
	if err != nil || err2 != nil || u.Host == "" || !strings.EqualFold(u.Host, o.Host) {
		return "", false
	}
	p := u.RequestURI()
	if u.Fragment != "" {
		p += "#" + u.EscapedFragment()
	}
	return p, safePath(p)
}

func linkTag(href, inner string) string {
	return openTag("a", []attr{{"href", href}}) + inner + "</a>"
}

func para(inner string) string { return openTag("p", nil) + inner + "</p>\n" }

// listenBlock is the head of an episode's issue: "Episode N · Season S" when
// either is known, then a Listen button to the entry page. The button is a
// tracked link when the page is on the site.
func listenBlock(number, season int, postURL, origin string, links *linkSet) string {
	href := postURL
	if p, ok := sameSitePath(postURL, origin); ok {
		if i := links.add(p); i >= 0 {
			href = linkPrefix + strconv.Itoa(i)
		}
	}
	var kicker []string
	if number > 0 {
		kicker = append(kicker, "Episode "+strconv.Itoa(number))
	}
	if season > 0 {
		kicker = append(kicker, "Season "+strconv.Itoa(season))
	}
	out := ""
	if len(kicker) > 0 {
		out = para(html.EscapeString(strings.Join(kicker, " · ")))
	}
	return out + para(linkTag(href, "&#9654; Listen"))
}

// blocks is the hook for emailHTML. Embeds become a linked thumbnail or a
// plain link (no iframe, script, audio or video reaches a mail), footnote back
// links point at the post, and same-site links are recorded in links and
// carry a placeholder href. External links are left alone and untracked.
func blocks(origin, postURL string, links *linkSet) blockHook {
	return func(tag string, attrs []attr) (string, bool) {
		switch tag {
		case "iframe", "embed":
			src := attrVal(attrs, "src")
			if !strings.HasPrefix(src, "http") {
				return "", true
			}
			host := hostOf(src)
			if thumb := firstHTTP(attrs, "data-thumbnail", "poster"); thumb != "" {
				img := openTag("img", []attr{{"src", thumb}, {"alt", "Watch on " + host}})
				return para(linkTag(src, img)), true
			}
			return para(linkTag(src, html.EscapeString("Open the embedded "+host+" content"))), true
		case "audio", "video":
			if postURL == "" {
				return "", true
			}
			word := "Listen"
			if tag == "video" {
				word = "Watch"
			}
			return para(linkTag(postURL, html.EscapeString(word+" on the site"))), true
		case "a":
			href := attrVal(attrs, "href")
			switch {
			case href == "":
				return "", false
			case strings.HasPrefix(href, "#fnref-") && postURL != "":
				return openTag("a", setAttr(attrs, "href", postURL+href)), true
			case strings.HasPrefix(href, "#"):
				return "", false
			}
			if p, ok := sameSitePath(href, origin); ok && links != nil {
				if i := links.add(p); i >= 0 {
					return openTag("a", setAttr(attrs, "href", linkPrefix+strconv.Itoa(i))), true
				}
			}
		}
		return "", false
	}
}

func setAttr(attrs []attr, key, val string) []attr {
	out := make([]attr, 0, len(attrs))
	for _, a := range attrs {
		if a.Key == key {
			a.Val = val
		}
		out = append(out, a)
	}
	return out
}

func firstHTTP(attrs []attr, keys ...string) string {
	for _, k := range keys {
		if v := attrVal(attrs, k); strings.HasPrefix(v, "http") {
			return v
		}
	}
	return ""
}

func hostOf(abs string) string {
	if u, err := url.Parse(abs); err == nil && u.Host != "" {
		return u.Host
	}
	return "another site"
}

var (
	spaceRun  = regexp.MustCompile(`\s+`)
	blankRuns = regexp.MustCompile(`\n{3,}`)
	lineEdge  = regexp.MustCompile(`[ \t]*\n[ \t]*`)
	blockTags = map[string]bool{
		"p": true, "h2": true, "h3": true, "h4": true, "blockquote": true, "figure": true,
		"figcaption": true, "ul": true, "ol": true, "table": true, "tr": true, "pre": true,
	}
)

// textPart is the plain-text alternative of mail HTML: tags removed, blocks
// separated by blank lines, list items as "- ", a link as "text (address)"
// (just the address when the text is the address), an image as its alt text.
func textPart(src string) string {
	var b strings.Builder
	href, start := "", 0
	walk(src, func(tag string, closing bool, raw string) bool {
		switch {
		case dropContent[tag]:
			return !closing
		case tag == "a" && !closing:
			href, start = attrVal(parseAttrs(raw), "href"), b.Len()
		case tag == "a":
			if href != "" && !strings.HasPrefix(href, "#") {
				if strings.TrimSpace(b.String()[start:]) == href {
					break
				}
				b.WriteString(" (" + href + ")")
			}
			href = ""
		case tag == "br":
			b.WriteString("\n")
		case tag == "hr":
			b.WriteString("\n\n---\n\n")
		case tag == "li" && !closing:
			b.WriteString("\n- ")
		case tag == "img" && !closing:
			if alt := attrVal(parseAttrs(raw), "alt"); alt != "" {
				b.WriteString("[" + alt + "]")
			}
		case tag == "td" || tag == "th":
			b.WriteString(" ")
		case blockTags[tag]:
			b.WriteString("\n\n")
		}
		return false
	}, func(text string) { b.WriteString(spaceRun.ReplaceAllString(html.UnescapeString(text), " ")) })
	out := lineEdge.ReplaceAllString(b.String(), "\n")
	return strings.TrimSpace(blankRuns.ReplaceAllString(out, "\n\n"))
}
