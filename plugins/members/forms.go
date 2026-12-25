package main

import (
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"hatamoto.dev/sdk"
)

const (
	// maxFormBody caps a posted form.
	maxFormBody = 8192
	// maxPrefsBody caps POST /prefs, which also carries the directory listing
	// form: 16 fields of up to 2000 characters, urlencoded.
	maxPrefsBody = 65536
	// maxPath caps a stored or redirected path.
	maxPath = 512
	// tokenLen is the length of newToken's output.
	tokenLen = 43
)

// readForm applies the checks every public POST shares: a urlencoded body, no
// base64 body, at most maxFormBody bytes. A non-nil response is the refusal.
func readForm(r sdk.HTTPRequest) (url.Values, *sdk.HTTPResponse) {
	return readFormMax(r, maxFormBody)
}

// readFormMax is readForm with its own body cap.
func readFormMax(r sdk.HTTPRequest, limit int) (url.Values, *sdk.HTTPResponse) {
	refuse := func(code int, msg string) (url.Values, *sdk.HTTPResponse) {
		res := plain(code, msg)
		res.Headers["Cache-Control"] = "no-store"
		return nil, &res
	}
	if mt, _, err := mime.ParseMediaType(r.Headers["content-type"]); err != nil || mt != "application/x-www-form-urlencoded" {
		return refuse(http.StatusUnsupportedMediaType, "unsupported media type")
	}
	if r.BodyB64 != "" {
		return refuse(http.StatusBadRequest, "bad request")
	}
	if len(r.Body) > limit {
		return refuse(http.StatusRequestEntityTooLarge, "request too large")
	}
	form, err := url.ParseQuery(r.Body)
	if err != nil {
		return refuse(http.StatusBadRequest, "bad request")
	}
	return form, nil
}

// cleanPath accepts a same-site path the host will take as a Location: it
// starts with one "/", has no backslash, control or space byte, no scheme or
// host, and fits maxPath. Bytes >= 0x80 are percent-encoded first, because
// core hands templates the decoded request path.
func cleanPath(p string) (string, bool) {
	p = escapeHigh(p)
	if p == "" || len(p) > maxPath || p[0] != '/' || strings.HasPrefix(p, "//") || strings.Contains(p, "\\") {
		return "", false
	}
	for i := 0; i < len(p); i++ {
		if p[i] <= 0x20 || p[i] == 0x7f {
			return "", false
		}
	}
	u, err := url.Parse(p)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" || !strings.HasPrefix(u.Path, "/") {
		return "", false
	}
	return p, true
}

// pathOrEmpty is cleanPath that answers "" for a path it refuses.
func pathOrEmpty(p string) string {
	c, _ := cleanPath(p)
	return c
}

// escapeHigh percent-encodes every byte >= 0x80, leaving ASCII untouched.
func escapeHigh(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		if c := p[i]; c >= 0x80 {
			fmt.Fprintf(&b, "%%%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// validTokenShape reports whether s can be a token newToken made: 43
// characters of the base64url alphabet.
func validTokenShape(s string) bool {
	if len(s) != tokenLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '_':
		default:
			return false
		}
	}
	return true
}
