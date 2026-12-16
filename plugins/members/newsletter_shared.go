package main

import (
	"regexp"
	"strconv"
	"strings"
)

// sharedBody is an issue's mail stored once at the provider: Mustachio tags
// where each reader's own token goes. Model keys: k (send code), u (unsubscribe
// MAC), o (open MAC), c<i> (click MAC of click index i), lb/rb (literal braces).
type sharedBody struct {
	Subject, HTML, Text string
	Clicks              []int // click indexes the template uses (model keys c<i>)
	Braces              bool  // template uses {{lb}} or {{rb}}
}

const tokMark = "\x01"

// mustacheEsc turns template delimiters in the issue's own text into tags that
// print them. One pass: it never re-reads its output.
var mustacheEsc = strings.NewReplacer("{{", "{{lb}}", "}}", "{{rb}}")

var markRe = regexp.MustCompile("\x01([a-z0-9]+)\x01")

// shared renders variant once under the issue's own subject (frozen at plan), with a Mustachio tag in place of every
// per-reader token. ok is false when the text cannot be a template safely: it
// holds the sentinel byte, or escaping leaves a triple brace. The queue then
// sends plain messages.
func (b issueBody) shared(subject, variant string, track bool, s nlSettings) (sharedBody, bool) {
	for _, v := range []string{subject, b.Subject, b.Title, b.Origin, b.PostURL, b.PostPath, b.FullHTML, b.TeaserHTML,
		b.FullText, b.TeaserText, s.SenderName, s.Footer, s.PostalAddress, strings.Join(b.Links, "\n")} {
		if strings.Contains(v, tokMark) {
			return sharedBody{}, false
		}
	}
	tok := func(name string) string { return tokMark + name + tokMark }
	ref := tok("k") + "."
	p := personal{UnsubURL: b.Origin + "/p/members/unsubscribe?t=" + ref + tok("u")}
	var clicks []int
	seen := map[int]bool{}
	if track {
		p.OpenURL = b.Origin + "/p/members/o/" + ref + tok("o") + ".gif"
		p.Click = func(i int) string {
			if !seen[i] {
				seen[i] = true
				clicks = append(clicks, i)
			}
			return b.Origin + "/p/members/c/" + ref + tok("c"+strconv.Itoa(i)) + "?l=" + strconv.Itoa(i)
		}
	}
	h, t := b.render(variant, p, s)
	braces := false
	conv := func(in string) string {
		out := mustacheEsc.Replace(in)
		if out != in {
			braces = true
		}
		return markRe.ReplaceAllString(out, "{{$1}}")
	}
	sb := sharedBody{Subject: conv(subject), HTML: conv(h), Text: conv(t), Clicks: clicks, Braces: braces}
	for _, v := range []string{sb.Subject, sb.HTML, sb.Text} {
		if strings.Contains(v, "{{{") {
			return sharedBody{}, false
		}
	}
	return sb, true
}

// sharedModel is one reader's model for sb (code is the send's code).
func sharedModel(key []byte, code string, track bool, sb sharedBody) map[string]string {
	m := map[string]string{"k": code, "u": tokMAC(key, kindListUnsub, code)}
	if track {
		m["o"] = tokMAC(key, kindOpen, code)
		for _, i := range sb.Clicks {
			m["c"+strconv.Itoa(i)] = tokMAC(key, kindClick(i), code)
		}
	}
	if sb.Braces {
		m["lb"], m["rb"] = "{{", "}}"
	}
	return m
}
