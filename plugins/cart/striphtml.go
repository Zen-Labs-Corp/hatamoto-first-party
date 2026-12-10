package main

import (
	"html"
	"regexp"
	"strings"
	"unicode/utf8"
)

// stripHTML turns a summary that may hold HTML (saved by the rich editor before
// 0.1.1) into plain text: tags dropped, script/style content dropped, entities
// decoded, whitespace collapsed. A '<' starts a tag only before an ASCII letter,
// '/' or '!' and only when a '>' follows, so "a < b" and "sizes <M and up" stay
// as they are. Block tags and <br> are word breaks; inline tags are not, so
// "<b>cotton</b>." reads "cotton.". An entity is decoded only when it ends in
// ';', so "Pens &notebooks" stays.
func stripHTML(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '<' || i+1 >= len(s) || !isTagStart(s[i+1]) {
			b.WriteByte(s[i])
			i++
			continue
		}
		end := strings.IndexByte(s[i:], '>')
		if end < 0 {
			b.WriteString(s[i:]) // no closing '>' anywhere: the rest is literal text
			break
		}
		tag := s[i+1 : i+end]
		i += end + 1
		if name, closing := tagName(tag); !closing && (name == "script" || name == "style") {
			i = skipPast(s, i, name)
		}
		name, _ := tagName(tag)
		if !inlineTags[name] {
			b.WriteByte(' ')
		}
	}
	text := entity.ReplaceAllStringFunc(b.String(), decodeEntity)
	return strings.Join(strings.Fields(text), " ")
}

// entity matches a terminated character reference such as &amp; or &#8217;.
var entity = regexp.MustCompile(`&#?[A-Za-z0-9]+;`)

// decodeEntity decodes a matched reference only when it decodes completely;
// html.UnescapeString would otherwise decode a known prefix of an unknown name.
func decodeEntity(ref string) string {
	if dec := html.UnescapeString(ref); utf8.RuneCountInString(dec) <= 2 { // a reference yields at most two runes
		return dec
	}
	return ref
}

// inlineTags are elements that sit inside a word run and add no break.
var inlineTags = map[string]bool{
	"b": true, "i": true, "em": true, "strong": true, "span": true, "a": true,
	"u": true, "small": true, "sup": true, "sub": true, "code": true,
}

func isTagStart(c byte) bool {
	return c == '/' || c == '!' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// tagName returns the lower-case element name of a tag body (the text between
// '<' and '>') and whether it is a closing tag.
func tagName(tag string) (string, bool) {
	closing := strings.HasPrefix(tag, "/")
	tag = strings.TrimPrefix(tag, "/")
	n := 0
	for n < len(tag) && tag[n] != ' ' && tag[n] != '/' && tag[n] != '\t' && tag[n] != '\n' && tag[n] != '\r' {
		n++
	}
	return strings.ToLower(tag[:n]), closing
}

// skipPast returns the index after the closing tag of name found from i on,
// or len(s) when there is none (the rest is element content).
func skipPast(s string, i int, name string) int {
	idx := indexFold(s[i:], "</"+name)
	if idx < 0 {
		return len(s)
	}
	end := strings.IndexByte(s[i+idx:], '>')
	if end < 0 {
		return len(s)
	}
	return i + idx + end + 1
}

// indexFold is strings.Index with ASCII case folding. Offsets stay valid in s,
// unlike a search in strings.ToLower(s), which can change the byte length.
func indexFold(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if strings.EqualFold(s[i:i+len(sub)], sub) && isASCII(s[i:i+len(sub)]) {
			return i
		}
	}
	return -1
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}
