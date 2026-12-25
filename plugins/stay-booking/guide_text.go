package main

import (
	"html"
	"regexp"
	"strings"
)

// guidePart is one titled block of a house guide. Both fields are plain text.
type guidePart struct {
	Title string   `json:"title"`
	Lines []string `json:"lines"`
}

// Limits of a house guide, so a huge entry field cannot swell a page.
const (
	maxGuideInput = 20000 // bytes of rich text read
	maxGuideParts = 40
	maxGuideTitle = 120 // runes
	maxGuideLine  = 2000
)

// tagStartRe finds the start of a tag, a closing tag or a comment.
var tagStartRe = regexp.MustCompile(`<[a-zA-Z/!]`)

// blankLineRe separates the paragraphs of a text without tags.
var blankLineRe = regexp.MustCompile(`\n[ \t\r]*\n`)

// guideParts turns the rich-text HTML of house_guide into titled parts: a
// heading (h1-h6) starts a part with its text as title; a p or li whose first
// child is strong or b starts a part titled by that text, the rest is its
// first line. The end of a p, li, div, heading or a br ends a line. Every other
// tag is dropped and its text kept; script and style content is dropped.
// Entities are unescaped and whitespace is collapsed. Text with no tags splits
// on blank lines into one untitled part. The result is text only, nothing in
// it is markup. nil when there is no text.
func guideParts(raw string) []guidePart {
	if len(raw) > maxGuideInput {
		raw = strings.ToValidUTF8(raw[:maxGuideInput], "")
	}
	g := &guideBuilder{}
	if !tagStartRe.MatchString(raw) {
		for _, para := range blankLineRe.Split(raw, -1) {
			g.text(para)
			g.endLine()
		}
		return g.parts
	}
	g.walk(raw)
	g.endLine()
	return g.parts
}

// guideBuilder collects parts while guideParts walks the markup.
type guideBuilder struct {
	parts   []guidePart
	line    strings.Builder // text of the line being read
	title   strings.Builder // text of the heading or lead being read
	inTitle bool            // text goes to title, not to line
	heading string          // name of the open heading tag, "" = none
	lead    string          // open strong/b that is the first child of a p/li, "" = none
	first   bool            // right after an opening p/li: a strong/b now is a lead
	capped  bool            // a part past the cap was refused: its lines are dropped
}

// walk reads markup left to right, calling the tag and text handlers.
func (g *guideBuilder) walk(s string) {
	for len(s) > 0 {
		i := tagStartRe.FindStringIndex(s)
		if i == nil {
			g.text(s)
			return
		}
		g.text(s[:i[0]])
		s = s[i[0]:]
		if strings.HasPrefix(s, "<!--") {
			end := strings.Index(s, "-->")
			if end < 0 {
				return
			}
			s = s[end+3:]
			continue
		}
		end := tagEnd(s)
		if end < 0 {
			return
		}
		tag := s[1:end]
		s = s[end+1:]
		name, closing := tagName(tag)
		if !closing && (name == "script" || name == "style") {
			s = skipElement(s, name)
			continue
		}
		g.tag(name, closing)
	}
}

// tagEnd is the index of the ">" closing the tag at the start of s, quoted
// attribute values skipped; -1 when there is none.
func tagEnd(s string) int {
	var quote byte
	for i := 1; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '>':
			return i
		}
	}
	return -1
}

// tagName is the lower-case element name of tag (the text between < and >) and
// whether it is a closing tag.
func tagName(tag string) (name string, closing bool) {
	if strings.HasPrefix(tag, "/") {
		closing, tag = true, tag[1:]
	}
	end := strings.IndexAny(tag, " \t\r\n/")
	if end >= 0 {
		tag = tag[:end]
	}
	return strings.ToLower(tag), closing
}

// skipElement drops the content of a script or style element: it returns s
// after the closing tag, or "" when it never closes.
func skipElement(s, name string) string {
	i := strings.Index(strings.ToLower(s), "</"+name)
	if i < 0 {
		return ""
	}
	if end := strings.IndexByte(s[i:], '>'); end >= 0 {
		return s[i+end+1:]
	}
	return ""
}

// isHeading reports h1 to h6.
func isHeading(name string) bool {
	return len(name) == 2 && name[0] == 'h' && name[1] >= '1' && name[1] <= '6'
}

// tag handles one element boundary.
func (g *guideBuilder) tag(name string, closing bool) {
	switch {
	case isHeading(name):
		g.endLine()
		if closing {
			if g.heading == name {
				g.startPart(g.title.String())
			}
			g.heading, g.inTitle = "", false
			return
		}
		g.heading, g.inTitle = name, true
		g.title.Reset()
	case name == "p" || name == "li":
		g.endLine()
		g.first = !closing
	case (name == "strong" || name == "b") && !closing && g.first && g.heading == "":
		g.lead, g.inTitle = name, true
		g.title.Reset()
		g.first = false
	case (name == "strong" || name == "b") && closing && g.lead == name:
		g.startPart(g.title.String())
		g.lead, g.inTitle = "", false
	case name == "br" || name == "div":
		g.endLine()
	}
}

// text adds a run of text (entities still escaped).
func (g *guideBuilder) text(s string) {
	if s == "" {
		return
	}
	s = html.UnescapeString(s)
	if strings.TrimSpace(s) != "" {
		g.first = false
	}
	if g.inTitle {
		g.title.WriteString(s)
		return
	}
	g.line.WriteString(s)
}

// startPart opens a part with a title; an empty title adds nothing.
func (g *guideBuilder) startPart(title string) {
	title = capRunes(strings.Join(strings.Fields(title), " "), maxGuideTitle)
	if title == "" {
		return
	}
	if len(g.parts) >= maxGuideParts {
		g.capped = true
		return
	}
	g.parts = append(g.parts, guidePart{Title: title})
}

// endLine closes the current line into the last part (an untitled one first
// when no part is open). Empty lines are dropped, as are lines past the part cap.
func (g *guideBuilder) endLine() {
	line := capRunes(strings.Join(strings.Fields(g.line.String()), " "), maxGuideLine)
	g.line.Reset()
	if line == "" || g.capped {
		return
	}
	if len(g.parts) == 0 {
		g.parts = append(g.parts, guidePart{})
	}
	last := &g.parts[len(g.parts)-1]
	last.Lines = append(last.Lines, line)
}
