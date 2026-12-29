package main

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const certRow = `{"code":"7KQ29MXD","name":"Ada Lovelace","title":"Basics","lessons":12,"minutes":220,"issued_at":"2026-03-02T10:00:00Z"}`

// certSite is a site with courses on whose lookup answers cell for the code
// 7KQ29MXD and null for any other.
func certSite(t *testing.T, cell string) *fakeHost {
	t.Helper()
	h, _ := site(t)
	h.settings = `{"courses_enabled":"on","sender_name":"The School"}`
	before := 0
	for _, c := range h.calls {
		if c.fn == sdk.FnSiteInfo {
			before++
		}
	}
	h.db[sqlCertByCode] = func(a []any) (string, int64, error) {
		if a[0] == "7KQ29MXD" {
			return cell, 0, nil
		}
		return "null", 0, nil
	}
	return h
}

func certGet(c string, extra ...string) sdk.HTTPResponse {
	q := map[string][]string{}
	if c != "" {
		q["c"] = []string{c}
	}
	for i := 0; i+1 < len(extra); i += 2 {
		q[extra[i]] = []string{extra[i+1]}
	}
	return do(sdk.HTTPRequest{Method: "GET", Pattern: "/verify", Query: q})
}

func TestCertificatePageFound(t *testing.T) {
	certSite(t, certRow)
	for _, c := range []string{"7KQ2-9MXD", "7kq2-9mxd", "7KQ29MXD", " 7kq2 9mxd "} {
		res := certGet(c)
		if res.Status != 200 {
			t.Fatalf("%q: %d", c, res.Status)
		}
		for _, want := range []string{"Ada Lovelace", "Basics", "The School", "12 lessons · 3 h 40 min · 2 March 2026",
			"https://site.example.com/p/members/verify?c=7KQ2-9MXD", `content="noindex"`} {
			if !strings.Contains(res.Body, want) {
				t.Errorf("%q: missing %q", c, want)
			}
		}
		if res.Headers["Cache-Control"] != "no-store, private" || strings.Contains(res.Body, "You finished it") {
			t.Errorf("%q: headers %v", c, res.Headers)
		}
	}
	res := certGet("7KQ2-9MXD", "new", "1")
	if !strings.Contains(res.Body, "Course complete") || !strings.Contains(res.Body, "You finished it, Ada Lovelace.") {
		t.Errorf("new page: %s", res.Body)
	}
	if strings.Contains(res.Body, "<script") {
		t.Error("script in page")
	}
}

func TestCertificatePageEmptyNameAndNoSenderName(t *testing.T) {
	h := certSite(t, `{"code":"7KQ29MXD","name":"","title":"Basics","lessons":1,"minutes":0,"issued_at":"2026-03-02T10:00:00Z"}`)
	h.settings = `{"courses_enabled":"on"}`
	res := certGet("7KQ29MXD")
	for _, want := range []string{"this student", "site.example.com certifies", "1 lesson · 2 March 2026"} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("missing %q in %s", want, res.Body)
		}
	}
}

func TestCertificatePageNotFound(t *testing.T) {
	h := certSite(t, certRow)
	for _, c := range []string{" ", "ZZZZ-ZZZZ", "7KQ2-9MX", "7KQ2-9MX0", "<script>"} {
		res := certGet(c)
		if res.Status != 404 || !strings.Contains(res.Body, "No certificate has this code.") {
			t.Errorf("%q: %d", c, res.Status)
		}
		if strings.Contains(res.Body, "script") {
			t.Errorf("%q: echoed", c)
		}
	}
	// Courses off.
	h.settings = `{"courses_enabled":"off"}`
	if res := certGet("7KQ2-9MXD"); res.Status != 404 {
		t.Errorf("off: %d", res.Status)
	}
	// HEAD is the same route.
	h.settings = `{"courses_enabled":"on"}`
	if res := do(sdk.HTTPRequest{Method: "HEAD", Pattern: "/verify", Query: map[string][]string{"c": {"7KQ2-9MXD"}}}); res.Status != 200 {
		t.Errorf("head: %d", res.Status)
	}
}

func TestCertificatePageEscapesName(t *testing.T) {
	certSite(t, `{"code":"7KQ29MXD","name":"<script>alert(1)</script>","title":"A & B","lessons":2,"minutes":0,"issued_at":"2026-03-02T10:00:00Z"}`)
	res := certGet("7KQ29MXD")
	if res.Status != 200 || strings.Contains(res.Body, "<script>") || !strings.Contains(res.Body, "&lt;script&gt;") {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
}

func TestCertificatePageLookupError(t *testing.T) {
	h := certSite(t, certRow)
	h.db[sqlCertByCode] = func([]any) (string, int64, error) { return "", 0, errors.New("down") }
	if res := certGet("7KQ29MXD"); res.Status != 503 {
		t.Fatalf("%d", res.Status)
	}
	assertNoSecrets(t, h.logs, "7KQ29MXD", "7KQ2-9MXD")
}

func TestCertificatePageShareLink(t *testing.T) {
	certSite(t, certRow)
	res := certGet("7KQ29MXD")
	want := `href="mailto:?subject=Basics&amp;body=https%3a%2f%2fsite.example.com%2fp%2fmembers%2fverify%3fc%3d7KQ2-9MXD"`
	if !strings.Contains(res.Body, want) {
		t.Fatalf("share link: %s", res.Body)
	}
}

func TestVerifyGetRoutesCertificateOnlyWithoutToken(t *testing.T) {
	certSite(t, certRow)
	get := func(q map[string][]string) sdk.HTTPResponse {
		return do(sdk.HTTPRequest{Method: "GET", Pattern: "/verify", Query: q})
	}
	if res := get(map[string][]string{"c": {"7KQ2-9MXD"}}); res.Status != 200 || !strings.Contains(res.Body, "Ada Lovelace") {
		t.Fatalf("certificate: %d", res.Status)
	}
	// A sign-in link keeps its meaning, also when it carries a c parameter.
	tok := newToken()
	if res := get(map[string][]string{"t": {tok}, "c": {"7KQ2-9MXD"}}); res.Status != 303 || !strings.HasPrefix(loc(res), "/signin?t=") {
		t.Fatalf("token link: %d %q", res.Status, loc(res))
	}
	if res := get(nil); res.Status != 303 || loc(res) != linkErrPath {
		t.Fatalf("bare: %d %q", res.Status, loc(res))
	}
}

func TestCertificateIssuerIsTheSiteName(t *testing.T) {
	h := certSite(t, certRow)
	h.settings = `{"courses_enabled":"on"}`
	h.siteInfo = `{"title":"Northlight\nSchool"}`
	if res := certGet("7KQ29MXD"); !strings.Contains(res.Body, "Northlight School certifies") {
		t.Errorf("site name missing: %s", res.Body)
	}
	// The owner's sender name wins.
	h.settings = `{"courses_enabled":"on","sender_name":"The School"}`
	before := 0
	for _, c := range h.calls {
		if c.fn == sdk.FnSiteInfo {
			before++
		}
	}
	if res := certGet("7KQ29MXD"); !strings.Contains(res.Body, "The School certifies") || strings.Contains(res.Body, "Northlight") {
		t.Errorf("sender name not first: %s", res.Body)
	}
	after := 0
	for _, c := range h.calls {
		if c.fn == sdk.FnSiteInfo {
			after++
		}
	}
	if after != before {
		t.Errorf("site.info called %d times with a sender name", after-before)
	}
}

func TestCertificateIssuerFallsBackToHostWhenSiteInfoDenied(t *testing.T) {
	h := certSite(t, certRow)
	h.settings = `{"courses_enabled":"on"}`
	h.hostErr[sdk.FnSiteInfo] = &sdk.HostError{Code: "phase_denied"}
	if res := certGet("7KQ29MXD"); res.Status != 200 || !strings.Contains(res.Body, "site.example.com certifies") {
		t.Errorf("%d %s", res.Status, res.Body)
	}
}

func TestCertIssuer(t *testing.T) {
	for _, c := range []struct{ sender, title, base, want string }{
		{"The School", "Site", "https://a.example", "The School"},
		{"", " Site\nName ", "https://a.example", "Site Name"},
		{"", "", "https://a.example", "a.example"},
		{"", "", "", "This site"},
	} {
		if got := certIssuer(settings{SenderName: c.sender}, func() string { return c.title }, c.base); got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}

// TestCertificatePageRevoked: a certificate whose order was refunded or
// withdrawn is not shown as valid; the check page says it was withdrawn.
func TestCertificatePageRevoked(t *testing.T) {
	certSite(t, strings.Replace(certRow, `"issued_at"`, `"revoked_at":"2026-03-05T10:00:00Z","issued_at"`, 1))
	res := certGet("7KQ2-9MXD")
	if res.Status != 410 || !strings.Contains(res.Body, "no longer valid") || strings.Contains(res.Body, "certifies that") || strings.Contains(res.Body, "Ada Lovelace") {
		t.Errorf("%d %s", res.Status, res.Body)
	}
}
