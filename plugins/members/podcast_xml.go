package main

import (
	"bytes"
	"crypto/sha1"
	"encoding/xml"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// notesMax is the longest show notes text (in characters) the feed carries;
// apps cut at 4,000.
const notesMax = 4000

// itemMax is the most bytes one stored <item> may take.
const itemMax = 48 << 10

// podcastIndexNS is the namespace of the Podcast Index GUID (uuid v5).
var podcastIndexNS = [16]byte{0xea, 0xd4, 0xc2, 0x36, 0xbf, 0x58, 0x58, 0xc6, 0xa2, 0xc6, 0xa1, 0xb2, 0x8a, 0x12, 0x8c, 0xb6}

// validXMLRune reports whether r is allowed in an XML 1.0 document.
func validXMLRune(r rune) bool {
	return r == 0x9 || r == 0xA || r == 0xD || (r >= 0x20 && r <= 0xD7FF) ||
		(r >= 0xE000 && r <= 0xFFFD) || (r >= 0x10000 && r <= 0x10FFFF)
}

// validXML drops invalid UTF-8 and every rune XML 1.0 forbids.
func validXML(s string) string {
	s = strings.ToValidUTF8(s, "")
	if strings.IndexFunc(s, func(r rune) bool { return !validXMLRune(r) }) < 0 {
		return s
	}
	return strings.Map(func(r rune) rune {
		if validXMLRune(r) {
			return r
		}
		return -1
	}, s)
}

// xmlText escapes s for element text.
func xmlText(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(validXML(s)))
	return b.String()
}

// xmlAttr escapes s for a double-quoted attribute value (the quotes are not
// included).
func xmlAttr(s string) string { return xmlText(s) }

// cdata wraps s in a CDATA section, splitting every "]]>".
func cdata(s string) string {
	return "<![CDATA[" + strings.ReplaceAll(validXML(s), "]]>", "]]]]><![CDATA[>") + "]]>"
}

var htmlVoidTags = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true, "img": true,
	"input": true, "link": true, "meta": true, "source": true, "track": true, "wbr": true,
}

// htmlTagAt parses the tag or comment starting at s[i] == '<'. It returns the end
// (index after '>'), the lower-case name, and whether it opens, closes or is
// neutral (comment, doctype, self-closing, void). end < 0 means s[i] is not a
// tag start (a bare '<' is text); end == len(s)+1 means an unterminated tag.
func htmlTagAt(s string, i int) (end int, name string, kind int) {
	rest := s[i+1:]
	if strings.HasPrefix(rest, "!--") {
		if j := strings.Index(rest[3:], "-->"); j >= 0 {
			return i + 1 + 3 + j + 3, "", 0
		}
		return len(s) + 1, "", 0
	}
	if rest == "" {
		return -1, "", 0
	}
	c := rest[0]
	closing := c == '/'
	if closing {
		if len(rest) < 2 {
			return -1, "", 0
		}
		c = rest[1]
	}
	if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || (!closing && (c == '!' || c == '?'))) {
		return -1, "", 0
	}
	j := strings.IndexByte(s[i:], '>')
	if j < 0 {
		return len(s) + 1, "", 0
	}
	end = i + j + 1
	inner := s[i+1 : end-1]
	if closing {
		inner = inner[1:]
	}
	k := 0
	for k < len(inner) && (inner[k] >= 'a' && inner[k] <= 'z' || inner[k] >= 'A' && inner[k] <= 'Z' || inner[k] >= '0' && inner[k] <= '9' || inner[k] == '-') {
		k++
	}
	name = strings.ToLower(inner[:k])
	switch {
	case name == "":
		return end, "", 0
	case closing:
		return end, name, 2
	case htmlVoidTags[name] || strings.HasSuffix(inner, "/"):
		return end, name, 0
	}
	return end, name, 1
}

// htmlEntityLen is the length of the character reference at s[i] == '&', or 0
// when it is not one.
func htmlEntityLen(s string, i int) int {
	for j := i + 1; j < len(s) && j <= i+12; j++ {
		c := s[j]
		if c == ';' {
			if j > i+1 {
				return j - i + 1
			}
			return 0
		}
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '#') {
			return 0
		}
	}
	return 0
}

// cutNotes cuts HTML after max characters of text (a tag or a character
// reference never counts as text and is never cut), closes the tags left open
// and reports whether it cut. textLen is the text length of the whole input.
func cutNotes(src string, max int) (out string, cut bool, textLen int) {
	var b strings.Builder
	var open []string
	n := 0
	for i := 0; i < len(src); {
		if src[i] == '<' {
			end, name, kind := htmlTagAt(src, i)
			if end > len(src) {
				break // unterminated tag: drop the rest
			}
			if end > 0 {
				if !cut {
					b.WriteString(src[i:end])
					switch kind {
					case 1:
						open = append(open, name)
					case 2:
						for k := len(open) - 1; k >= 0; k-- {
							if open[k] == name {
								open = open[:k]
								break
							}
						}
					}
				}
				i = end
				continue
			}
		}
		size := 1
		if src[i] == '&' {
			if l := htmlEntityLen(src, i); l > 0 {
				size = l
			}
		}
		if size == 1 {
			_, size = utf8.DecodeRuneInString(src[i:])
		}
		n++
		if n > max {
			cut = true
		}
		if !cut {
			b.WriteString(src[i : i+size])
		}
		i += size
	}
	if cut {
		for k := len(open) - 1; k >= 0; k-- {
			b.WriteString("</" + open[k] + ">")
		}
	}
	return b.String(), cut, n
}

// notesPlainText strips the tags of HTML, unescapes its character references and
// collapses white space.
func notesPlainText(src string) string {
	var b strings.Builder
	for i := 0; i < len(src); {
		if src[i] == '<' {
			if end, _, _ := htmlTagAt(src, i); end > len(src) {
				break
			} else if end > 0 {
				b.WriteByte(' ')
				i = end
				continue
			}
		}
		b.WriteByte(src[i])
		i++
	}
	return strings.Join(strings.Fields(html.UnescapeString(b.String())), " ")
}

// uuidV5 is the RFC 4122 name-based (SHA-1) uuid of name in namespace ns.
func uuidV5(ns [16]byte, name string) string {
	h := sha1.New()
	h.Write(ns[:])
	h.Write([]byte(name))
	s := h.Sum(nil)[:16]
	s[6] = s[6]&0x0f | 0x50
	s[8] = s[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", s[0:4], s[4:6], s[6:8], s[8:10], s[10:16])
}

// podcastGUIDFor is the Podcast Index GUID of a feed URL: the uuid v5 of the
// URL without scheme and trailing slash.
func podcastGUIDFor(feedURL string) string {
	if i := strings.Index(feedURL, "://"); i >= 0 {
		feedURL = feedURL[i+3:]
	}
	return uuidV5(podcastIndexNS, strings.TrimRight(feedURL, "/"))
}

type feedPerson struct{ Name, Href, Img string }

type feedItem struct {
	GUID, Title, Link, Enclosure, Type, Image, Notes, Season, Episode, EpisodeType string
	Length                                                                         int64
	Duration                                                                       int
	Explicit, HasTranscript                                                        bool
	Author                                                                         string
	Persons                                                                        []feedPerson
	Published                                                                      time.Time
}

func xmlTag(b *strings.Builder, name, text string) {
	b.WriteString("<" + name + ">" + xmlText(text) + "</" + name + ">")
}

// writeItem appends the <item> of it to b and returns what a directory would
// complain about: no_audio, no_size, no_type, notes_cut:<n>. A fragment over
// itemMax bytes loses its content:encoded (the plain description stays) and
// reports notes_big.
func writeItem(b *strings.Builder, it feedItem) (problems []string) {
	var full strings.Builder
	problems = writeItemParts(&full, it, true)
	if full.Len() <= itemMax || it.Notes == "" {
		b.WriteString(full.String())
		return problems
	}
	var lean strings.Builder
	problems = append(writeItemParts(&lean, it, false), "notes_big")
	b.WriteString(lean.String())
	return problems
}

func writeItemParts(b *strings.Builder, it feedItem, encoded bool) (problems []string) {
	b.WriteString("<item>")
	xmlTag(b, "title", it.Title)
	if it.Link != "" {
		xmlTag(b, "link", it.Link)
	}
	b.WriteString(`<guid isPermaLink="false">` + xmlText(it.GUID) + `</guid>`)
	if !it.Published.IsZero() {
		xmlTag(b, "pubDate", it.Published.UTC().Format(time.RFC1123Z))
	}
	if it.Notes != "" {
		notes, cut, n := cutNotes(validXML(it.Notes), notesMax)
		if cut {
			problems = append(problems, "notes_cut:"+strconv.Itoa(n))
		}
		if d := notesPlainText(notes); d != "" {
			xmlTag(b, "description", d)
		}
		if encoded {
			b.WriteString("<content:encoded>" + cdata(notes) + "</content:encoded>")
		}
	}
	if it.Enclosure == "" {
		problems = append(problems, "no_audio")
	} else {
		b.WriteString(`<enclosure url="` + xmlAttr(it.Enclosure) + `" length="` + strconv.FormatInt(max(it.Length, 0), 10) + `"`)
		if it.Type != "" {
			b.WriteString(` type="` + xmlAttr(it.Type) + `"`)
		} else {
			problems = append(problems, "no_type")
		}
		b.WriteString("/>")
		if it.Length <= 0 {
			problems = append(problems, "no_size")
		}
	}
	if it.Duration > 0 {
		xmlTag(b, "itunes:duration", strconv.Itoa(it.Duration))
	}
	if it.Episode != "" {
		xmlTag(b, "itunes:episode", it.Episode)
	}
	if it.Season != "" {
		xmlTag(b, "itunes:season", it.Season)
	}
	if it.EpisodeType != "" {
		xmlTag(b, "itunes:episodeType", it.EpisodeType)
	}
	xmlTag(b, "itunes:explicit", strconv.FormatBool(it.Explicit))
	if it.Author != "" {
		xmlTag(b, "itunes:author", it.Author)
	}
	if it.Image != "" {
		b.WriteString(`<itunes:image href="` + xmlAttr(it.Image) + `"/>`)
	}
	if it.HasTranscript && (strings.HasPrefix(it.Link, "https://") || strings.HasPrefix(it.Link, "http://")) {
		b.WriteString(`<podcast:transcript url="` + xmlAttr(it.Link+"#transcript") + `" type="text/html"/>`)
	}
	for _, p := range it.Persons {
		if p.Name == "" {
			continue
		}
		b.WriteString(`<podcast:person role="guest"`)
		if p.Href != "" {
			b.WriteString(` href="` + xmlAttr(p.Href) + `"`)
		}
		if p.Img != "" {
			b.WriteString(` img="` + xmlAttr(p.Img) + `"`)
		}
		b.WriteString(">" + xmlText(p.Name) + "</podcast:person>")
	}
	b.WriteString("</item>")
	return problems
}

type feedChannel struct {
	Title, Link, FeedURL, Description, Language, Author, OwnerName, OwnerEmail, Category, Subcategory, Image string
	ShowType, FundingURL, FundingLabel, GUID, NewFeedURL                                                     string
	Explicit, Locked                                                                                         bool
	// Block asks directories not to list the feed (a private feed).
	Block bool
	Built time.Time
}

const feedTail = "</channel></rss>\n"

// writeHead appends the XML declaration, the <rss> and <channel> start and
// every channel element; the items and feedTail follow.
func writeHead(b *strings.Builder, c feedChannel) {
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:podcast="https://podcastindex.org/namespace/1.0" xmlns:atom="http://www.w3.org/2005/Atom"><channel>`)
	xmlTag(b, "title", c.Title)
	if c.Link != "" {
		xmlTag(b, "link", c.Link)
	}
	xmlTag(b, "description", c.Description)
	if c.Language != "" {
		xmlTag(b, "language", c.Language)
	}
	if !c.Built.IsZero() {
		xmlTag(b, "lastBuildDate", c.Built.UTC().Format(time.RFC1123Z))
	}
	if c.FeedURL != "" {
		b.WriteString(`<atom:link href="` + xmlAttr(c.FeedURL) + `" rel="self" type="application/rss+xml"/>`)
	}
	if c.Author != "" {
		xmlTag(b, "itunes:author", c.Author)
	}
	if c.OwnerName != "" || c.OwnerEmail != "" {
		b.WriteString("<itunes:owner>")
		if c.OwnerName != "" {
			xmlTag(b, "itunes:name", c.OwnerName)
		}
		if c.OwnerEmail != "" {
			xmlTag(b, "itunes:email", c.OwnerEmail)
		}
		b.WriteString("</itunes:owner>")
	}
	if c.Image != "" {
		b.WriteString(`<itunes:image href="` + xmlAttr(c.Image) + `"/>`)
	}
	if c.Category != "" {
		b.WriteString(`<itunes:category text="` + xmlAttr(c.Category) + `"`)
		if c.Subcategory != "" {
			b.WriteString(`><itunes:category text="` + xmlAttr(c.Subcategory) + `"/></itunes:category>`)
		} else {
			b.WriteString("/>")
		}
	}
	xmlTag(b, "itunes:explicit", strconv.FormatBool(c.Explicit))
	if c.ShowType != "" {
		xmlTag(b, "itunes:type", c.ShowType)
	}
	if c.Block {
		xmlTag(b, "itunes:block", "yes")
	}
	if c.NewFeedURL != "" {
		xmlTag(b, "itunes:new-feed-url", c.NewFeedURL)
	}
	if c.FundingURL != "" {
		b.WriteString(`<podcast:funding url="` + xmlAttr(c.FundingURL) + `">` + xmlText(c.FundingLabel) + `</podcast:funding>`)
	}
	if c.GUID != "" {
		xmlTag(b, "podcast:guid", c.GUID)
	}
	locked := "no"
	if c.Locked {
		locked = "yes"
	}
	b.WriteString(`<podcast:locked owner="` + xmlAttr(c.OwnerEmail) + `">` + locked + `</podcast:locked>`)
}
