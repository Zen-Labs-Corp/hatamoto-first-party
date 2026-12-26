package main

import (
	"encoding/json"
	"errors"
	"html"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

var (
	errNotSendable = errors.New("post is not published or scheduled")
	errNoOrigin    = errors.New("site address unknown")
	errTooLarge    = errors.New("issue is too large to mail")
	errWithheld    = errors.New("Members is not this site's access provider")
)

// maxMailPart is the host's cap for the html part and for the text part of
// one mail.
const maxMailPart = 256 << 10

// Attribute keys of an entry's body, excerpt and access requirement.
const (
	attrBody    = "content"
	attrExcerpt = "excerpt"
	attrAccess  = "access"
)

// issueBody is a post rendered once per issue. The bodies are fragments with
// placeholder links (see linkPrefix); render wraps one per recipient.
type issueBody struct {
	Subject, Title, Origin, PostURL, PostPath  string
	Status                                     string // published or scheduled
	FullHTML, TeaserHTML, FullText, TeaserText string
	Links                                      []string // same-site paths, by placeholder index
	Gated                                      bool
	Level                                      string   // public, members, paid, tiers or unknown
	Tiers                                      []string // for level tiers
	ClickIdx                                   []int    // click index of each link, set by the queue; nil is the link's own index
}

type nlEntity struct {
	ID           string                     `json:"id"`
	Status       string                     `json:"status"`
	Name         string                     `json:"name"`
	Path         string                     `json:"path"`
	URL          string                     `json:"url"`
	BodyWithheld bool                       `json:"body_withheld"`
	Attributes   map[string]json.RawMessage `json:"attributes"`
}

func (e nlEntity) text(key string) string {
	var s string
	_ = json.Unmarshal(e.Attributes[key], &s)
	return s
}

// intAttr reads a whole number attribute, given as a number or as text; 0
// when it is absent or not a whole number.
func (e nlEntity) intAttr(key string) int {
	var n float64
	if json.Unmarshal(e.Attributes[key], &n) == nil {
		return int(n)
	}
	var s string
	if json.Unmarshal(e.Attributes[key], &s) == nil {
		n, _ := strconv.Atoi(strings.TrimSpace(s))
		return n
	}
	return 0
}

// accessOf reads the access attribute: absent or null is public, a string or
// {"level", "tiers"} names the level, anything else is "unknown" (gated).
func accessOf(raw json.RawMessage) (level string, tiers []string) {
	raw = json.RawMessage(strings.TrimSpace(string(raw)))
	if len(raw) == 0 || string(raw) == "null" {
		return "public", nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return knownLevel(s), nil
	}
	var o struct {
		Level *string  `json:"level"`
		Tiers []string `json:"tiers"`
	}
	if json.Unmarshal(raw, &o) != nil || o.Level == nil {
		return "unknown", nil
	}
	if *o.Level == "tiers" {
		return "tiers", o.Tiers
	}
	return knownLevel(*o.Level), nil
}

func knownLevel(s string) string {
	switch s {
	case "public", "members", "paid":
		return s
	}
	return "unknown"
}

// buildIssueBody reads the post (its full body: the plugin is the access
// provider), refuses one that is not published or scheduled, and renders both
// variants once: the full body and the teaser (the part before the cut; with
// no cut the excerpt or the first 55 words).
func buildIssueBody(entityID string, s nlSettings) (issueBody, error) {
	var e nlEntity
	if err := callHost(sdk.FnEntitiesGet, map[string]string{"id": entityID}, &e); err != nil {
		var he *sdk.HostError
		if errors.As(err, &he) && he.Code == sdk.ErrNotFound {
			return issueBody{}, errNotSendable
		}
		return issueBody{}, err
	}
	if e.Status != "published" && e.Status != "scheduled" {
		return issueBody{}, errNotSendable
	}
	level, tiers := accessOf(e.Attributes[attrAccess])
	if level != "public" && e.BodyWithheld {
		return issueBody{}, errWithheld
	}
	origin, err := originOf(e.URL)
	if err != nil {
		return issueBody{}, errNoOrigin
	}
	b := issueBody{Title: oneLine(e.Name), Status: e.Status, Origin: origin, Level: level, Tiers: tiers, Gated: level != "public"}
	b.Subject = truncateBytes(b.Title, maxSubjectBytes)
	b.PostPath = e.Path
	if u, err := url.Parse(e.URL); err == nil && u.Host != "" {
		b.PostURL = u.String()
		if b.PostPath == "" {
			b.PostPath = u.RequestURI()
		}
	} else if e.Path != "" {
		b.PostURL = origin + e.Path
	}
	if b.Subject == "" {
		return issueBody{}, errNotSendable
	}

	links := &linkSet{}
	hook := blocks(origin, b.PostURL, links)
	content := e.text(attrBody)
	teaserSrc, fullSrc, hasCut := splitAtCut(content)
	b.FullHTML = emailHTML(fullSrc, origin, hook)
	switch {
	case !b.Gated:
		b.TeaserHTML = b.FullHTML
	case hasCut:
		b.TeaserHTML = emailHTML(teaserSrc, origin, hook)
	default:
		b.TeaserHTML = openTag("p", nil) + html.EscapeString(teaserFallback(e.text(attrExcerpt), content)) + "</p>"
	}
	if e.text("audio") != "" && b.PostURL != "" {
		lb := listenBlock(e.intAttr("episode_number"), e.intAttr("season"), b.PostURL, origin, links)
		b.FullHTML, b.TeaserHTML = lb+b.FullHTML, lb+b.TeaserHTML
	}
	b.Links = links.paths
	b.FullText, b.TeaserText = textPart(b.FullHTML), textPart(b.TeaserHTML)

	// Render the worst case once (tracking on, long addresses) so a body the
	// host would refuse is refused at plan time.
	p := newPersonal(make([]byte, 32), origin, strings.Repeat("0", 32), true)
	for _, v := range []string{"full", "teaser"} {
		h, t := b.render(v, p, s)
		if len(h) > maxMailPart || len(t) > maxMailPart {
			return issueBody{}, errTooLarge
		}
		if s.provider() == "postmark" && !postmarkFits(b, v, h, t, p, s) {
			return issueBody{}, errTooLarge
		}
	}
	return b, nil
}

// postmarkFits reports whether the worst-case message, encoded the way the
// Postmark adapter sends it, stays within the single-message cap. Both mail
// parts travel in one JSON object, so each part within maxMailPart is not
// enough.
func postmarkFits(b issueBody, variant, h, t string, p personal, s nlSettings) bool {
	pm := postmark{s}
	w, err := pm.encode(outMsg{
		Code: strings.Repeat("0", 32), To: strings.Repeat("a", 254), Variant: variant,
		Subject: b.Subject, HTML: h, Text: t, Headers: listUnsubHeaders(p.UnsubURL),
	})
	return err == nil && len(w)+2 <= pmMaxOne
}

// maxSubjectBytes is the host's cap for a mail subject, in bytes.
const maxSubjectBytes = 200

// truncateBytes cuts s to at most n bytes on a rune boundary.
func truncateBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// personal is what differs per recipient: the one-click unsubscribe address,
// the open pixel (empty when tracking is off) and the click redirect (nil when
// tracking is off: links are written plain).
type personal struct {
	UnsubURL string
	OpenURL  string
	Click    func(i int) string
}

// newPersonal builds the addresses of the send with the given code. Same-site
// links and the pixel are tracked only when track is true.
func newPersonal(key []byte, origin, code string, track bool) personal {
	p := personal{UnsubURL: origin + "/p/members/unsubscribe?t=" + signTok(key, kindListUnsub, code)}
	if track {
		p.OpenURL = origin + "/p/members/o/" + signTok(key, kindOpen, code) + ".gif"
		p.Click = func(i int) string {
			return origin + "/p/members/c/" + signTok(key, kindClick(i), code) + "?l=" + strconv.Itoa(i)
		}
	}
	return p
}

// listUnsubHeaders are the RFC 8058 headers every provider message carries.
func listUnsubHeaders(unsubURL string) [][2]string {
	return [][2]string{
		{"List-Unsubscribe", "<" + unsubURL + ">"},
		{"List-Unsubscribe-Post", "List-Unsubscribe=One-Click"},
	}
}

func brLines(s string) string {
	return strings.ReplaceAll(html.EscapeString(s), "\n", "<br>\n")
}

func (b issueBody) gateLine() string {
	if b.Level == "members" {
		return "Members only below this line."
	}
	return "Paid readers only below this line."
}

// render fills the template for one recipient: variant "full" or "teaser".
// The same code path serves every provider.
func (b issueBody) render(variant string, p personal, s nlSettings) (htmlOut, textOut string) {
	teaser := variant == "teaser" && b.Gated
	body, text := b.FullHTML, b.FullText
	if teaser {
		body, text = b.TeaserHTML, b.TeaserText
	}
	name := oneLine(s.SenderName)
	if name == "" {
		name = hostOf(b.Origin)
	}
	footer := strings.TrimSpace(s.Footer)
	address := strings.TrimSpace(s.PostalAddress)
	subscribe := b.Origin + "/subscribe"
	if b.PostPath != "" {
		subscribe += "?from=" + url.QueryEscape(b.PostPath)
	}
	small := `font:13px/1.5 Arial,sans-serif;color:#666`

	var h strings.Builder
	h.WriteString(`<!doctype html><html><body style="margin:0;padding:0;background:#f4f4f4">` +
		`<div style="max-width:640px;margin:0 auto;padding:24px;background:#ffffff">` + "\n")
	h.WriteString(`<p style="margin:0 0 8px;` + small + `">` + html.EscapeString(name) + "</p>\n")
	h.WriteString(`<h1 style="margin:0 0 24px;font:bold 28px/1.25 Georgia,serif;color:#111">` + html.EscapeString(b.Title) + "</h1>\n")
	h.WriteString(body + "\n")
	if teaser {
		h.WriteString(openTag("hr", nil) + "\n")
		h.WriteString(openTag("p", nil) + html.EscapeString(b.gateLine()) + "</p>\n")
		h.WriteString(`<p style="margin:0 0 24px"><a href="` + html.EscapeString(subscribe) + `" style="display:inline-block;padding:12px 20px;background:#0b57d0;color:#ffffff;text-decoration:none;font:bold 16px Arial,sans-serif">Subscribe to keep reading</a></p>` + "\n")
	}
	h.WriteString(openTag("hr", nil) + "\n")
	if footer != "" {
		h.WriteString(`<p style="margin:0 0 8px;` + small + `">` + brLines(footer) + "</p>\n")
	}
	h.WriteString(`<p style="margin:0 0 8px;` + small + `">` + html.EscapeString(name))
	if address != "" {
		h.WriteString("<br>\n" + brLines(address))
	}
	h.WriteString("</p>\n")
	h.WriteString(`<p style="margin:0;` + small + `"><a href="` + html.EscapeString(p.UnsubURL) + `" style="color:#666">Unsubscribe (one click)</a></p>` + "\n")
	if p.OpenURL != "" {
		h.WriteString(`<img src="` + html.EscapeString(p.OpenURL) + `" width="1" height="1" alt="">`)
	}
	h.WriteString("</div></body></html>")

	var t strings.Builder
	t.WriteString(b.Title + "\n\n" + text + "\n")
	if teaser {
		t.WriteString("\n---\n\n" + b.gateLine() + "\nSubscribe to keep reading: " + subscribe + "\n")
	}
	t.WriteString("\n--\n")
	if footer != "" {
		t.WriteString(footer + "\n")
	}
	t.WriteString(name + "\n")
	if address != "" {
		t.WriteString(address + "\n")
	}
	t.WriteString("\nUnsubscribe (one click): " + p.UnsubURL + "\n")

	href := func(i int) string {
		if p.Click != nil {
			if b.ClickIdx != nil {
				if i >= 0 && i < len(b.ClickIdx) && b.ClickIdx[i] >= 0 {
					return p.Click(b.ClickIdx[i])
				}
			} else {
				return p.Click(i)
			}
		}
		if i >= 0 && i < len(b.Links) {
			return b.Origin + b.Links[i]
		}
		return b.Origin
	}
	return fillLinks(h.String(), func(i int) string { return html.EscapeString(href(i)) }), fillLinks(t.String(), href)
}
