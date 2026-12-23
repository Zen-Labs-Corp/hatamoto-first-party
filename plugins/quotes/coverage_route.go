package main

import (
	"net/http"
	"net/url"
	"strings"

	"hatamoto.dev/sdk"
)

const coveragePath = "/coverage"

// serveCoverage turns the posted postcode into the coverage page address. It
// only redirects: nothing is stored, logged or echoed raw.
func serveCoverage(r sdk.HTTPRequest) sdk.HTTPResponse {
	form, ok := formBody(r)
	if !ok {
		return plain(http.StatusBadRequest, "bad request")
	}
	loc := coveragePath
	if pc := cleanPostcode(form.Get("postcode")); pc != "" {
		loc += "?postcode=" + strings.ReplaceAll(url.QueryEscape(pc), "+", "%20")
	}
	return sdk.HTTPResponse{Status: http.StatusSeeOther, Headers: map[string]string{"Location": loc, "Cache-Control": "no-store"}}
}
