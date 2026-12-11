package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func upserts(h *fakeHost) (n int, slugs []string) {
	for _, c := range h.calls {
		if c.sql == sqlMembersUpsert {
			n++
			slugs = append(slugs, c.args[0].(string))
		}
	}
	return n, slugs
}

func twoCollections() []collection {
	return []collection{
		{Slug: "everything", Kind: kindRules, Match: matchAll, Rules: []collectionRule{}},
		{Slug: "cheap", Kind: kindRules, Match: matchAll, Rules: []collectionRule{{Field: rulePrice, Max: 1500}}},
		{Slug: "picks", Kind: kindManual, Match: matchAll, EntryIDs: []string{"p003", "gone", "p001"}},
	}
}

func TestRefreshOneWalkForMany(t *testing.T) {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(30), 100)
	if err := refreshCollections(twoCollections(), "EUR", now()); err != nil {
		t.Fatal(err)
	}
	if h.listCalls != 1 {
		t.Errorf("list calls = %d, want one walk", h.listCalls)
	}
	if n, slugs := upserts(h); n != 3 || strings.Join(slugs, ",") != "everything,cheap,picks" {
		t.Errorf("upserts = %d %v", n, slugs)
	}
	var items []memberSummary
	for _, c := range h.calls {
		if c.sql == sqlMembersUpsert && c.args[0] == "everything" {
			if err := json.Unmarshal([]byte(c.args[1].(string)), &items); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(items) != 30 || items[0].ID != "p001" || items[0].Price != 1400 {
		t.Errorf("everything holds %d items, first %+v", len(items), items[0])
	}
}

func TestRefresh1000Products(t *testing.T) {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(1000), 100)
	start := time.Now()
	if err := refreshCollections([]collection{twoCollections()[0]}, "EUR", now()); err != nil {
		t.Fatal(err)
	}
	if h.listCalls > 10 || len(h.variantCalls) > 10 {
		t.Errorf("list calls %d, variant statements %d", h.listCalls, len(h.variantCalls))
	}
	if n, _ := upserts(h); n != 1 {
		t.Errorf("cache writes = %d", n)
	}
	if len(h.calls) != 1 || h.entityCalls != 0 {
		t.Errorf("other statements %d, entities.get %d", len(h.calls), h.entityCalls)
	}
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Errorf("native time %v", d)
	}
}

func TestMembersStaleByAge(t *testing.T) {
	h := newFakeHost(t)
	var cutoff string
	h.answer = func(c call) (string, error) {
		if c.sql == sqlMembersRead {
			cutoff, _ = c.args[1].(string)
			return `{"items":[],"fresh":false}`, nil
		}
		return "null", nil
	}
	h.list = pagedList(productFixtures(3), 100)
	items, err := membersFor(collection{Slug: "everything", Kind: kindRules, Match: matchAll}, "EUR", true)
	if err != nil || len(items) != 3 {
		t.Fatalf("items %d err %v", len(items), err)
	}
	if want := stamp(now().Add(-60 * time.Minute)); cutoff != want {
		t.Errorf("cutoff %q, want %q", cutoff, want)
	}
	if n, _ := upserts(h); n != 1 {
		t.Errorf("stale row not rewritten: %d", n)
	}
	// Builder mode serves the stale row as is.
	h.list, h.listCalls = pagedList(productFixtures(3), 100), 0
	items, err = membersFor(collection{Slug: "everything"}, "EUR", false)
	if err != nil || len(items) != 0 || h.listCalls != 0 {
		t.Errorf("stale row not served as is: %d items, %d walks, %v", len(items), h.listCalls, err)
	}
	// A fresh row is served in both modes.
	h.answer = func(c call) (string, error) {
		if c.sql == sqlMembersRead {
			return `{"items":[{"id":"p009"}],"fresh":true}`, nil
		}
		return "null", nil
	}
	items, _ = membersFor(collection{Slug: "everything"}, "EUR", true)
	if len(items) != 1 || items[0].ID != "p009" || h.listCalls != 0 {
		t.Errorf("fresh row not served: %+v walks %d", items, h.listCalls)
	}
}

func TestMembersMissingStaleAndWalkError(t *testing.T) {
	h := newFakeHost(t)
	// No row and the walk fails: an error, nothing written.
	if _, err := membersFor(collection{Slug: "x"}, "EUR", true); err == nil {
		t.Error("missing row and failing walk: no error")
	}
	if n, _ := upserts(h); n != 0 {
		t.Error("cache written after a host error")
	}
	// A stale row survives a failing walk.
	h.answer = func(c call) (string, error) {
		if c.sql == sqlMembersRead {
			return `{"items":[{"id":"old"}],"fresh":false}`, nil
		}
		return "null", nil
	}
	items, err := membersFor(collection{Slug: "x"}, "EUR", true)
	if err != nil || len(items) != 1 || items[0].ID != "old" {
		t.Errorf("stale fallback: %+v %v", items, err)
	}
	if n, _ := upserts(h); n != 0 {
		t.Error("cache written after a host error")
	}
}

func TestManualKeepsOrderDropsUnpublished(t *testing.T) {
	h := newFakeHost(t)
	items := productFixtures(5)
	// p002 is a draft: parseProduct drops it.
	items[1] = strings.Replace(items[1], `"status":"published"`, `"status":"draft"`, 1)
	h.list = pagedList(items, 100)
	c := collection{Slug: "picks", Kind: kindManual, Match: matchAll, EntryIDs: []string{"p004", "p002", "p001", "missing"}}
	got, err := computeMembers([]collection{c}, "EUR", now())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range got["picks"] {
		ids = append(ids, s.ID)
	}
	if strings.Join(ids, ",") != "p004,p001" {
		t.Errorf("members = %v", ids)
	}
}

func TestBuiltinAllCachedUnderSlugAll(t *testing.T) {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(4), 100)
	c, ok, err := collectionBySlug("all")
	if err != nil || !ok || len(h.calls) != 0 {
		t.Fatalf("all: ok %v err %v calls %d", ok, err, len(h.calls))
	}
	if _, err := membersFor(c, "EUR", true); err != nil {
		t.Fatal(err)
	}
	if _, slugs := upserts(h); len(slugs) != 1 || slugs[0] != "all" {
		t.Errorf("slugs = %v", slugs)
	}
}

func TestCollectionBySlug(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == sqlCollectionBySlug && c.args[0] == "knit" {
			return `[{"id":7,"slug":"knit","title":"Knit","kind":"rules","match":"all","rules":[],"entry_ids":[],"sort":"new","published":true,"updated_at":"2027-01-01T00:00:00Z"}]`, nil
		}
		return `[]`, nil
	}
	c, ok, err := collectionBySlug("knit")
	if err != nil || !ok || c.ID != 7 || !c.Published {
		t.Fatalf("%+v %v %v", c, ok, err)
	}
	if _, ok, _ := collectionBySlug("nope"); ok {
		t.Error("unknown slug found")
	}
	n := len(h.calls)
	if _, ok, _ := collectionBySlug("Bad Slug"); ok || len(h.calls) != n {
		t.Error("an invalid slug must cost no statement")
	}
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	if _, _, err := collectionBySlug("knit"); err == nil {
		t.Error("host error swallowed")
	}
}

func TestCollectionStatementsAreGuarded(t *testing.T) {
	for _, s := range []string{sqlCollectionBySlug, sqlCollectionsPublished, sqlCollectionsAll, sqlMembersRead, sqlMembersUpsert, sqlMembersStaleAll, sqlMembersStaleList} {
		assertGuardWords(t, s)
	}
}
