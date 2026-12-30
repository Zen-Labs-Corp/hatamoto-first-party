package main

import (
	"mime"
	"net/http"
	"net/url"
	"strings"

	"hatamoto.dev/sdk"
)

const maxFormBody = 16 << 10

// headerValue looks a request header up whatever the case of its name.
func headerValue(h map[string]string, name string) string {
	for k, v := range h {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// parseForm reads a guest form post. The status is 0 when the body is usable,
// else the answer: 415 for another content type, 400 for a base64 body or a
// body that does not parse, 413 above 16 KiB, 403 for an Origin header that is
// not the site origin (an absent one passes; when the site origin is unknown
// no Origin header can be proven to be the site's, so any is refused).
func parseForm(r sdk.HTTPRequest, siteOrigin string) (url.Values, int) {
	mt, _, err := mime.ParseMediaType(headerValue(r.Headers, "content-type"))
	if err != nil || mt != "application/x-www-form-urlencoded" {
		return nil, http.StatusUnsupportedMediaType
	}
	if r.BodyB64 != "" {
		return nil, http.StatusBadRequest
	}
	if len(r.Body) > maxFormBody {
		return nil, http.StatusRequestEntityTooLarge
	}
	if o := headerValue(r.Headers, "origin"); o != "" && o != siteOrigin {
		return nil, http.StatusForbidden
	}
	v, err := url.ParseQuery(r.Body)
	if err != nil {
		return nil, http.StatusBadRequest
	}
	return v, 0
}

// capRunes cuts v to n runes.
func capRunes(v string, n int) string {
	r := []rune(v)
	if len(r) > n {
		return string(r[:n])
	}
	return v
}

// formValue is the first value of k, trimmed and capped at 200 runes.
func formValue(v url.Values, k string) string {
	return capRunes(strings.TrimSpace(v.Get(k)), 200)
}

// see303 answers a form post (or a search) with a redirect to a same-site
// path.
func see303(path string, q url.Values) sdk.HTTPResponse {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "\\\r\n?#") {
		return plain(http.StatusInternalServerError, "bad redirect")
	}
	loc := path
	if len(q) > 0 {
		loc += "?" + q.Encode()
	}
	return sdk.HTTPResponse{Status: http.StatusSeeOther, Headers: map[string]string{
		"Location": loc, "Cache-Control": "no-store"}}
}

// formError is the plain-text answer to a post that breaks the form rules.
func formError(status int) sdk.HTTPResponse {
	res := plain(status, http.StatusText(status))
	res.Headers["Cache-Control"] = "no-store"
	return res
}

// noSiteAddressText is what a guest reads when the site address is blank: the
// forms and payment links need it to prove an Origin and build return links.
const noSiteAddressText = "This form is not ready yet: the site owner needs to set the site address (Settings, General, Site address)."

// noSiteAddress is the 503 for a guest post made before the site address is set.
func noSiteAddress() sdk.HTTPResponse {
	res := plain(http.StatusServiceUnavailable, noSiteAddressText)
	res.Headers["Cache-Control"] = "no-store"
	return res
}
