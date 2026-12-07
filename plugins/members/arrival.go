package main

import (
	"encoding/json"
	"io"
	"net/url"
	"slices"
	"strings"

	"hatamoto.dev/sdk"
)

// Arrival labels. Core keeps the first and last touch of a visit per tab and
// posts it as the form field hm_attr to forms marked data-hm-attr. The signup
// reads that field and stores one coarse label in the signup event: never the
// referrer, never the campaign. The rules are the ones of core's traffic
// channels, mapped onto the labels the dashboard shows.

// maxArrivalRaw matches core's cap on the hm_attr field.
const maxArrivalRaw = 1024

type arrivalTouch struct {
	Host     string `json:"h"`
	Source   string `json:"s"`
	Medium   string `json:"m"`
	Campaign string `json:"c"`
	Path     string `json:"p"`
	Paid     bool   `json:"g"`
}

type arrivalAttr struct {
	First *arrivalTouch `json:"f"`
	Last  *arrivalTouch `json:"l"`
}

// Referrer host tables, copied from core's traffic channels. A host matches
// when it equals an entry or is a subdomain of it; bare names match the label
// before a public suffix.
var (
	searchHosts = []string{"google", "bing", "duckduckgo", "yahoo", "baidu", "yandex", "ecosia", "brave", "kagi", "startpage", "qwant"}
	socialHosts = []string{"facebook.com", "instagram.com", "x.com", "twitter.com", "t.co", "linkedin.com", "lnkd.in", "reddit.com", "pinterest.com", "youtube.com", "tiktok.com"}
	// webmailHosts are checked before searchHosts: mail.google.com is email.
	webmailHosts = []string{"mail.google.com", "outlook.live.com", "outlook.office.com", "mail.yahoo.com"}
	// secondLevel are the second-level labels of two-part public suffixes (co.uk).
	secondLevel = []string{"co", "com", "org", "net", "ac", "gov"}
)

func hostIs(host string, list []string) bool {
	for _, h := range list {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

// isSearchHost matches a search-engine name followed by a one- or two-label
// public suffix behind any subdomains: www.google.de and search.yahoo.co.jp
// match, google.evil.com does not.
func isSearchHost(host string) bool {
	labels := strings.Split(host, ".")
	for i, label := range labels {
		after := labels[i+1:]
		if len(after) == 0 || len(after) > 2 {
			continue
		}
		if len(after) == 2 && !slices.Contains(secondLevel, after[0]) {
			continue
		}
		if slices.Contains(searchHosts, label) {
			return true
		}
	}
	return false
}

// arrivalLabel classifies the first touch (else the last) of a raw hm_attr
// value. ok is false for empty, oversize or malformed input. The raw value is
// never logged.
func arrivalLabel(raw, selfHost string) (label string, ok bool) {
	if raw == "" || len(raw) > maxArrivalRaw {
		return "", false
	}
	dec := json.NewDecoder(strings.NewReader(raw)) // unknown keys are ignored: core may add fields
	var a arrivalAttr
	if dec.Decode(&a) != nil {
		return "", false
	}
	if _, err := dec.Token(); err != io.EOF {
		return "", false
	}
	t := a.First
	if t == nil {
		t = a.Last
	}
	if t == nil {
		return "", false
	}
	return classifyArrival(*t, selfHost), true
}

// classifyArrival maps core's channel rules onto the labels.
func classifyArrival(t arrivalTouch, selfHost string) string {
	host := bareHost(cleanTouch(t.Host, 100))
	medium := cleanTouch(t.Medium, 64)
	source := cleanTouch(t.Source, 64)
	if host != "" && host == selfHost {
		host = ""
	}
	switch {
	case t.Paid, medium == "cpc", medium == "ppc", medium == "display", strings.HasPrefix(medium, "paid"):
		return "other"
	case medium == "email", medium == "e-mail", medium == "newsletter":
		return "newsletter"
	case medium == "social", medium == "social-network", medium == "sm":
		return "social"
	case medium == "organic":
		return "search"
	}
	switch {
	case host != "" && hostIs(host, webmailHosts): // before search: mail.google.com
		return "newsletter"
	case host != "" && isSearchHost(host):
		return "search"
	case host != "" && hostIs(host, socialHosts):
		return "social"
	case host != "", source != "":
		return "shared"
	}
	return "direct"
}

// cleanTouch lower-cases s, keeps [a-z0-9._~:/-] and cuts it to max bytes, as
// core's tracker does before it posts a touch.
func cleanTouch(s string, max int) string {
	var b strings.Builder
	for _, c := range strings.ToLower(s) {
		if b.Len() >= max {
			break
		}
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.ContainsRune("._~:/-", c) {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// bareHost drops a port, a trailing dot and a leading "www.".
func bareHost(h string) string {
	h = strings.ToLower(h)
	if i := strings.LastIndexByte(h, ':'); i >= 0 && !strings.Contains(h[i:], "]") {
		h = h[:i]
	}
	return strings.TrimPrefix(strings.TrimSuffix(h, "."), "www.")
}

// selfHostOf is the bare host the request came from: its Origin, else its
// Referer (both are passed to public routes).
func selfHostOf(r sdk.HTTPRequest) string {
	for _, k := range []string{"origin", "referer"} {
		if u, err := url.Parse(r.Headers[k]); err == nil && u.Host != "" {
			return bareHost(u.Host)
		}
	}
	return ""
}

// signupLabel is the label stored on the signup event: hm_attr first, then the
// ref cookie, then "other".
func signupLabel(r sdk.HTTPRequest, form url.Values) string {
	if l, ok := arrivalLabel(form.Get("hm_attr"), selfHostOf(r)); ok {
		return l
	}
	return refLabel(r)
}
