package main

import (
	"mime"
	"net/http"
	"net/url"
	"strings"

	"hatamoto.dev/sdk"
)

const maxFormBody = 128 << 10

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
// body that does not parse, 413 above 128 KiB, 403 for an Origin header that is
// not the site origin. When the site origin is unknown no Origin check is
// made; the form token still applies.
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
	if o := headerValue(r.Headers, "origin"); siteOrigin != "" && o != "" && o != siteOrigin {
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

// see303 answers a form post with a redirect to a same-site path. The answer
// is never cached.
func see303(path string, q url.Values) sdk.HTTPResponse {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "\\\r\n?#") {
		return formError(http.StatusInternalServerError)
	}
	loc := path
	if len(q) > 0 {
		loc += "?" + q.Encode()
	}
	return sdk.HTTPResponse{Status: http.StatusSeeOther, Headers: map[string]string{
		"Location": loc, "Cache-Control": "no-store"}}
}

// back redirects to path with the outcome code in the page query key "cfp".
func back(path, code string, extra url.Values) sdk.HTTPResponse {
	q := url.Values{}
	for k, v := range extra {
		q[k] = v
	}
	q.Set("cfp", code)
	return see303(path, q)
}

// formError is the plain-text answer to a post that breaks the form rules.
func formError(status int) sdk.HTTPResponse {
	res := plain(status, http.StatusText(status))
	res.Headers["Cache-Control"] = "no-store"
	return res
}

// siteOrigin is the origin the site is reached at: the origin of the call for
// proposals page's url (filled when the site address is set), else the
// site_url setting, else "". It is never read from the request: a header the
// sender controls must not decide where a mail link points.
func siteOrigin(s settings) string {
	var e struct {
		URL string `json:"url"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"path": "/call-for-proposals"}, &e); err == nil {
		if o := originOf(e.URL); o != "" {
			return o
		}
	}
	return originOf(s.SiteURL)
}

// originOf is scheme and host of an http(s) URL, "" for anything else.
func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}
