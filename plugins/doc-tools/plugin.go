// Command doc-tools is a Hatamoto plugin. Reader tools for documentation:
// instant search, page feedback and a Markdown copy of every doc page.
//
// This is the contract scaffold: every route answers a safe stub. Search,
// Markdown, feedback and the admin page arrive in a later release.
package main

import (
	"net/http"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnHTTP(serve) }

// serve never returns a Go error and reads no input.
func serve(r sdk.HTTPRequest) (sdk.HTTPResponse, error) {
	// Core mounts GET routes, which also match HEAD.
	get := r.Method == http.MethodGet || r.Method == http.MethodHead
	switch {
	case get && r.Pattern == "/search":
		return jsonReply(http.StatusOK, `{"results":[],"all_url":""}`), nil
	case get && r.Pattern == "/md":
		return plain(http.StatusNotFound, "not found"), nil
	case r.Method == http.MethodPost && r.Pattern == "/feedback":
		return sdk.HTTPResponse{
			Status:  http.StatusSeeOther,
			Headers: map[string]string{"Location": "/?fb=error", "Cache-Control": "no-store"},
		}, nil
	case get && r.Pattern == "/ping":
		// The scaffold reports the setting defaults; the feedback release reads the settings.
		res := jsonReply(http.StatusOK, `{"feedback":{"retention_days":180,"comment":true}}`)
		res.Headers["Cache-Control"] = "public, max-age=300"
		return res, nil
	case get && r.Pattern == "/admin/feedback":
		return jsonReply(http.StatusOK, `{"pages":[]}`), nil
	}
	return plain(http.StatusNotFound, "not found"), nil
}

func plain(code int, body string) sdk.HTTPResponse {
	return sdk.HTTPResponse{
		Status:  code,
		Headers: map[string]string{"Content-Type": "text/plain; charset=utf-8"},
		Body:    body,
	}
}

// jsonReply sends a ready-made JSON body.
func jsonReply(code int, body string) sdk.HTTPResponse {
	return sdk.HTTPResponse{
		Status:  code,
		Headers: map[string]string{"Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store"},
		Body:    body,
	}
}
