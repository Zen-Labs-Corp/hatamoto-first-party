package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const testOrigin = "https://salon.example.test"

func formReq(body string, h map[string]string) sdk.HTTPRequest {
	hd := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	for k, v := range h {
		hd[k] = v
	}
	return sdk.HTTPRequest{Method: http.MethodPost, Body: body, Headers: hd}
}

func TestParseForm(t *testing.T) {
	v, code := parseForm(formReq("a=1&b=x+y", map[string]string{"origin": testOrigin}), testOrigin)
	if code != 0 || v.Get("a") != "1" || v.Get("b") != "x y" {
		t.Fatalf("valid post = %v, %d", v, code)
	}
	if _, code := parseForm(formReq("a=1", nil), testOrigin); code != 0 {
		t.Errorf("no Origin header = %d, want 0", code)
	}
	cases := []struct {
		name string
		req  sdk.HTTPRequest
		want int
	}{
		{"json", formReq("a=1", map[string]string{"Content-Type": "application/json"}), http.StatusUnsupportedMediaType},
		{"no type", sdk.HTTPRequest{Body: "a=1"}, http.StatusUnsupportedMediaType},
		{"base64", func() sdk.HTTPRequest { r := formReq("", nil); r.BodyB64 = "YT0x"; return r }(), http.StatusBadRequest},
		{"too big", formReq("a="+strings.Repeat("x", maxFormBody), nil), http.StatusRequestEntityTooLarge},
		{"foreign origin", formReq("a=1", map[string]string{"Origin": "https://evil.example.test"}), http.StatusForbidden},
		{"origin unknown", formReq("a=1", map[string]string{"Origin": testOrigin}), http.StatusForbidden},
		{"bad escape", formReq("a=%zz", nil), http.StatusBadRequest},
	}
	for _, c := range cases {
		origin := testOrigin
		if c.name == "origin unknown" {
			origin = ""
		}
		if _, got := parseForm(c.req, origin); got != c.want {
			t.Errorf("%s = %d, want %d", c.name, got, c.want)
		}
	}
}

func TestFormValueAndSee303(t *testing.T) {
	v := url.Values{"a": {"  " + strings.Repeat("é", 600) + "  "}}
	if got := []rune(formValue(v, "a")); len(got) != maxFormValue {
		t.Errorf("formValue has %d runes, want %d", len(got), maxFormValue)
	}
	r := see303("/appointments", url.Values{"step": {"taken"}})
	if r.Status != http.StatusSeeOther || r.Headers["Location"] != "/appointments?step=taken" {
		t.Errorf("see303 = %d %q", r.Status, r.Headers["Location"])
	}
	for _, bad := range []string{"//evil.example.test", "https://x", "/a?b", "/a\r\nX: y", `/a\b`} {
		if got := see303(bad, nil); got.Status != http.StatusInternalServerError {
			t.Errorf("see303(%q) = %d, want 500", bad, got.Status)
		}
	}
}

func TestServePublicDispatch(t *testing.T) {
	newFakeHost(t)
	for _, p := range []struct{ method, pattern string }{
		{http.MethodPost, routeHold}, {http.MethodPost, routeDetails}, {http.MethodPost, routeConfirm},
		{http.MethodPost, routeMove}, {http.MethodPost, routeCancel}, {http.MethodGet, routeICS},
	} {
		if _, ok := servePublic(sdk.HTTPRequest{Method: p.method, Pattern: p.pattern}); !ok {
			t.Errorf("%s %s is not routed", p.method, p.pattern)
		}
	}
	for _, p := range []struct{ method, pattern string }{
		{http.MethodGet, routeHold}, {http.MethodPost, routeICS}, {http.MethodGet, "/admin/staff"}, {http.MethodPost, "/other"},
	} {
		if _, ok := servePublic(sdk.HTTPRequest{Method: p.method, Pattern: p.pattern}); ok {
			t.Errorf("%s %s is routed by servePublic", p.method, p.pattern)
		}
	}
}

func TestSiteOrigin(t *testing.T) {
	h := newFakeHost(t)
	h.entities = func(string, map[string]any) (string, error) {
		return `{"url":"https://salon.example.test/appointments"}`, nil
	}
	if got := siteOrigin(); got != testOrigin {
		t.Errorf("siteOrigin = %q", got)
	}
	h.entities = func(string, map[string]any) (string, error) { return `{"url":""}`, nil }
	if got := siteOrigin(); got != "" {
		t.Errorf("empty url gave %q", got)
	}
	h.entities = nil
	if got := siteOrigin(); got != "" {
		t.Errorf("host error gave %q", got)
	}
	for _, bad := range []string{"javascript:alert(1)", "ftp://x.example.test", "/relative", "http://"} {
		if originOf(bad) != "" {
			t.Errorf("originOf(%q) is not empty", bad)
		}
	}
}

// The birth date field follows the setting: ignored when off, optional or
// required otherwise, a real date from 1900 up to today.
func TestBirthFrom(t *testing.T) {
	today := time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		mode, in, date, step string
	}{
		{"off", "1990-05-17", "", ""},
		{"off", "", "", ""},
		{"optional", "", "", ""},
		{"optional", "1990-05-17", "1990-05-17", ""},
		{"optional", "1990-02-30", "", stepBadDate},
		{"optional", "17/05/1990", "", stepBadDate},
		{"optional", "1899-12-31", "", stepBadDate},
		{"optional", "1900-01-01", "1900-01-01", ""},
		{"optional", "2027-01-11", "", stepBadDate},
		{"optional", "2027-01-10", "2027-01-10", ""},
		{"required", "", "", stepBirth},
		{"required", "1990-05-17", "1990-05-17", ""},
	} {
		date, step := birthFrom(url.Values{"birth_date": {c.in}}, c.mode, today)
		if date != c.date || step != c.step {
			t.Errorf("%s %q = %q, %q; want %q, %q", c.mode, c.in, date, step, c.date, c.step)
		}
	}
	if detailsProblems[stepBirth] != "Please enter your date of birth." {
		t.Errorf("message = %q", detailsProblems[stepBirth])
	}
}

// The details form shows the date field only when asked for, and the note on
// personal details only for a service with a form.
func TestDetailsFormBirthField(t *testing.T) {
	off := renderFlow(t, "sbk_details", map[string]any{"token": "x", "steps": []any{}})
	if strings.Contains(off, "birth_date") || strings.Contains(off, "personal details") {
		t.Errorf("field or note shown by default:\n%s", off)
	}
	opt := renderFlow(t, "sbk_details", map[string]any{"token": "x", "steps": []any{}, "birth": true, "birth_required": false})
	if !strings.Contains(opt, `<input id="sbk-birth" type="date" name="birth_date">`) || !strings.Contains(opt, "Date of birth (optional)") {
		t.Errorf("optional field:\n%s", opt)
	}
	req := renderFlow(t, "sbk_details", map[string]any{"token": "x", "steps": []any{}, "birth": true, "birth_required": true,
		"form_note": "Please keep personal details out of the notes."})
	if !strings.Contains(req, `type="date" name="birth_date" required`) || strings.Contains(req, "Date of birth (optional)") || !strings.Contains(req, "personal details") {
		t.Errorf("required field:\n%s", req)
	}
}
