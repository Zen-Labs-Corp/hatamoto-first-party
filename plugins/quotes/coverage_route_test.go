package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// coverageRequest posts body as a guest and returns the status and
// "Location|Cache-Control".
func coverageRequest(body string) (status int, loc string) {
	r := routeRequest("POST", coveragePath, nil)
	r.Body, r.Headers = body, map[string]string{"content-type": "application/x-www-form-urlencoded"}
	res, _ := serve(r)
	return res.Status, res.Headers["Location"] + "|" + res.Headers["Cache-Control"]
}

func TestServeCoverage(t *testing.T) {
	h := newFakeHost(t)
	for body, want := range map[string]string{
		"postcode=kf3+2pl": "/coverage?postcode=KF3%202PL",
		"postcode=++":      "/coverage",
		"":                 "/coverage",
		"postcode=%3Cx%3E": "/coverage?postcode=X",
	} {
		status, loc := coverageRequest(body)
		if status != http.StatusSeeOther || loc != want+"|no-store" {
			t.Errorf("%q: %d %q, want %q", body, status, loc, want)
		}
	}
	_, loc := coverageRequest("postcode=" + url.QueryEscape(strings.Repeat("a", 60)))
	got, _, _ := strings.Cut(strings.TrimPrefix(loc, "/coverage?postcode="), "|")
	if len(got) == 0 || len(got) > maxPostcodeBytes {
		t.Errorf("long input kept as %q", got)
	}
	r := routeRequest("POST", coveragePath, nil)
	if resp, _ := serve(r); resp.Status != http.StatusBadRequest {
		t.Errorf("JSON post answered %d, want 400", resp.Status)
	}
	if len(h.dbCalls()) != 0 || len(h.other) != 0 || len(h.logs) != 0 {
		t.Errorf("host calls: db %d other %v logs %v", len(h.dbCalls()), h.other, h.logs)
	}
}
