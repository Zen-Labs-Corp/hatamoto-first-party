package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func TestServeAdminAccess(t *testing.T) {
	h := newFakeHost(t)
	owner := &sdk.HTTPUser{Role: "owner"}
	for _, tc := range []struct {
		name string
		user *sdk.HTTPUser
		want int
		body string
	}{
		{"unknown pattern", owner, http.StatusNotFound, "not found"},
		{"no user", nil, http.StatusForbidden, `{"error":"not allowed","ok":false}`},
		{"viewer", &sdk.HTTPUser{Role: "viewer"}, http.StatusForbidden, `{"error":"not allowed","ok":false}`},
	} {
		res, err := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/nothing", User: tc.user})
		if err != nil || res.Status != tc.want || res.Body != tc.body {
			t.Errorf("%s: got %d %q %v", tc.name, res.Status, res.Body, err)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("host calls: %v", h.calls)
	}
}

func TestDecodeBody(t *testing.T) {
	type row struct {
		A int `json:"a"`
	}
	for _, tc := range []struct {
		name string
		r    sdk.HTTPRequest
		ok   bool
	}{
		{"plain", sdk.HTTPRequest{Body: `{"a":1}`}, true},
		{"unknown key", sdk.HTTPRequest{Body: `{"a":1,"b":2}`}, false},
		{"trailing data", sdk.HTTPRequest{Body: `{"a":1} {}`}, false},
		{"binary body", sdk.HTTPRequest{Body: `{"a":1}`, BodyB64: "e30="}, false},
		{"too big", sdk.HTTPRequest{Body: `{"a":1}` + strings.Repeat(" ", maxBodyBytes)}, false},
		{"empty", sdk.HTTPRequest{}, false},
	} {
		var v row
		if got := decodeBody(tc.r, &v); got != tc.ok {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.ok)
		}
	}
}

func TestPathID(t *testing.T) {
	for id, ok := range map[string]bool{
		"1": true, "9007199254740992": true,
		"0": false, "-1": false, "x": false, "": false, "9007199254740993": false,
	} {
		_, got := pathID(sdk.HTTPRequest{PathValues: map[string]string{"id": id}})
		if got != ok {
			t.Errorf("pathID(%q) = %v, want %v", id, got, ok)
		}
	}
}

// TestCronsFailSoft: a host that fails every call never fails a cron run, and
// the log holds the error code only.
func TestCronsFailSoft(t *testing.T) {
	h := newFakeHost(t)
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnLog {
			m, _ := args.(map[string]any)
			h.logs = append(h.logs, m["message"].(string))
			return nil
		}
		return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret detail"}
	}
	for _, name := range []string{"maintain", "mail"} {
		if _, err := guest.Handle(guest.CronExport(name), []byte(`{"name":"`+name+`"}`)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, l := range h.logs {
		if strings.Contains(l, "secret") {
			t.Errorf("log line holds error text: %q", l)
		}
	}
}

// TestPublicBeforeAdmin: a public route answers anonymous requests (never the
// admin 403), an unserved public pattern is a plain 404, admin is unchanged.
func TestPublicBeforeAdmin(t *testing.T) {
	newFakeHost(t)
	publicRoute("GET /test-public", func(sdk.HTTPRequest) sdk.HTTPResponse { return plain(http.StatusOK, "hello") })
	t.Cleanup(func() { delete(publicRoutes, "GET /test-public") })
	for _, method := range []string{"GET", "HEAD"} {
		res, err := serve(sdk.HTTPRequest{Method: method, Pattern: "/test-public"})
		if err != nil || res.Status != http.StatusOK || res.Body != "hello" {
			t.Errorf("%s public: got %d %q %v", method, res.Status, res.Body, err)
		}
	}
	res, _ := serve(sdk.HTTPRequest{Method: "POST", Pattern: "/test-public"})
	if res.Status != http.StatusNotFound || res.Body != "not found" {
		t.Errorf("unserved public pattern: got %d %q", res.Status, res.Body)
	}
	res, _ = serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/nothing"})
	if res.Status != http.StatusForbidden {
		t.Errorf("admin without user: got %d", res.Status)
	}
}
