package main

import (
	"mime"
	"net/http"
	"net/url"
	"strings"

	"hatamoto.dev/sdk"
)

const (
	maxFormBody  = 16 << 10
	maxFormValue = 500 // runes
	maxExtras    = 16
)

// headerValue looks a request header up whatever the case of its name. The
// manifest must list every header the plugin reads (request_headers).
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

// formValue is the first value of k, trimmed and capped at 500 runes.
func formValue(v url.Values, k string) string {
	return capRunes(strings.TrimSpace(v.Get(k)), maxFormValue)
}

// see303 answers a form post with a redirect to a same-site path.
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
