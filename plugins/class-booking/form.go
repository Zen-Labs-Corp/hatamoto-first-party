package main

import (
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"hatamoto.dev/sdk"
)

const maxFormValue = 500 // runes

// headerValue looks a request header up whatever the case of its name.
func headerValue(h map[string]string, name string) string {
	for k, v := range h {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// capRunes cuts v to n runes.
func capRunes(v string, n int) string {
	r := []rune(v)
	if len(r) > n {
		return string(r[:n])
	}
	return v
}

// parseForm reads a form post. The status is 0 when the body is usable, else
// the answer: 415 for another content type, 400 for a base64 body or a body
// that does not parse, 413 above 16 KiB, 403 for an Origin header that is not
// the site origin (an absent one passes; when the site origin is unknown no
// Origin header can be proven to be the site's, so any is refused).
func parseForm(r sdk.HTTPRequest, origin string) (url.Values, int) {
	mt, _, err := mime.ParseMediaType(headerValue(r.Headers, "content-type"))
	if err != nil || mt != "application/x-www-form-urlencoded" {
		return nil, http.StatusUnsupportedMediaType
	}
	if r.BodyB64 != "" {
		return nil, http.StatusBadRequest
	}
	if len(r.Body) > maxBodyBytes {
		return nil, http.StatusRequestEntityTooLarge
	}
	if o := headerValue(r.Headers, "origin"); o != "" && o != origin {
		return nil, http.StatusForbidden
	}
	v, err := url.ParseQuery(r.Body)
	if err != nil {
		return nil, http.StatusBadRequest
	}
	return v, 0
}

// formValue is the first value of k, trimmed and capped at 500 runes.
func formValue(v url.Values, k string) string {
	return capRunes(strings.TrimSpace(v.Get(k)), maxFormValue)
}

// see303 answers a form post with a redirect to a same-site path, setting the
// cookies given.
func see303(path string, q url.Values, cookies ...sdk.SetCookie) sdk.HTTPResponse {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "\\\r\n?#") {
		return plain(http.StatusInternalServerError, "bad redirect")
	}
	loc := path
	if len(q) > 0 {
		loc += "?" + q.Encode()
	}
	return sdk.HTTPResponse{
		Status:     http.StatusSeeOther,
		Headers:    map[string]string{"Location": loc, "Cache-Control": "no-store"},
		SetCookies: cookies,
	}
}

// siteOrigin is the origin visitors reach the site at: the origin of the /book
// page's url, which the host provides. It is empty when that is not known. It
// is never read from the request: a header the sender controls must not decide
// which Origin a form post may carry nor where a link in a mail points.
func siteOrigin() string {
	var e struct {
		URL string `json:"url"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"path": "/book"}, &e); err != nil {
		return ""
	}
	return originOf(e.URL)
}

// registerPageExists reports that the site has a page at /register, which the
// register link needs.
func registerPageExists() bool {
	var e struct {
		URL string `json:"url"`
	}
	return callHost(sdk.FnEntitiesGet, map[string]any{"path": pathRegister}, &e) == nil && e.URL != ""
}

// originOf is scheme and host of an http(s) URL, "" for anything else.
func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

var nextRe = regexp.MustCompile(`^(/account|/day-pass(\?dates=[0-9,-]{10,160})?|/pricing(\?product=[0-9]{1,19})?|/book\?step=room&room=[A-Za-z0-9_-]{1,64}&day=\d{4}-\d{2}-\d{2}&time=\d{2}:\d{2}&length=\d{1,4}|/book\?session=[0-9]{1,19}(&step=(terms|confirm|waitlist|cancel)|&step=pay(&product=[0-9]{1,19})?)?)$`)

// cleanNext returns s when it is a place a sign-in may send the visitor back
// to, else "".
func cleanNext(s string) string {
	if len(s) > 200 || !nextRe.MatchString(s) {
		return ""
	}
	return s
}

// normEmail returns the lower-case form of an address that looks deliverable:
// one @, a local part, a domain with a dot, no spaces or control characters.
// It does not reveal anything about the address.
func normEmail(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) < 3 || len(s) > 254 {
		return "", false
	}
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune(`<>(),;:"\`, r) {
			return "", false
		}
	}
	local, domain, ok := strings.Cut(s, "@")
	if !ok || local == "" || strings.Contains(domain, "@") {
		return "", false
	}
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") {
		return "", false
	}
	return s, true
}

// emailKey is the keyed one-way key of a person's address for the one-intro
// rule: an HMAC with the install's signing key of the lower-case address
// without a +tag in the local part and, for Gmail, without dots. Without the
// key a list of addresses cannot be tested against it. It takes an address
// normEmail accepted.
func emailKey(key []byte, email string) string {
	local, domain, _ := strings.Cut(strings.ToLower(strings.TrimSpace(email)), "@")
	local, _, _ = strings.Cut(local, "+")
	if domain == "googlemail.com" {
		domain = "gmail.com"
	}
	if domain == "gmail.com" {
		local = strings.ReplaceAll(local, ".", "")
	}
	return mac(key, "intro "+local+"@"+domain)
}
