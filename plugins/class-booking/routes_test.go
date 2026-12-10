package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestRouteNeedsStaff(t *testing.T) {
	newFakeHost(t)
	for _, u := range []*sdk.HTTPUser{nil, asViewer} {
		if code, _ := adminGet(t, "/admin/status", nil, u, nil); code != http.StatusForbidden {
			t.Errorf("user %+v: status %d, want 403", u, code)
		}
	}
	for _, u := range []*sdk.HTTPUser{asOwner, asEditor} {
		if code, _ := adminGet(t, "/admin/status", nil, u, nil); code != http.StatusOK {
			t.Errorf("user %+v: status %d, want 200", u, code)
		}
	}
}

func TestRouteUnknown(t *testing.T) {
	newFakeHost(t)
	res, err := serve(sdk.HTTPRequest{Method: "GET", Path: "/nope", Pattern: "/nope", User: asEditor})
	if err != nil || res.Status != http.StatusNotFound {
		t.Errorf("unknown route: %d, %v", res.Status, err)
	}
	// The method is part of the key.
	res, _ = serve(sdk.HTTPRequest{Method: "DELETE", Path: "/admin/status", Pattern: "/admin/status", User: asEditor})
	if res.Status != http.StatusNotFound {
		t.Errorf("DELETE /admin/status: %d, want 404", res.Status)
	}
}

func TestRouteHeadIsGet(t *testing.T) {
	newFakeHost(t)
	res, _ := serve(sdk.HTTPRequest{Method: "HEAD", Path: "/admin/status", Pattern: "/admin/status", User: asEditor})
	if res.Status != http.StatusOK {
		t.Errorf("HEAD /admin/status: %d, want 200", res.Status)
	}
}

func TestDecodeBody(t *testing.T) {
	type row struct {
		Name string `json:"name"`
	}
	ok := func(body string) bool { return decodeBody(sdk.HTTPRequest{Body: body}, &row{}) }
	if !ok(`{"name":"a"}`) {
		t.Error("a plain body is refused")
	}
	for name, body := range map[string]string{
		"unknown field": `{"name":"a","x":1}`,
		"trailing data": `{"name":"a"} {}`,
		"not json":      `name`,
		"too big":       `{"name":"` + strings.Repeat("a", maxBodyBytes) + `"}`,
	} {
		if ok(body) {
			t.Errorf("%s: accepted", name)
		}
	}
	if decodeBody(sdk.HTTPRequest{BodyB64: "AAAA"}, &row{}) {
		t.Error("a binary body is accepted")
	}
}

func TestPathID(t *testing.T) {
	for v, want := range map[string]bool{"1": true, "42": true, "9007199254740992": true, "0": false, "-3": false, "x": false, "": false, "9007199254740993": false} {
		if _, got := pathID(sdk.HTTPRequest{PathValues: map[string]string{"id": v}}); got != want {
			t.Errorf("pathID(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestWriteErrorFixedText(t *testing.T) {
	newFakeHost(t)
	leak := "database: duplicate key value violates unique constraint \"cb_other\" Key (email)=(ann@example.com)"
	res := writeError(&sdk.HostError{Code: sdk.ErrInvalidArgument, Message: leak})
	if res.Status != http.StatusServiceUnavailable || strings.Contains(res.Body, "example.com") || strings.Contains(res.Body, "cb_other") {
		t.Errorf("unmapped error: %d %s", res.Status, res.Body)
	}
	res = writeError(&sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "database: duplicate key value violates unique constraint \"cb_rooms_name_key\""})
	if res.Status != http.StatusConflict {
		t.Errorf("room name clash: %d", res.Status)
	}
}

func TestStatusAsEditor(t *testing.T) {
	newFakeHost(t)
	code, body := adminGet(t, "/admin/status", nil, asEditor, nil)
	if code != http.StatusOK || body["ok"] != true || body["role"] != "editor" || body["timezone"] != "UTC" ||
		body["tz_is_default"] != true || body["booking_opens_days"] != 14.0 {
		t.Errorf("status = %d %v", code, body)
	}
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Berlin","studio_name":"Flow"}`
	_, body = adminGet(t, "/admin/status", nil, asOwner, nil)
	if body["timezone"] != "Europe/Berlin" || body["tz_is_default"] != false || body["studio_name"] != "Flow" || body["role"] != "owner" {
		t.Errorf("status = %v", body)
	}
}

// TestStatusSettingsFailure: a host error answers with defaults, logs the
// code only, and puts no host text in the body.
func TestStatusSettingsFailure(t *testing.T) {
	h := newFakeHost(t)
	orig := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnSettingsGet {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret host text"}
		}
		return orig(fn, args, out)
	}
	res, _ := serve(sdk.HTTPRequest{Method: "GET", Path: "/admin/status", Pattern: "/admin/status", User: asEditor})
	if res.Status != http.StatusOK || strings.Contains(res.Body, "secret") {
		t.Errorf("status = %d %s", res.Status, res.Body)
	}
	if len(h.logs) != 1 || strings.Contains(h.logs[0], "secret") || !strings.Contains(h.logs[0], sdk.ErrUnavailable) {
		t.Errorf("logs = %v", h.logs)
	}
}
