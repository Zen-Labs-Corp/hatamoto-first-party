package main

import (
	"hatamoto.dev/sdk"
	"net/http"
	"strings"
	"testing"
)

// TestPGKeyTestPairing: the A6 journey, from "Not paired yet" to "Working".
func TestPGKeyTestPairing(t *testing.T) {
	e := openPG(t)
	seedLiveForm(t, e, "new-visit", true)
	test := func() map[string]any {
		t.Helper()
		code, body := adminSend(t, http.MethodPost, "/admin/key/test", "", asOwner, `{}`)
		if code != http.StatusOK {
			t.Fatalf("key/test = %d %v", code, body)
		}
		return body
	}
	if b := test(); b["paired"] != false || b["message"] != msgKeyNone {
		t.Fatalf("before a key: %v", b)
	}
	code, rot := adminSend(t, http.MethodPost, "/admin/key/rotate", "", asOwner, `{}`)
	key, _ := rot["key"].(string)
	if code != http.StatusOK || key == "" {
		t.Fatalf("rotate = %d %v", code, rot)
	}
	if b := test(); b["paired"] != false || b["message"] != msgNotPaired {
		t.Fatalf("not paired: %v", b)
	}
	markLinkOpened("new-visit")
	if b := test(); b["paired"] != true || !strings.Contains(b["message"].(string), "Intake form") {
		t.Fatalf("paired: %v", b)
	}
	if _, rot = adminSend(t, http.MethodPost, "/admin/key/rotate", "", asOwner, `{}`); rot["key"] == key {
		t.Fatal("rotate gave the same key")
	}
	if b := test(); b["paired"] != false {
		t.Fatalf("after another rotate: %v", b)
	}
	_, got := adminGet(t, "/admin/key", asOwner)
	if _, has := got["key"]; has || got["state"] != "ok" {
		t.Errorf("GET key = %v", got)
	}
}

// TestPGKeyUnreadable: a changed server secret asks for a new key.
func TestPGKeyUnreadable(t *testing.T) {
	e := openPG(t)
	adminSend(t, http.MethodPost, "/admin/key/rotate", "", asOwner, `{}`)
	e.seal.mu.Lock()
	e.seal.openErr = errOpenFake
	e.seal.mu.Unlock()
	_, body := adminSend(t, http.MethodPost, "/admin/key/test", "", asOwner, `{}`)
	if body["message"] != msgKeyUnreadable {
		t.Errorf("unreadable: %v", body)
	}
}

var errOpenFake = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "changed"}
