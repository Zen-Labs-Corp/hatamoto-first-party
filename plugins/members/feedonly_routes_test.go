package main

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func gatedRequest(key string) sdk.HTTPRequest {
	method, pattern, _ := strings.Cut(key, " ")
	return sdk.HTTPRequest{
		Method: method, Pattern: pattern,
		Cookies: map[string]string{sessionCookie: "x", sentCookie: "y", "ref": "z"},
	}
}

func TestFeedOnlyRoutesAnswer404(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"sign_in_enabled":false}`
	for key := range signInRoutes {
		res, err := serve(gatedRequest(key))
		if err != nil || res.Status != http.StatusNotFound || len(res.SetCookies) != 0 {
			t.Errorf("%s: status %d cookies %v err %v", key, res.Status, res.SetCookies, err)
		}
	}
}

func TestFeedOnlyGateOpenWhenOn(t *testing.T) {
	h := newFakeHost(t)
	for _, settings := range []string{`{}`, `{"sign_in_enabled":true}`} {
		h.settings = settings
		for key := range signInRoutes {
			if _, gated := signInGate(gatedRequest(key)); gated {
				t.Errorf("%s gated with %s", key, settings)
			}
		}
	}
}

// A settings read error on a gated route fails open: no 503 from the gate.
func TestFeedOnlyGateSettingsErrorFailsOpen(t *testing.T) {
	h := newFakeHost(t)
	h.hostErr[sdk.FnSettingsGet] = errors.New("down")
	for key := range signInRoutes {
		if res, gated := signInGate(gatedRequest(key)); gated {
			t.Errorf("%s gated on a settings error: status %d", key, res.Status)
		}
	}
	if res := post("/signin", url.Values{"email": {"bob@example.com"}}, nil); res.Body == unavailable().Body {
		t.Fatalf("POST /signin answered the gate's 503: %q", res.Body)
	}
}

func TestFeedOnlyFeedAndOpenRoutesStayOpen(t *testing.T) {
	h, _ := builtFeed(t)
	h.settings = `{"sign_in_enabled":false}`
	res, err := serve(feedRequest(nil))
	if err != nil || res.Status != http.StatusOK || !strings.Contains(res.Body, "<item>") || len(res.SetCookies) != 0 {
		t.Fatalf("feed status %d cookies %v err %v", res.Status, res.SetCookies, err)
	}
	for _, key := range []string{"POST /hooks/stripe", "GET /unsubscribe", "GET /admin/me", "GET /o/{token}", "GET /c/{token}"} {
		if _, gated := signInGate(gatedRequest(key)); gated {
			t.Errorf("%s gated", key)
		}
	}
	calls := len(h.calls)
	signInGate(gatedRequest("GET /podcast.xml"))
	if len(h.calls) != calls {
		t.Error("settings read for an ungated route")
	}
}
