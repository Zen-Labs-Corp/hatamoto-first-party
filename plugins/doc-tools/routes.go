package main

import (
	"encoding/json"
	"net/http"
	"strconv"

	"hatamoto.dev/sdk"
)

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
		return ping(), nil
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

// reply sends v as JSON that must not be cached.
func reply(code int, v any) sdk.HTTPResponse {
	return replyWith(code, v, "no-store")
}

// replyCached sends v as JSON that a shared cache may keep for maxAge seconds.
func replyCached(code int, v any, maxAge int) sdk.HTTPResponse {
	return replyWith(code, v, "public, max-age="+strconv.Itoa(maxAge))
}

func replyWith(code int, v any, cache string) sdk.HTTPResponse {
	b, err := json.Marshal(v)
	if err != nil {
		return plain(http.StatusInternalServerError, "internal error")
	}
	return sdk.HTTPResponse{
		Status:  code,
		Headers: map[string]string{"Content-Type": "application/json; charset=utf-8", "Cache-Control": cache},
		Body:    string(b),
	}
}

type pingFeedback struct {
	RetentionDays int  `json:"retention_days"`
	Comment       bool `json:"comment"`
}

// ping tells a theme that the plugin is installed and how feedback behaves.
// It always answers 200: any other status means "plugin absent" to the theme.
func ping() sdk.HTTPResponse {
	cfg := loadConfig()
	return replyCached(http.StatusOK, struct {
		Feedback pingFeedback `json:"feedback"`
	}{pingFeedback{cfg.retention, cfg.comment}}, 300)
}
