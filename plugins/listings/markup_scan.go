package main

import (
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"

	xhtml "golang.org/x/net/html"
)

// Copies of the host's standing-rule text checks, so the post page predicts
// them. Keep in step with the host. They over-flag on purpose: a false
// positive only makes a post wait for a person.

// maxDecodeRounds bounds the decode loop, so a string built to decode forever
// cannot stall a send. A string still changing after the last round is read in
// its last form.
const maxDecodeRounds = 8

// imageTags are elements that load a picture, a clip or an embedded document.
var imageTags = map[string]bool{
	"img": true, "picture": true, "source": true, "video": true, "audio": true,
	"svg": true, "object": true, "embed": true, "iframe": true,
}

// markupImageAttrs load a picture whatever element carries them.
var markupImageAttrs = map[string]bool{"srcset": true, "poster": true, "background": true}

var (
	cssURLRe   = regexp.MustCompile(`(?:^|[^a-z0-9_-])url\s*\(`)
	dataURIRe  = regexp.MustCompile(`(?:^|[^a-z0-9_-])data:[a-z0-9]`)
	svgImageRe = regexp.MustCompile(`<\s*(?:image|use)\b`)

	// urlSchemeRe finds a known scheme anywhere a reader could take it as one,
	// with a non-space character right after the colon, so "Doors: 7pm" and
	// "19:30" are labels, but "javascript:x" and "tel:+44" are schemes.
	urlSchemeRe = regexp.MustCompile(`(?:^|[^a-z0-9+.-])(?:https?|ftp|ftps|ws|wss|file|data|blob|javascript|vbscript|mailto|tel|sms|about)\s*:[^\s]`)
	// coreMediaExtRe finds a file name with an image, audio, video or document
	// extension, with or without a query or fragment after it.
	coreMediaExtRe = regexp.MustCompile(`\.(?:jpe?g|png|gif|webp|avif|svg|bmp|ico|tiff?|heic|mp4|webm|mov|mp3|ogg|wav|pdf)\b`)
	cssImageRe     = regexp.MustCompile(`(?:url|image-set)\s*\(`)
	mdLinkRe       = regexp.MustCompile(`\]\(\s*<?([^)\s>]+)`)
)

// decodeUntilStable undoes HTML entities and percent-encoding, repeatedly, so a
// doubly encoded string reads as the renderer would finally see it. It stops
// when a round changes nothing, or after maxDecodeRounds.
func decodeUntilStable(s string) string {
	for i := 0; i < maxDecodeRounds; i++ {
		n := html.UnescapeString(s)
		if u, err := url.PathUnescape(n); err == nil {
			n = u
		}
		if n == s {
			break
		}
		s = n
	}
	return s
}

// normalizeValue is a plain value as a reader would resolve it: decoded until
// stable, backslashes turned into slashes, lowercased.
func normalizeValue(s string) string {
	return strings.ToLower(strings.ReplaceAll(decodeUntilStable(s), `\`, "/"))
}

// mentionsImageMarkup reports whether a string carries image or media markup:
// an img, picture, source, video, audio, svg, object, embed or iframe element,
// a srcset, poster or background attribute, an SVG image or use element, a CSS
// url(, a markdown image or a data: URI. It reads the string as written and
// after decoding, case-insensitively.
func mentionsImageMarkup(s string) bool {
	if s == "" {
		return false
	}
	seen := map[string]bool{}
	for cur, i := s, 0; i <= maxDecodeRounds && !seen[cur]; i++ {
		seen[cur] = true
		if markupHit(strings.ToLower(cur)) {
			return true
		}
		n := html.UnescapeString(cur)
		if u, err := url.PathUnescape(n); err == nil {
			n = u
		}
		cur = n
	}
	return false
}

// markupHit tests one already lowercased form.
func markupHit(l string) bool {
	if strings.Contains(l, "![") || cssURLRe.MatchString(l) || dataURIRe.MatchString(l) || svgImageRe.MatchString(l) {
		return true
	}
	if !strings.Contains(l, "<") {
		return false
	}
	z := xhtml.NewTokenizer(strings.NewReader(l))
	for {
		switch z.Next() {
		case xhtml.ErrorToken:
			return false
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			if imageTags[string(name)] {
				return true
			}
			for hasAttr {
				var k, v []byte
				k, v, hasAttr = z.TagAttr()
				key := string(k)
				if markupImageAttrs[key] || (key == "style" && cssURLRe.MatchString(string(v))) {
					return true
				}
				if (key == "href" || key == "xlink:href") && (string(name) == "image" || string(name) == "use") {
					return true
				}
			}
			if string(name) == "image" || string(name) == "use" {
				return true
			}
		}
	}
}

// anyAttr reports whether pred holds for any attribute of any tag in an HTML
// string, tokenised once.
func anyAttr(s string, pred func(key, val string) bool) bool {
	if !strings.Contains(s, "<") {
		return false
	}
	z := xhtml.NewTokenizer(strings.NewReader(s))
	for {
		switch z.Next() {
		case xhtml.ErrorToken:
			return false
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			_, hasAttr := z.TagName()
			for hasAttr {
				var k, v []byte
				k, v, hasAttr = z.TagAttr()
				if pred(string(k), string(v)) {
					return true
				}
			}
		}
	}
}

// looksLikeURLOrPath reports whether a string reads as a link, a path or a
// file: "://", a known scheme, a leading slash or backslash, a leading "www.",
// a media or document extension, or a CSS url( or image-set(. Inside markup, a
// link attribute with a non-blank value matches whatever the value is.
func looksLikeURLOrPath(s string) bool {
	if strings.TrimSpace(s) == "" {
		return false
	}
	l, n := strings.ToLower(s), normalizeValue(s)
	return plainLooksLikeURLOrPath(l) || plainLooksLikeURLOrPath(n) ||
		anyAttr(l, markupLinkAttr) || anyAttr(n, markupLinkAttr)
}

// linkAttrs carry a link whatever their value.
var linkAttrs = map[string]bool{
	"href": true, "src": true, "srcset": true, "action": true, "formaction": true,
	"cite": true, "data": true, "poster": true, "background": true,
	"xlink:href": true, "ping": true, "longdesc": true, "manifest": true,
	"codebase": true, "data-entity-id": true,
}

// markupLinkAttr tests one attribute of a tag. Its value is checked once, as
// plain text, so nesting cannot multiply the work.
func markupLinkAttr(key, val string) bool {
	if strings.TrimSpace(val) == "" {
		return false
	}
	return linkAttrs[key] || plainLooksLikeURLOrPath(strings.ToLower(val)) || plainLooksLikeURLOrPath(normalizeValue(val))
}

func plainLooksLikeURLOrPath(s string) bool {
	t := strings.TrimSpace(s)
	return strings.Contains(t, "://") ||
		strings.HasPrefix(t, "/") || strings.HasPrefix(t, `\`) ||
		strings.HasPrefix(t, "www.") ||
		urlSchemeRe.MatchString(t) ||
		coreMediaExtRe.MatchString(t) ||
		cssImageRe.MatchString(t)
}

// mediaPathMarkers are path fragments under which the host serves library
// files. The percent-encoded form is included so an encoded slash does not
// hide one.
var mediaPathMarkers = []string{"/media/", "/uploads/", "%2fmedia%2f", "%2fuploads%2f"}

// mentionsMediaPath reports whether a string carries a path the media library
// is served under, alone, behind the site's own host or inside markup.
func mentionsMediaPath(s string) bool {
	l := normalizeValue(s)
	for _, m := range mediaPathMarkers {
		if strings.Contains(l, m) || strings.HasPrefix(l, m[1:]) {
			return true
		}
	}
	return false
}

// hasMarkdownLink reports a markdown link target such as "](x)".
func hasMarkdownLink(s string) bool { return mdLinkRe.MatchString(s) }

// anyString reports pred for any string at any depth of v: strings, []string,
// []any, and both the keys and the values of map[string]any.
func anyString(v any, pred func(string) bool) bool {
	switch t := v.(type) {
	case string:
		return pred(t)
	case []string:
		return slices.ContainsFunc(t, pred)
	case []any:
		return slices.ContainsFunc(t, func(e any) bool { return anyString(e, pred) })
	case map[string]any:
		for k, e := range t {
			if pred(k) || anyString(e, pred) {
				return true
			}
		}
	}
	return false
}
