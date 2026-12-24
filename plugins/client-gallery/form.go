package main

import (
	"mime"
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const (
	maxFormBody  = 4 << 10
	maxFormValue = 254 // runes
)

// headerValue looks a request header up whatever the case of its name.
func headerValue(h map[string]string, name string) string {
	for k, v := range h {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// parseForm reads a visitor form post. The status is 0 when the body is
// usable, else the answer: 415 for another content type, 400 for a base64
// body or a body that does not parse, 413 above 4 KiB. There is no Origin
// check: the plugin knows no site origin, and a forged door post can only sign
// the forger's own browser in.
func parseForm(r sdk.HTTPRequest) (url.Values, int) {
	return parseFormLimit(r, maxFormBody)
}

// parseFormLimit is parseForm with a body cap of max bytes.
func parseFormLimit(r sdk.HTTPRequest, max int) (url.Values, int) {
	mt, _, err := mime.ParseMediaType(headerValue(r.Headers, "content-type"))
	if err != nil || mt != "application/x-www-form-urlencoded" {
		return nil, http.StatusUnsupportedMediaType
	}
	if r.BodyB64 != "" {
		return nil, http.StatusBadRequest
	}
	if len(r.Body) > max {
		return nil, http.StatusRequestEntityTooLarge
	}
	v, err := url.ParseQuery(r.Body)
	if err != nil {
		return nil, http.StatusBadRequest
	}
	return v, 0
}

// formValue is the first value of k, trimmed and capped at 254 runes.
func formValue(v url.Values, k string) string {
	return capRunes(strings.TrimSpace(v.Get(k)), maxFormValue)
}

// capRunes cuts s to at most n runes.
func capRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// cleanText trims s, turns CR, LF and TAB into spaces, drops other control and
// invisible format characters, and reports false when the result has more than
// max runes. It never truncates.
func cleanText(s string, max int) (string, bool) {
	clean := strings.Map(func(r rune) rune {
		switch {
		case r == '\r' || r == '\n' || r == '\t':
			return ' '
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, s)
	clean = strings.TrimSpace(clean)
	return clean, utf8.RuneCountInString(clean) <= max
}

// see303 answers a form post with a redirect to a same-site path.
func see303(path string, q url.Values) sdk.HTTPResponse {
	return see303At(path, q, "")
}

// see303At is see303 with a fragment, kept only when it has the anchor shape.
func see303At(path string, q url.Values, frag string) sdk.HTTPResponse {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "\\\r\n?#:") {
		return plain(http.StatusInternalServerError, "bad redirect")
	}
	loc := path
	if len(q) > 0 {
		loc += "?" + q.Encode()
	}
	if anchorShape.MatchString(frag) {
		loc += "#" + frag
	}
	return sdk.HTTPResponse{Status: http.StatusSeeOther, Headers: map[string]string{
		"Location": loc, "Cache-Control": "no-store"}}
}
