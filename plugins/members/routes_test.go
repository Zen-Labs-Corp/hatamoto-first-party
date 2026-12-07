package main

import (
	"encoding/hex"
	"net/http"
	"regexp"
	"testing"

	"hatamoto.dev/sdk"
)

func TestUnknownRouteIs404(t *testing.T) {
	h := newFakeHost(t)
	res, err := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/nope"})
	if err != nil || res.Status != http.StatusNotFound {
		t.Fatalf("status %d err %v", res.Status, err)
	}
	if len(h.calls) != 0 {
		t.Fatalf("host calls %v", h.calls)
	}
}

func TestServeNeverReturnsError(t *testing.T) {
	newFakeHost(t)
	for _, p := range []string{"", "/", "/admin/members/{id}/nope", "/verify/extra"} {
		res, err := serve(sdk.HTTPRequest{Method: "POST", Pattern: p})
		if err != nil || res.Status != http.StatusNotFound {
			t.Errorf("pattern %q: status %d err %v", p, res.Status, err)
		}
	}
}

func TestTokenHelpers(t *testing.T) {
	tok := newToken()
	if !regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`).MatchString(tok) {
		t.Fatalf("token %q", tok)
	}
	if newToken() == tok {
		t.Fatal("tokens repeat")
	}
	h := hashToken(tok)
	if _, err := hex.DecodeString(h); err != nil || len(h) != 64 {
		t.Fatalf("hash %q", h)
	}
	if !ctEq("a", "a") || ctEq("a", "b") || ctEq("a", "ab") {
		t.Fatal("ctEq")
	}
}

func TestSettingsDefaults(t *testing.T) {
	h := newFakeHost(t)
	s, err := loadSettings()
	if err != nil || !s.doubleOptIn() || s.retention() != 24 {
		t.Fatalf("defaults: %+v %v", s, err)
	}
	h.settings = `{"double_opt_in":false,"retention_months":6}`
	s, _ = loadSettings()
	if s.doubleOptIn() || s.retention() != 6 {
		t.Fatalf("set: %+v", s)
	}
	for in, want := range map[int]int{-3: 24, 0: 24, 1: 1, 24: 24, 99: 24} {
		if got := (settings{RetentionMonths: in}).retention(); got != want {
			t.Errorf("retention(%d) = %d, want %d", in, got, want)
		}
	}
}
