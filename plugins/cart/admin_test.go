package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func adminRequest(method, pattern, role string) sdk.HTTPRequest {
	r := sdk.HTTPRequest{Method: method, Pattern: pattern, Path: pattern}
	if role != "" {
		r.User = &sdk.HTTPUser{ID: "u1", Role: role}
	}
	return r
}

// The table and plugin.json agree on every /admin route: both ways, with the
// owner-only routes being exactly those without roles.
func TestAdminRouteTableMatchesManifest(t *testing.T) {
	m := loadManifest(t, "plugin.json")
	seen := map[string]bool{}
	n := 0
	for _, mr := range m.Routes {
		if !strings.HasPrefix(mr.Path, "/admin/") {
			continue
		}
		n++
		key := mr.Method + " " + mr.Path
		var found *adminRoute
		for i := range adminRoutes {
			if adminRoutes[i].method == mr.Method && adminRoutes[i].pattern == mr.Path {
				found = &adminRoutes[i]
			}
		}
		if found == nil {
			t.Errorf("manifest route %s has no table entry", key)
			continue
		}
		seen[key] = true
		if found.owner != (len(mr.Roles) == 0) {
			t.Errorf("%s: owner = %v, manifest roles = %v", key, found.owner, mr.Roles)
		}
	}
	if n != 40 || len(adminRoutes) != 40 {
		t.Errorf("manifest has %d admin routes, table %d, want 40 both", n, len(adminRoutes))
	}
	for _, rt := range adminRoutes {
		if !seen[rt.method+" "+rt.pattern] {
			t.Errorf("table route %s %s is not in the manifest", rt.method, rt.pattern)
		}
	}
}

func TestAdminAccess(t *testing.T) {
	h := newFakeHost(t) // no answers: a refused request makes no host call
	h.settings = "{}"
	for _, rt := range adminRoutes {
		for _, role := range []string{"", "editor", "viewer"} {
			if role != "" && !rt.owner {
				continue // an editor may use a shared route
			}
			resp, err := serve(adminRequest(rt.method, rt.pattern, role))
			if err != nil || resp.Status != 403 {
				t.Errorf("%s %s as %q = %d %v, want 403", rt.method, rt.pattern, role, resp.Status, err)
			}
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("refused requests made host calls: %v", h.calls)
	}
	// A shared route lets an editor in; an owner passes an owner-only one.
	for _, c := range []struct{ method, pattern, role string }{
		{"GET", "/admin/status", "editor"}, {"GET", "/admin/orders", "editor"}, {"POST", "/admin/zones", "owner"},
	} {
		if resp, _ := serve(adminRequest(c.method, c.pattern, c.role)); resp.Status == 403 {
			t.Errorf("%s %s as %s = 403", c.method, c.pattern, c.role)
		}
	}
	// HEAD counts as GET; an unknown admin path is a JSON 404, never a 303.
	if resp, _ := serve(adminRequest("HEAD", "/admin/status", "editor")); resp.Status != 200 {
		t.Errorf("HEAD status = %d", resp.Status)
	}
	resp, _ := serve(adminRequest("GET", "/admin/nope", "owner"))
	if resp.Status != 404 || !strings.Contains(resp.Headers["Content-Type"], "json") {
		t.Errorf("unknown admin path = %d %v", resp.Status, resp.Headers)
	}
}

// Every route has a real handler: none answers 501 to the owner.
func TestAdminEveryRouteHasAHandler(t *testing.T) {
	h := newFakeHost(t)
	h.settings = "{}"
	callHost = (&fakeMedia{}).wrap(callHost) // the file picker reads the media library
	for _, rt := range adminRoutes {
		r := adminRequest(rt.method, rt.pattern, "owner")
		r.PathValues = map[string]string{"id": "1"}
		if resp, _ := serve(r); resp.Status == 501 {
			t.Errorf("%s %s has no handler", rt.method, rt.pattern)
		}
	}
}

func TestAdminPanicIsJSON500(t *testing.T) {
	old := adminRoutes
	t.Cleanup(func() { adminRoutes = old })
	adminRoutes = []adminRoute{{"GET", "/admin/boom", false, func(sdk.HTTPRequest) sdk.HTTPResponse { panic("x") }}}
	resp, err := serve(adminRequest("GET", "/admin/boom", "owner"))
	if err != nil || resp.Status != 500 || resp.Headers["Location"] != "" {
		t.Errorf("panic = %d %v %v", resp.Status, resp.Headers, err)
	}
}

func TestAdminStatus(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"currency":"EUR","order_prefix":"SH","stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testHook +
		`","owner_email":"owner@example.com","low_stock_threshold":4}`
	resp, err := serve(adminRequest("GET", "/admin/status", "editor"))
	if err != nil || resp.Status != 200 {
		t.Fatalf("status = %d %v", resp.Status, err)
	}
	for _, secret := range []string{testStripeKey, testHook} {
		if strings.Contains(resp.Body, secret) {
			t.Errorf("status body holds a secret: %s", resp.Body)
		}
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(resp.Body), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"ok": true, "role": "editor", "user_id": "u1", "currency": "EUR", "order_prefix": "SH", "test_mode": true, "stripe_ready": true,
		"owner_email_set": true, "low_stock_threshold": float64(4), "low_stock_hour": "08:00", "time_zone": "UTC", "tz_fallback": true,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("status keys = %v", got)
	}

	h.zone = "Europe/Berlin"
	resp, _ = serve(adminRequest("GET", "/admin/status", "owner"))
	if !strings.Contains(resp.Body, `"time_zone":"Europe/Berlin"`) || !strings.Contains(resp.Body, `"tz_fallback":false`) {
		t.Errorf("status with a site zone = %s", resp.Body)
	}

	h.settings = `{}`
	resp, _ = serve(adminRequest("GET", "/admin/status", "owner"))
	if !strings.Contains(resp.Body, `"owner_email_set":false`) || !strings.Contains(resp.Body, `"stripe_ready":false`) {
		t.Errorf("empty shop status = %s", resp.Body)
	}
}

func TestAdminDecodeBodyAndPathID(t *testing.T) {
	var v struct {
		A int `json:"a"`
	}
	for body, want := range map[string]string{
		`{"a":1}`: "", `{"a":1,"b":2}`: "bad request", `{"a":1} {}`: "bad request", `nope`: "bad request",
		`{"a":1}` + strings.Repeat(" ", maxBodyBytes): "bad request",
	} {
		if got := decodeBody(sdk.HTTPRequest{Body: body}, &v); got != want {
			t.Errorf("decodeBody(%.20q) = %q, want %q", body, got, want)
		}
	}
	if decodeBody(sdk.HTTPRequest{BodyB64: "eyJhIjoxfQ=="}, &v) == "" {
		t.Error("a base64 body is refused")
	}
	for id, ok := range map[string]bool{"1": true, "9007199254740992": true, "0": false, "-3": false, "x": false, "9007199254740993": false, "": false} {
		if _, got := pathID(sdk.HTTPRequest{PathValues: map[string]string{"id": id}}); got != ok {
			t.Errorf("pathID(%q) ok = %v, want %v", id, got, ok)
		}
	}
}
