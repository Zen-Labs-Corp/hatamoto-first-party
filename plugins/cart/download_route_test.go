package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const (
	dlOrderToken = "0123456789abcdef0123456789abcdef"
	dlMedia      = "11111111-1111-4111-8111-111111111111"
)

// dlShop wires a fake host whose download row answers find and count with the
// given cells, plus a private media library holding dlMedia.
func dlShop(t *testing.T, find, count string) (*fakeHost, *fakeMedia) {
	t.Helper()
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlDownloadFind:
			return find, nil
		case sqlDownloadCount:
			return count, nil
		}
		t.Errorf("unexpected statement %.60q", c.sql)
		return `null`, nil
	}
	m := &fakeMedia{items: map[string]fakeItem{dlMedia: {Filename: "guide.pdf"}}}
	callHost = m.wrap(callHost)
	return h, m
}

func getDL(path string) sdk.HTTPResponse {
	resp, err := serve(sdk.HTTPRequest{Method: "GET", Path: path})
	if err != nil {
		panic(err)
	}
	return resp
}

func dlFound(ok string) string {
	return `{"order_token":"` + dlOrderToken + `","media_id":"` + dlMedia + `","ok":` + ok + `}`
}

func counts(h *fakeHost) int {
	n := 0
	for _, c := range h.calls {
		if c.sql == sqlDownloadCount {
			n++
		}
	}
	return n
}

func TestDownloadRouteRefusesBadAndUnknownTokens(t *testing.T) {
	h, m := dlShop(t, `null`, `null`)
	for _, p := range []string{"/dl/short", "/dl/" + strings.ToUpper(dlOrderToken), "/dl/" + dlOrderToken + "0", "/dl/"} {
		if r := getDL(p); r.Status != 404 || r.Headers["Cache-Control"] != "no-store" {
			t.Errorf("%s: %d %v", p, r.Status, r.Headers)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("a malformed token made %d db calls", len(h.calls))
	}
	if r := getDL("/dl/" + dlOrderToken); r.Status != 404 || r.Headers["Cache-Control"] != "no-store" || len(r.SetCookies) != 0 {
		t.Errorf("unknown token: %d %v", r.Status, r.Headers)
	}
	if m.signs != 0 || counts(h) != 0 {
		t.Error("an unknown token signed or counted")
	}
}

func TestDownloadRouteSpentGoesBackToTheOrder(t *testing.T) {
	h, m := dlShop(t, dlFound(`false`), `null`)
	r := getDL("/dl/" + dlOrderToken)
	if r.Status != 303 || r.Headers["Location"] != "/order?t="+dlOrderToken || len(r.SetCookies) != 1 || !strings.Contains(r.SetCookies[0].Value, "dl") {
		t.Errorf("spent = %d %v %+v", r.Status, r.Headers, r.SetCookies)
	}
	if m.signs != 0 || counts(h) != 0 {
		t.Error("a spent file signed or counted")
	}
}

func TestDownloadRouteServesASignedLink(t *testing.T) {
	h, m := dlShop(t, dlFound(`true`), `{"counted":true,"used":1,"max":5}`)
	r := getDL("/dl/" + dlOrderToken)
	if r.Status != 303 || r.Headers["Location"] != "/-/pm/tok-"+dlMedia || r.Headers["Cache-Control"] != "no-store" || len(r.SetCookies) != 0 {
		t.Fatalf("ok = %d %v %+v", r.Status, r.Headers, r.SetCookies)
	}
	a := m.lastSign
	if a.TTLSeconds != 600 || !a.Download || a.Size != sdk.MediaSizeOriginal || len(a.IDs) != 1 || a.IDs[0] != dlMedia || a.Filename != "guide.pdf" {
		t.Errorf("sign args = %+v", a)
	}
	if counts(h) != 1 {
		t.Errorf("counts = %d, want 1", counts(h))
	}
	// The count carries the hash of the token, never the token.
	for _, c := range h.calls {
		for _, a := range c.args {
			if a == dlOrderToken {
				t.Error("the token reached the database in plain")
			}
		}
	}
	for _, l := range h.logs {
		if strings.Contains(l, dlOrderToken) {
			t.Error("the token was logged")
		}
	}
}

// A failed signing burns no use (the count statement never runs).
func TestDownloadRouteFailedSignCountsNothing(t *testing.T) {
	h, m := dlShop(t, dlFound(`true`), `{"counted":true,"used":1,"max":5}`)
	m.signErr = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "no storage"}
	r := getDL("/dl/" + dlOrderToken)
	if r.Status != 303 || r.Headers["Location"] != "/order?t="+dlOrderToken || len(r.SetCookies) != 1 || !strings.Contains(r.SetCookies[0].Value, "error") {
		t.Errorf("sign error = %d %v %+v", r.Status, r.Headers, r.SetCookies)
	}
	if counts(h) != 0 {
		t.Error("a failed signing counted a use")
	}
}

// A row that closes between the check and the count discards the link.
func TestDownloadRouteLostRaceAnswersDl(t *testing.T) {
	_, _ = dlShop(t, dlFound(`true`), `null`)
	r := getDL("/dl/" + dlOrderToken)
	if r.Status != 303 || r.Headers["Location"] != "/order?t="+dlOrderToken || !strings.Contains(r.SetCookies[0].Value, "dl") {
		t.Errorf("lost race = %d %v", r.Status, r.Headers)
	}
}

func TestDownloadRouteOmitsAnOddFilename(t *testing.T) {
	_, m := dlShop(t, dlFound(`true`), `{"counted":true,"used":1,"max":5}`)
	m.items[dlMedia] = fakeItem{Filename: `my "guide".pdf`}
	if r := getDL("/dl/" + dlOrderToken); r.Status != 303 || r.Headers["Location"] != "/-/pm/tok-"+dlMedia {
		t.Errorf("odd name = %d %v", r.Status, r.Headers)
	}
	if m.lastSign.Filename != "" {
		t.Errorf("filename = %q, want none", m.lastSign.Filename)
	}
}

func TestMediaPath(t *testing.T) {
	for raw, want := range map[string]string{
		"https://shop.example/-/pm/abc":         "/-/pm/abc",
		"/-/pm/abc?x=1":                         "/-/pm/abc?x=1",
		"https://shop.example/-/pm/a%20b?d=1&e": "/-/pm/a%20b?d=1&e",
		"https://shop.example/other/abc":        "",
		"//evil.example/-/pm/x":                 "/-/pm/x", // only the path is kept
		"https://shop.example/":                 "",
	} {
		got, ok := mediaPath(raw)
		if got != want || ok != (want != "") {
			t.Errorf("mediaPath(%q) = %q %v, want %q", raw, got, ok, want)
		}
	}
}
