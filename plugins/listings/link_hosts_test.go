package main

import (
	"encoding/json"
	"errors"
	"testing"

	"hatamoto.dev/sdk"
)

func TestLinkHostOf(t *testing.T) {
	for in, want := range map[string]string{
		"https://jobs.example/apply?x=1": "jobs.example",
		"https://jobs.example":           "jobs.example",
		"https://a.b.example/p#f":        "a.b.example",
		"http://jobs.example/a":          "",
		"https://Jobs.example/a":         "",
		"":                               "",
	} {
		if got := linkHostOf(map[string]any{"apply_url": in}); got != want {
			t.Errorf("linkHostOf(%q) = %q, want %q", in, got, want)
		}
	}
	if linkHostOf(nil) != "" || linkHostOf(map[string]any{"body": "https://x.example"}) != "" {
		t.Error("a missing link field must give no host")
	}
}

func TestKnownLinkHost(t *testing.T) {
	h := newFakeHost(t)
	s := settings{SiteHost: "shop.example"}
	if !knownLinkHost("shop.example", s) || !knownLinkHost("Shop.Example", s) {
		t.Error("the site's own host is known")
	}
	if len(h.kvCalls) != 0 {
		t.Error("the site host must not read kv")
	}
	if knownLinkHost("jobs.example", s) {
		t.Error("an unseen host is unknown")
	}
	h.kv["link_host:jobs.example"] = json.RawMessage(`"2026-12-01"`)
	if !knownLinkHost("jobs.example", s) {
		t.Error("a recorded host is known")
	}
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnKVGet {
			return errors.New("kv down")
		}
		return orig(fn, args, out)
	}
	if knownLinkHost("jobs.example", s) {
		t.Error("a kv error must count as unknown")
	}
}

func TestNoteLinkHost(t *testing.T) {
	newFakeHost(t)
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	var key string
	var ttl int
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnKVSet {
			a, _ := args.(map[string]any)
			key, _ = a["key"].(string)
			ttl, _ = a["ttl_seconds"].(int)
			return nil
		}
		return orig(fn, args, out)
	}
	noteLinkHost(entityDTO{ID: "e1", Attributes: map[string]any{"apply_url": "https://jobs.example/a"}})
	if key != "link_host:jobs.example" || ttl != 34560000 {
		t.Errorf("kv set %q ttl %d", key, ttl)
	}
	key = ""
	noteLinkHost(entityDTO{ID: "e2", Attributes: map[string]any{"body": "x"}})
	if key != "" {
		t.Error("an entry without a link host writes nothing")
	}
}

func TestPostCanQueueNewLinkHost(t *testing.T) {
	clean := map[string]any{"body": "<p>Hello</p>", "apply_url": "https://jobs.example/a"}
	if !postCanQueue("create", suggestSchema, "Designer", "link", clean) {
		t.Error("a clean post held for a link, a new host, can queue")
	}
	if postCanQueue("create", suggestSchema, "Designer", "link", map[string]any{"body": "<img src=x>"}) {
		t.Error("image content must not queue")
	}
	if postCanQueue("create", suggestSchema, "Designer", "link", map[string]any{"apply_url": "http://jobs.example/a"}) {
		t.Error("a link the rule would hold must not queue")
	}
}
