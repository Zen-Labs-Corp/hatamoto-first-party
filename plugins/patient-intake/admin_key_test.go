package main

import (
	"hatamoto.dev/sdk"
	"net/http"
	"strings"
	"testing"
)

func TestKeyRoutesRefuseEditorAndAnonymous(t *testing.T) {
	h := newFakeHost(t)
	for name, u := range map[string]*sdk.HTTPUser{"editor": asEditor, "nobody": nil} {
		if code, _ := adminGet(t, "/admin/key", u); code != http.StatusForbidden {
			t.Errorf("GET key as %s = %d, want 403", name, code)
		}
		for _, p := range []string{"/admin/key/rotate", "/admin/key/test"} {
			if code, _ := adminSend(t, http.MethodPost, p, "", u, `{}`); code != http.StatusForbidden {
				t.Errorf("POST %s as %s = %d, want 403", p, name, code)
			}
		}
	}
	if len(h.calls) != 0 {
		t.Error("a refused request reached the database")
	}
}

// linkKeyHost answers the key reads: the stored sealed rows and the rotate result.
func linkKeyHost(t *testing.T, stored string) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "WITH cur AS"):
			return `{"ok":true}`, nil
		case strings.Contains(c.sql, "'prev_at'"):
			return stored, nil
		}
		return `{"v":null}`, nil
	}
	return h
}

func TestKeyGetShowsPrefixOnly(t *testing.T) {
	h := linkKeyHost(t, `{"cur":null,"prev":null,"prev_at":null}`)
	code, body := adminGet(t, "/admin/key", asOwner)
	if code != http.StatusOK || body["state"] != "none" {
		t.Fatalf("GET key = %d %v", code, body)
	}
	for _, c := range h.calls {
		if !strings.HasPrefix(strings.TrimSpace(c.sql), "SELECT") {
			t.Errorf("GET key ran %.30q", c.sql)
		}
	}
	sealed, _ := sealValue(linkKeyContext, vecKey)
	storedKeys := `{"cur":"` + sealed + `","prev":null,"prev_at":null}`
	h.answer = func(c call) (string, error) { return storedKeys, nil }
	code, body = adminGet(t, "/admin/key", asOwner)
	if code != http.StatusOK || body["state"] != "ok" || body["prefix"] != keyPrefix(vecKey) {
		t.Fatalf("GET key = %d %v", code, body)
	}
	if _, has := body["key"]; has {
		t.Error("GET key carries a key field")
	}
}

func TestKeyRotateRepliesWithTheKeyOnce(t *testing.T) {
	h := linkKeyHost(t, `{"cur":null,"prev":null,"prev_at":null}`)
	code, body := adminSend(t, http.MethodPost, "/admin/key/rotate", "", asOwner, `{}`)
	key, _ := body["key"].(string)
	if code != http.StatusOK || !strings.HasPrefix(key, linkKeyPrefix) || body["prefix"] != keyPrefix(key) {
		t.Fatalf("rotate = %d %v", code, body)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "pik1_") {
			t.Errorf("log line carries a key: %q", l)
		}
	}
	if code, _ := adminSend(t, http.MethodPost, "/admin/key/rotate", "", asOwner, `{"x":1}`); code != http.StatusBadRequest {
		t.Errorf("rotate with a body key = %d, want 400", code)
	}
}

func TestKeyTestMessages(t *testing.T) {
	linkKeyHost(t, `{"cur":null,"prev":null,"prev_at":null}`)
	_, body := adminSend(t, http.MethodPost, "/admin/key/test", "", asOwner, `{}`)
	if body["paired"] != false || body["message"] != msgKeyNone {
		t.Errorf("no key: %v", body)
	}
}
