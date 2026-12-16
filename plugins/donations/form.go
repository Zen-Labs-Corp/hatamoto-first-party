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
	pathDonate   = "/donate"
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

// parseForm reads a donor form post. The status is 0 when the body is usable,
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
		return sdk.HTTPResponse{Status: http.StatusInternalServerError, Headers: map[string]string{"Content-Type": "text/plain; charset=utf-8"}, Body: "bad redirect"}
	}
	loc := path
	if len(q) > 0 {
		loc += "?" + q.Encode()
	}
	return sdk.HTTPResponse{Status: http.StatusSeeOther, Headers: map[string]string{
		"Location": loc, "Cache-Control": "no-store"}}
}

// seeOffsite answers a request with a 303 to an https address on one of
// hosts, which plugin.json lists in redirect_hosts. ok is false for any other
// address; the caller then shows its own error page.
func seeOffsite(raw string, hosts map[string]bool) (sdk.HTTPResponse, bool) {
	if !leaveURLOK(raw, hosts) {
		return sdk.HTTPResponse{}, false
	}
	return sdk.HTTPResponse{Status: http.StatusSeeOther, Headers: map[string]string{
		"Location": raw, "Cache-Control": "no-store"}}, true
}

// siteOrigin is the origin donors reach the site at: the origin of the /donate
// page's url (filled when the site address is set), which the host provides.
// It is empty when that is not known. It is never read from the request: a
// header the sender controls must not decide where Stripe sends the donor back
// to, nor which Origin a form post may carry.
func siteOrigin() string {
	var e struct {
		URL string `json:"url"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"path": pathDonate}, &e); err != nil {
		return ""
	}
	return originOf(e.URL)
}

// originOf is scheme and host of an http(s) URL, "" for anything else.
func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}
