package main

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// TestNewsletterRoutesCoverManifest: every route of plugin.json is answered,
// by the scaffold dispatcher or by newsletterRoute, and the newsletter answers
// HEAD wherever it answers GET.
func TestNewsletterRoutesCoverManifest(t *testing.T) {
	// The handlers run against a host that refuses every call.
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(string, any, any) error { return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "refused"} }
	src, err := os.ReadFile("routes.go")
	if err != nil {
		t.Fatal(err)
	}
	scaffold := map[string]bool{}
	for _, line := range strings.Split(string(src), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "case ") {
			for _, m := range regexp.MustCompile(`"([A-Z]+ /[^"]*)"`).FindAllStringSubmatch(line, -1) {
				scaffold[m[1]] = true
			}
		}
	}
	nl := 0
	for _, r := range loadManifest(t).Routes {
		methods := []string{r.Method}
		if _, ok := newsletterRoute(sdk.HTTPRequest{Method: "GET", Pattern: r.Path}); ok && r.Method == "GET" {
			methods = append(methods, "HEAD") // the newsletter answers HEAD where it answers GET
		}
		for _, method := range methods {
			_, ok := newsletterRoute(sdk.HTTPRequest{Method: method, Pattern: r.Path, User: nil})
			if _, imported := importRoute(sdk.HTTPRequest{Method: method, Pattern: r.Path}); imported {
				if ok || scaffold[method+" "+r.Path] {
					t.Errorf("%s %s is answered twice", method, r.Path)
				}
				continue
			}
			if _, course := coursesRoute(sdk.HTTPRequest{Method: method, Pattern: r.Path}); course {
				if ok || scaffold[method+" "+r.Path] {
					t.Errorf("%s %s is answered twice", method, r.Path)
				}
				continue
			}
			switch {
			case ok && scaffold[method+" "+r.Path]:
				t.Errorf("%s %s is answered twice", method, r.Path)
			case ok:
				nl++
			case !scaffold[method+" "+r.Path]:
				t.Errorf("%s %s has no handler", method, r.Path)
			}
		}
	}
	if nl == 0 {
		t.Error("no newsletter route found")
	}
	for _, p := range []string{"/nope", "/admin/emails/extra", "/signup"} {
		if _, ok := newsletterRoute(sdk.HTTPRequest{Method: "POST", Pattern: p}); ok {
			t.Errorf("POST %s taken by the newsletter", p)
		}
	}
}

// TestNewsletterRoutesDispatch: serve reaches the newsletter handlers.
func TestNewsletterRoutesDispatch(t *testing.T) {
	h := newFakeHost(t)
	res, err := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/emails"})
	if err != nil || res.Status != 403 {
		t.Fatalf("no user: %d %v", res.Status, err)
	}
	res, _ = serve(sdk.HTTPRequest{Method: "GET", Pattern: "/o/{token}", PathValues: map[string]string{"token": "junk"}})
	if res.Status != 200 || res.Headers["Content-Type"] != "image/gif" || len(h.dbCalls()) != 0 {
		t.Errorf("open: %d %v, %d db calls", res.Status, res.Headers, len(h.dbCalls()))
	}
	res, _ = serve(sdk.HTTPRequest{Method: "GET", Pattern: "/c/{token}", PathValues: map[string]string{"token": "junk"}, Query: map[string][]string{"l": {"1"}}})
	if res.Status != 404 {
		t.Errorf("click: %d", res.Status)
	}
}
