package main

import (
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// TestEntryNewCode checks the code shape and that 1000 codes are distinct.
func TestEntryNewCode(t *testing.T) {
	re := regexp.MustCompile(`^[a-z0-9]{10}$`)
	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		c, err := newCode()
		if err != nil || !re.MatchString(c) || seen[c] {
			t.Fatalf("code %q err %v seen %v", c, err, seen[c])
		}
		seen[c] = true
	}
}

// TestEntryCreate checks the create arguments, the publish step and nothing else.
func TestEntryCreate(t *testing.T) {
	h := newFakeHost(t)
	id, url, err := createEntry("abc1234567", func(string) error { return nil })
	if err != nil || id != "e-1" || !strings.HasPrefix(url, "https://example.test/g/") {
		t.Fatalf("%q %q %v", id, url, err)
	}
	if len(h.calls) != 2 || h.calls[0].fn != sdk.FnEntitiesCreate || h.calls[1].fn != sdk.FnEntitiesUpdate {
		t.Fatalf("calls: %+v", h.calls)
	}
	args := h.calls[0].raw
	keys := []string{}
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if !reflect.DeepEqual(keys, []string{"attributes", "name", "slug", "status"}) {
		t.Fatalf("keys %v", keys)
	}
	if args["name"] != "Private gallery" || args["slug"] != "abc1234567" || args["status"] != "draft" {
		t.Errorf("args %v", args)
	}
	var want, got any
	_ = json.Unmarshal(entryAttrs, &want)
	got = args["attributes"]
	if !reflect.DeepEqual(got, want) {
		t.Errorf("attributes %v", got)
	}
	if !reflect.DeepEqual(h.calls[1].raw, map[string]any{"id": "e-1", "status": "published"}) {
		t.Errorf("update %v", h.calls[1].raw)
	}
}

// TestEntryRefusals checks a wrong path or slug deletes the draft before publishing, and a failed publish keeps it linked for the caller.
func TestEntryRefusals(t *testing.T) {
	cases := []struct {
		name   string
		answer func(fn string, a map[string]any) (string, error)
		want   error
	}{
		{"path", func(fn string, a map[string]any) (string, error) {
			return `{"id":"e-9","slug":"abc1234567","path":"/abc1234567","status":"draft"}`, nil
		}, errURLPattern},
		{"slug", func(fn string, a map[string]any) (string, error) {
			return `{"id":"e-9","slug":"code-2","path":"/g/code-2","status":"draft"}`, nil
		}, errSlugTaken},
		{"update", func(fn string, a map[string]any) (string, error) {
			if fn == sdk.FnEntitiesUpdate {
				return "", &sdk.HostError{Code: sdk.ErrUnavailable}
			}
			return `{"id":"e-9","slug":"abc1234567","path":"/g/abc1234567","status":"draft"}`, nil
		}, nil},
	}
	for _, c := range cases {
		h := newFakeHost(t)
		h.entities = c.answer
		id, _, err := createEntry("abc1234567", func(string) error { return nil })
		if err == nil || (c.want != nil && !errors.Is(err, c.want)) {
			t.Errorf("%s: err %v", c.name, err)
		}
		del := h.fnCalls(sdk.FnEntitiesDelete)
		if c.name == "update" {
			if id != "e-9" || len(del) != 0 {
				t.Errorf("update: id %q, deletes %+v; the caller owns the cleanup", id, del)
			}
			continue
		}
		if len(del) != 1 || del[0].raw["id"] != "e-9" {
			t.Errorf("%s: deletes %+v", c.name, del)
		}
		if c.name != "update" && len(h.fnCalls(sdk.FnEntitiesUpdate)) != 0 {
			t.Errorf("%s: published", c.name)
		}
	}
}

// TestEntryDelete checks not_found counts as deleted and other errors surface.
func TestEntryDelete(t *testing.T) {
	h := newFakeHost(t)
	h.entities = func(string, map[string]any) (string, error) { return "", &sdk.HostError{Code: sdk.ErrNotFound} }
	if err := deleteEntry("e-1"); err != nil {
		t.Errorf("not_found: %v", err)
	}
	h.entities = func(string, map[string]any) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	if err := deleteEntry("e-1"); err == nil {
		t.Error("unavailable: nil")
	}
}
