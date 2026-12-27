package main

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const siteSettings = `{"timezone":"Europe/Berlin","booking_opens_days":14,"studio_name":"Studio","terms_version":2,"signin_mode":"site"}`

// siteRig is the page rig with the site sign-in on and an access provider.
func siteRig(t *testing.T, visitorAnswer func() (string, error)) (*pageRig, *bookHost) {
	t.Helper()
	r := newPageRig(t, false)
	bh := withBookHost(t)
	bh.visitor = visitorAnswer
	r.settings = siteSettings
	base := r.answer
	r.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "access_subject = $1::text") {
			if c.args[1] == "" && c.args[0] != "sub-1" {
				return "null", nil
			}
			return `{"id":5,"email":"a@example.test","name":"Lea"}`, nil
		}
		return base(c)
	}
	return r, bh
}

func siteKey(t *testing.T) []byte {
	t.Helper()
	key, err := signingKey()
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestSiteModePages(t *testing.T) {
	book := map[string]string{"session": "9"}

	t.Run("signed out", func(t *testing.T) {
		r, bh := siteRig(t, nil) // no grant or provider: public
		c, _ := r.render(t, "/book", book)
		if c["screen"] != "signin_site" || c["href"] != "/signin?from=%2Fbook%3Fsession%3D9" || c["link"] != "Sign in to book" {
			t.Errorf("/book = %+v", c)
		}
		if _, has := c["ft"]; has {
			t.Errorf("site mode prints the own sign-in form: %+v", c)
		}
		full := r
		full.view["spaces_left"] = 0
		if c, _ := full.render(t, "/book", book); c["href"] != "/signin?from=%2Fbook%3Fsession%3D9%26step%3Dwaitlist" {
			t.Errorf("full class href = %v", c["href"])
		}
		if c, _ := r.render(t, "/account", nil); c["screen"] != "signin_site" || c["href"] != "/signin?from=%2Faccount" {
			t.Errorf("/account = %+v", c)
		}
		if bh.visits.Load() == 0 {
			t.Error("site mode never asked the provider")
		}
	})

	t.Run("signin page untouched", func(t *testing.T) {
		r, bh := siteRig(t, member("sub-1", "a@example.test", "members"))
		in := sdk.PageContext{Path: "/signin", Query: map[string]string{"next": "/account"}}
		out, err := pageFilter(in)
		if err != nil || len(out.Blocks) != 0 || len(out.SetCookies) != 0 {
			t.Errorf("/signin changed: %+v %v", out, err)
		}
		if bh.visits.Load() != 0 || len(r.calls) != 0 {
			t.Errorf("/signin made %d visitor and %d database calls", bh.visits.Load(), len(r.calls))
		}
	})

	t.Run("signed in", func(t *testing.T) {
		r, _ := siteRig(t, member("sub-1", "a@example.test", "members", "gold"))
		c, out := r.render(t, "/book", book)
		key := siteKey(t)
		if c["screen"] != "confirm" || c["csrf"] != csrfFor(key, "site:"+mac(key, "sub-1")) {
			t.Errorf("/book = %+v", c)
		}
		if len(out.SetCookies) != 0 {
			t.Errorf("site mode set cookies: %+v", out.SetCookies)
		}
		r.account = `{}`
		if c, _ := r.render(t, "/account", nil); c["screen"] != "account" || c["site"] != true || c["name"] != "Lea" {
			t.Errorf("/account = %+v", c)
		}
	})

	t.Run("provider failure is public", func(t *testing.T) {
		for name, ans := range map[string]func() (string, error){
			"error":   func() (string, error) { return "", errors.New("boom") },
			"timeout": func() (string, error) { return "", &sdk.HostError{Code: sdk.ErrTimeout, Message: "timeout"} },
			"garbage": answer(`{"level":`),
		} {
			r, _ := siteRig(t, ans)
			if c, _ := r.render(t, "/book", book); c["screen"] != "signin_site" {
				t.Errorf("%s: /book = %+v", name, c)
			}
		}
	})

	t.Run("no verified email, no customer", func(t *testing.T) {
		r, _ := siteRig(t, member("sub-9", "", "members"))
		if c, _ := r.render(t, "/book", book); c["screen"] != "signin_site" {
			t.Errorf("/book = %+v", c)
		}
	})
}

// TestOwnModeNeverAsksTheProvider: with signin_mode own the visitor is never read.
func TestOwnModeNeverAsksTheProvider(t *testing.T) {
	for _, in := range []bool{false, true} {
		r := newPageRig(t, in)
		bh := withBookHost(t)
		bh.visitor = member("sub-1", "a@example.test", "members")
		r.account = `{}`
		for _, path := range []string{"/book", "/account", "/signin"} {
			r.render2(t, path)
		}
		if _, err := serve(publicReq("POST", "/book", nil, url.Values{"session": {"9"}}, r.cookies)); err != nil {
			t.Fatal(err)
		}
		if n := bh.visits.Load(); n != 0 {
			t.Errorf("signed in %v: %d access.visitor calls in own mode", in, n)
		}
	}
}

// render2 runs the filter on a path; /signin puts a block too in own mode.
func (r *pageRig) render2(t *testing.T, path string) {
	t.Helper()
	if _, err := pageFilter(sdk.PageContext{Path: path, Query: map[string]string{"session": "9"}, Cookies: r.cookies}); err != nil {
		t.Fatal(err)
	}
}

// TestSiteModeOwnRoutes404: the four routes of the own sign-in answer 404.
func TestSiteModeOwnRoutes404(t *testing.T) {
	siteRig(t, member("sub-1", "a@example.test", "members"))
	form := url.Values{"email": {"a@example.test"}, "ft": {"x"}, "csrf": {"x"}, "t": {strings.Repeat("a", 40)}}
	for _, c := range []struct{ method, pattern string }{
		{"POST", "/signin"}, {"GET", "/s/{token}"}, {"POST", "/verify"}, {"POST", "/signout"},
	} {
		req := publicReq(c.method, c.pattern, map[string]string{"token": strings.Repeat("a", 43)}, form, map[string]string{"s": strings.Repeat("c", tokenLen)})
		res, err := serve(req)
		if err != nil || res.Status != http.StatusNotFound || res.Body != "not found" {
			t.Errorf("%s %s = %d %q %v", c.method, c.pattern, res.Status, res.Body, err)
		}
	}
}

// TestSiteModeRoutesPrivate (ISC-8): an answer built from a site identity is
// private and never stored; signed-out visitors go to the provider's page.
func TestSiteModeRoutesPrivate(t *testing.T) {
	key := func() string { k := siteKey(t); return csrfFor(k, "site:"+mac(k, "sub-1")) }

	siteRig(t, nil)
	for _, c := range []struct {
		method, pattern, from string
	}{
		{"GET", "/account/data", "%2Faccount"},
		{"GET", "/portal", "%2Faccount"},
		{"POST", "/account/delete", "%2Faccount"},
		{"POST", "/book", ""},
		{"POST", "/waitlist/join", ""},
	} {
		res, err := serve(publicReq(c.method, c.pattern, nil, url.Values{"session": {"9"}, "csrf": {"x"}}, nil))
		if err != nil {
			t.Fatal(err)
		}
		if res.Status != http.StatusSeeOther || !strings.HasPrefix(res.Headers["Location"], "/signin") || strings.Contains(res.Headers["Location"], "next=") {
			t.Errorf("%s %s: %d %q", c.method, c.pattern, res.Status, res.Headers["Location"])
		}
		if c.from != "" && res.Headers["Location"] != "/signin?from="+c.from {
			t.Errorf("%s %s location = %q", c.method, c.pattern, res.Headers["Location"])
		}
		if res.Headers["Cache-Control"] != "private, no-store" {
			t.Errorf("%s %s Cache-Control = %q", c.method, c.pattern, res.Headers["Cache-Control"])
		}
	}

	// signed in: a wrong csrf is a private 403, the right one passes
	siteRig(t, member("sub-1", "a@example.test", "members"))
	res, _ := serve(publicReq("POST", "/account/delete", nil, url.Values{"csrf": {"wrong"}}, nil))
	if res.Status != http.StatusForbidden || res.Headers["Cache-Control"] != "private, no-store" {
		t.Errorf("wrong csrf: %d %v", res.Status, res.Headers)
	}
	_, sess, _, refused := customerForm(publicReq("POST", "/account/delete", nil, url.Values{"csrf": {key()}}, nil), "/account")
	if refused != nil || sess == nil || sess.CustomerID != 5 {
		t.Errorf("right csrf: %+v %+v", sess, refused)
	}
}

// TestSiteModeFlagResets: an own-mode answer after a site-mode one is not private.
func TestSiteModeFlagResets(t *testing.T) {
	r, _ := siteRig(t, nil)
	if res, _ := serve(publicReq("GET", "/account/data", nil, nil, nil)); res.Headers["Cache-Control"] != "private, no-store" {
		t.Fatalf("site answer: %v", res.Headers)
	}
	r.settings = `{}`
	res, _ := serve(publicReq("GET", "/account/data", nil, nil, nil))
	if res.Headers["Location"] != "/signin?next=%2Faccount" || res.Headers["Cache-Control"] == "private, no-store" {
		t.Errorf("own answer: %v", res.Headers)
	}
}

// TestPagePathsDeclared (ISC-8): the pages that carry a site identity are page
// paths, which core never caches and marks private.
func TestPagePathsDeclared(t *testing.T) {
	m := loadManifest(t)
	for _, p := range []string{"/book", "/account", "/signin", "/pricing"} {
		found := false
		for _, d := range m.PagePaths {
			found = found || d == p
		}
		if !found {
			t.Errorf("%s is not a declared page path", p)
		}
	}
}
